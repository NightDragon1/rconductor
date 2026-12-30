// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { TriangleAlert, ZoomIn, ZoomOut } from 'lucide-react';
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useLiveServers } from '@/api/live-servers';
import { useAgents, type Agent, type Server } from '@/api/servers';
import { useHidden, useSession } from '@/api/session';
import { plainText } from '@/lib/foreign';
import { ForeignText } from '@/components/ForeignText';
import { byAgent } from '@/lib/hostgroups';
import { hostLoadOf, serverFacts, type Load, type Tone } from '@/lib/status';
import { formatDateTime } from '@/lib/datetime';
import {
  agentOlder,
  layoutTopology,
  nodeHeight,
  type Box,
  type TopologyLayout,
} from '@/lib/topology';
import { LoadLine, StatusEdge } from '@/components/ServerFacts';
import { usePhone } from '@/lib/phone';
import { cn } from '@/lib/utils';
import { Button } from '@/components/ui/button';
import { PageHeader } from '@/components/PageHeader';

const text: Record<Tone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
  muted: 'text-muted',
};

// The agents page of the RCON admin; the row of an agent has its ID.
const agentsPage: string = '/admin/agents';

// The steps a phone zooms by; the view starts at full size.
const zoomSteps = [0.5, 0.75, 1, 1.25, 1.5];

// The default listen addresses of the panel (RCD_HTTP_ADDR,
// RCD_AGENT_ADDR); the session does not carry the configured ones.
const panelPorts = { web: ':8080', agents: ':8443' };

type Placed = TopologyLayout['hosts'][number];

const box =
  'absolute flex flex-col gap-0.5 rounded-md border border-border bg-surface py-2 pr-3 pl-4 text-body';

// place puts a node where the layout function says (FB-15).
const place = (b: Box) => ({ left: b.x, top: b.y, width: b.width, height: b.height });

// The hosts without a server come from the agents alone, which no live
// topic brings: the page asks for them as often as an agent measures.
const agentsEvery = 30_000;

// ServerNodes are the servers of a host as small cards like on the
// overview: the status line on the left, the status with since when
// and the load as on the card (FB-22); their places are relative to the
// host column.
function ServerNodes({ servers, column }: { servers: Server[]; column: Placed }) {
  return (
    <ul>
      {column.servers.map((b, i) => {
        const s = servers[i];
        if (!s) return null;
        return (
          <ServerNode
            key={s.id}
            server={s}
            box={{ ...b, x: b.x - column.box.x, y: b.y - column.box.y }}
          />
        );
      })}
    </ul>
  );
}

// ServerNode is one server of a column. The whole node is the link to the
// server, so it is one tap target at its own height (UI-012); the name
// names the link, status and since describe it.
function ServerNode({ server: s, box: b }: { server: Server; box: Box }) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const facts = serverFacts(s);
  return (
    <li
      data-status={facts.status}
      style={place(b)}
      className={cn(
        box,
        'group p-0 hover:bg-surface-raised has-[a:focus-visible]:bg-surface-raised',
      )}
    >
      <StatusEdge tone={facts.tone} node />
      <Link
        to="/consoles/$serverId"
        params={{ serverId: s.id }}
        aria-labelledby={`${id}-name`}
        aria-describedby={`${id}-status ${id}-since`}
        className="flex h-full min-w-0 flex-col gap-0.5 py-2 pr-3 pl-4"
      >
        <bdi id={`${id}-name`} title={s.name} className="truncate font-mono group-hover:underline">
          {s.name}
        </bdi>
        <span id={`${id}-status`} className={text[facts.tone]}>
          {t(`status.${facts.status}`)}
        </span>
        <span id={`${id}-since`} className="h-5 text-muted">
          {facts.since && t('overview.since', { time: formatDateTime(facts.since, i18n.language) })}
        </span>
        {facts.load ? <LoadLine load={facts.load} node /> : <span className="h-5" />}
      </Link>
    </li>
  );
}

// HostNode is one host with its agent: the display name of the host for
// every role (D-089), below it the agent with its connection state and the
// number of its servers; the version, the warning of an agent older than
// the panel and the link to the agent only for the RCON admin, who may read
// the agents (F10, UI-005). The status line shows the warning, else the
// connection state. The load of the host is the third line, the warning a
// fourth (D-356).
function HostNode({
  name,
  title,
  agent,
  connected,
  count,
  load,
  panelVersion,
  box: b,
}: {
  name: ReactNode;
  // The full name, which is foreign data and may be cut.
  title?: string;
  agent?: Agent;
  connected?: boolean;
  count: number;
  load: Load;
  panelVersion: string;
  box: Box;
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  const state = connected === undefined ? 'unknown' : connected ? 'connected' : 'disconnected';
  const tone: Tone = connected === undefined ? 'muted' : connected ? 'ok' : 'danger';
  const older = agent ? agentOlder(agent.version, panelVersion) : false;
  const style = place({ ...b, x: 0, y: 0 });
  const body = (
    <>
      <StatusEdge tone={older ? 'warn' : tone} node />
      <span title={title} className="truncate font-semibold">
        {name}
      </span>
      <span className="flex gap-1 whitespace-nowrap text-muted">
        {t('topology.agent')}{' '}
        {agent && (
          <>
            <bdi title={plainText(agent.version)} className="min-w-0 truncate font-mono text-text">
              <ForeignText text={agent.version} />
            </bdi>{' '}
          </>
        )}
        <span>{t('topology.sep')}</span>{' '}
        <span className={text[tone]}>{t(`topology.state.${state}`)}</span>{' '}
        <span>{t('topology.sep')}</span> <span>{t('topology.servers', { count })}</span>
      </span>
      <LoadLine load={load} node />
      {older && (
        <span className="flex items-center gap-1 text-warn">
          <TriangleAlert aria-hidden className="size-4 shrink-0" />
          {t('topology.agentOlder')}
        </span>
      )}
    </>
  );
  // The page of the agents is on the desktop only (UI-012).
  if (!agent || phone)
    return (
      <div className={box} style={style}>
        {body}
      </div>
    );
  return (
    <Link
      to={agentsPage}
      hash={agent.id}
      className={cn(box, 'hover:bg-surface-raised')}
      style={style}
    >
      {body}
    </Link>
  );
}

// useWidth is the width of an element, followed on resize.
function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setWidth(el.clientWidth);
    if (typeof ResizeObserver === 'undefined') return;
    const o = new ResizeObserver(() => setWidth(el.clientWidth));
    o.observe(el);
    return () => o.disconnect();
  }, []);
  return [ref, width] as const;
}

// TopologyPage is the live picture panel → hosts with their agent → game
// servers, top down, for RCON admin and server admin in their scope
// (UI-010), a tab of Servers (D-222). The pure function layoutTopology
// places every node from the data and the width alone; nothing is dragged
// or kept (FB-15). A phone moves the picture with the finger and zooms it
// (UI-012). It follows servers.overview like the cards; the
// backend decides what the role gets.
export function TopologyPage({ tabs }: { tabs?: ReactNode } = {}) {
  const { t, i18n } = useTranslation();
  const { data: session } = useSession();
  const rcon = session?.user.role === 'rcon_admin';
  const panelVersion = session?.panel_version ?? '';
  const servers = useLiveServers();
  const agentList = useAgents(rcon, agentsEvery);
  const [ref, width] = useWidth();
  const phone = usePhone();
  const [zoom, setZoom] = useState(zoomSteps.indexOf(1));
  // Agent data only for the RCON admin (F10), even if a cache held them.
  const agents = new Map(rcon ? (agentList.data ?? []).map((a) => [a.id, a]) : []);
  const all = servers.data ?? [];
  const { hosts, rest } = byAgent(
    all,
    new Map(
      [...agents.values()].filter((a) => a.status === 'active').map((a) => [a.id, a.display_name]),
    ),
    i18n.language,
  );
  // Server nodes have the lines name, status, since when and load, all the
  // same height: a line without a value stays empty (D-355). The line of the
  // load is gone from every node while both values are hidden (UI-032).
  const hidden = useHidden();
  const loadLines = hidden.cpu && hidden.mem ? 0 : 1;
  const serverHeight = nodeHeight(3 + loadLines);
  const empty = hosts.length === 0 && rest.length === 0;
  // The heights of the nodes follow their lines (FB-22): a host has name,
  // agent with state and count, and load, the warning line only for an
  // older agent.
  const older = (id: string) => {
    const a = agents.get(id);
    return a ? agentOlder(a.version, panelVersion) : false;
  };
  const columns = hosts.map((h) => ({
    host: nodeHeight(2 + loadLines + (older(h.agentId) ? 1 : 0)),
    servers: h.servers.map(() => serverHeight),
  }));
  if (rest.length > 0) columns.push({ host: nodeHeight(2), servers: rest.map(() => serverHeight) });
  const layout = layoutTopology(columns, width);
  let unnamed = 0;
  return (
    <div className="flex flex-col gap-section">
      <PageHeader title={t('nav.consoles')} description={t('topology.explain')} tabs={tabs} />
      {servers.isPending && <p className="text-body text-muted">{t('app.loading')}</p>}
      {!servers.isPending && empty && <p className="text-body text-muted">{t('home.empty')}</p>}
      {phone && !empty && (
        <div className="flex gap-2">
          <Button
            variant="secondary"
            size="icon"
            aria-label={t('topology.zoomOut')}
            disabled={zoom === 0}
            onClick={() => setZoom(zoom - 1)}
          >
            <ZoomOut aria-hidden />
          </Button>
          <Button
            variant="secondary"
            size="icon"
            aria-label={t('topology.zoomIn')}
            disabled={zoom === zoomSteps.length - 1}
            onClick={() => setZoom(zoom + 1)}
          >
            <ZoomIn aria-hidden />
          </Button>
        </div>
      )}
      <div ref={ref} data-scrolls className="overflow-x-auto">
        {!empty && (
          <div
            data-testid="picture"
            className="relative"
            style={{
              width: layout.width,
              height: layout.height,
              zoom: phone ? zoomSteps[zoom] : undefined,
            }}
          >
            <svg
              aria-hidden
              className="absolute inset-0 text-control"
              width={layout.width}
              height={layout.height}
            >
              {layout.lines.map((l, i) => (
                <line key={i} {...l} stroke="currentColor" />
              ))}
            </svg>
            <div
              data-node="panel"
              className={cn(box, 'border-control')}
              style={place(layout.panel)}
            >
              <span className="font-semibold">{t('topology.panel')}</span>
              <span className="text-muted">
                {t('topology.panelInfo', { version: panelVersion, ...panelPorts })}
              </span>
            </div>
            <ul aria-label={t('topology.hosts')}>
              {layout.hosts.map((column, i) => {
                const h = hosts[i];
                if (!h)
                  return (
                    <li key="rest" className="absolute" style={place(column.box)}>
                      <div className={box} style={place({ ...column.box, x: 0, y: 0 })}>
                        <span className="font-semibold">{t('topology.noAgent')}</span>
                        <span className="text-muted">
                          {t('topology.servers', { count: rest.length })}
                        </span>
                      </div>
                      <ServerNodes servers={rest} column={column} />
                    </li>
                  );
                const agent = agents.get(h.agentId);
                // The servers bring the state and the load of their host live.
                const containers = h.servers.flatMap((s) => s.runtime?.container ?? []);
                const connected = agent?.connected ?? containers[0]?.agent_connected;
                const load = hostLoadOf(containers.find((c) => c.host)?.host ?? agent?.host);
                return (
                  <li key={h.agentId} className="absolute" style={place(column.box)}>
                    <HostNode
                      name={
                        h.displayName ? (
                          <ForeignText text={h.displayName} />
                        ) : (
                          t('home.hostUnnamed', { n: ++unnamed })
                        )
                      }
                      title={h.displayName && plainText(h.displayName)}
                      agent={agent}
                      connected={connected}
                      count={h.servers.length}
                      load={load}
                      panelVersion={panelVersion}
                      box={column.box}
                    />
                    <ServerNodes servers={h.servers} column={column} />
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>
    </div>
  );
}
