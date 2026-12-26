// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { TriangleAlert } from 'lucide-react';
import { useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { useLiveServers } from '@/api/live-servers';
import { useAgents, type Agent, type Server } from '@/api/servers';
import { useSession } from '@/api/session';
import { ForeignText } from '@/components/ForeignText';
import { byAgent } from '@/lib/hostgroups';
import { serverFacts, type Tone } from '@/lib/status';
import {
  agentOlder,
  layoutTopology,
  nodeHeight,
  type Box,
  type TopologyLayout,
} from '@/lib/topology';
import { LoadLine, StatusLine } from '@/components/ServerFacts';
import { cn } from '@/lib/utils';
import { PageHeader } from '@/components/PageHeader';

// The status colours of the server cards on the overview (UI-004).
const edge: Record<Tone, string> = {
  ok: 'border-l-ok',
  warn: 'border-l-warn',
  danger: 'border-l-danger',
  muted: 'border-l-border',
};
const text: Record<Tone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
  muted: 'text-muted',
};

// The agents page of the RCON admin; the row of an agent has its ID.
const agentsPage: string = '/admin/agents';

// The default listen addresses of the panel (RCD_HTTP_ADDR,
// RCD_AGENT_ADDR); the session does not carry the configured ones.
const panelPorts = { web: ':8080', agents: ':8443' };

type Placed = TopologyLayout['hosts'][number];

const box =
  'absolute flex flex-col gap-0.5 overflow-hidden rounded-md border bg-surface px-3 py-2 text-body';

// place puts a node where the layout function says (FB-15).
const place = (b: Box) => ({ left: b.x, top: b.y, width: b.width, height: b.height });

// serverLines is the number of text lines of a server node: name and
// status, and the load where the server has container data (FB-22).
const serverLines = (s: Server) => (serverFacts(s).load ? 3 : 2);

// ServerNodes are the servers of a host as small cards like on the
// overview: the status colour on the left edge, the status with since when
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
// server, so it is one tap target at its own height (UI-012) and the lines
// keep their place on a phone (FB-22); the name names the link, the status
// describes it.
function ServerNode({ server: s, box: b }: { server: Server; box: Box }) {
  const id = useId();
  const facts = serverFacts(s);
  return (
    <li
      data-status={facts.status}
      style={place(b)}
      className={cn(
        box,
        'group border-l-4 border-border p-0 hover:bg-surface-raised has-[a:focus-visible]:bg-surface-raised',
        edge[facts.tone],
      )}
    >
      <Link
        to="/consoles/$serverId"
        params={{ serverId: s.id }}
        aria-labelledby={`${id}-name`}
        aria-describedby={`${id}-status`}
        className="flex h-full min-w-0 flex-col gap-0.5 px-3 py-2"
      >
        <bdi id={`${id}-name`} className="truncate font-mono group-hover:underline">
          {s.name}
        </bdi>
        <StatusLine id={`${id}-status`} facts={facts} className="truncate" title />
        <LoadLine facts={facts} className="flex-nowrap gap-x-3" />
      </Link>
    </li>
  );
}

// HostNode is one host with its agent: the display name of the host for
// every role (D-089), below it the agent with its connection state and the
// number of its servers; the version, the warning of an agent older than
// the panel and the link to the agent only for the RCON admin, who may read
// the agents (F10, UI-005). The left edge shows the warning, else the
// connection state. No load values of the host (FB-15).
function HostNode({
  name,
  agent,
  connected,
  count,
  panelVersion,
  box: b,
}: {
  name: ReactNode;
  agent?: Agent;
  connected?: boolean;
  count: number;
  panelVersion: string;
  box: Box;
}) {
  const { t } = useTranslation();
  const state = connected === undefined ? 'unknown' : connected ? 'connected' : 'disconnected';
  const tone: Tone = connected === undefined ? 'muted' : connected ? 'ok' : 'danger';
  const older = agent ? agentOlder(agent.version, panelVersion) : false;
  const cls = cn(box, 'border-l-4 border-border', edge[older ? 'warn' : tone]);
  const style = place({ ...b, x: 0, y: 0 });
  const body = (
    <>
      <span className="truncate font-semibold">{name}</span>
      <span
        className="truncate text-muted"
        title={[
          t('topology.agent'),
          agent?.version,
          t('topology.sep'),
          t(`topology.state.${state}`),
          t('topology.sep'),
          t('topology.servers', { count }),
        ]
          .filter(Boolean)
          .join(' ')}
      >
        {t('topology.agent')}{' '}
        {agent && (
          <>
            <bdi className="font-mono text-text">
              <ForeignText text={agent.version} />
            </bdi>{' '}
          </>
        )}
        {t('topology.sep')} <span className={text[tone]}>{t(`topology.state.${state}`)}</span>{' '}
        {t('topology.sep')} {t('topology.servers', { count })}
      </span>
      {older && (
        <span className="flex items-center gap-1 text-warn">
          <TriangleAlert aria-hidden className="size-4 shrink-0" />
          {t('topology.agentOlder')}
        </span>
      )}
    </>
  );
  if (!agent)
    return (
      <div className={cls} style={style}>
        {body}
      </div>
    );
  return (
    <Link
      to={agentsPage}
      hash={agent.id}
      className={cn(cls, 'hover:bg-surface-raised')}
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
// or kept (FB-15). It follows servers.overview like the cards; the
// backend decides what the role gets.
export function TopologyPage({ tabs }: { tabs?: ReactNode } = {}) {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const rcon = session?.user.role === 'rcon_admin';
  const panelVersion = session?.panel_version ?? '';
  const servers = useLiveServers();
  const agentList = useAgents(rcon);
  const [ref, width] = useWidth();
  // Agent data only for the RCON admin (F10), even if a cache held them.
  const agents = new Map(rcon ? (agentList.data ?? []).map((a) => [a.id, a]) : []);
  const all = servers.data ?? [];
  const { hosts, rest } = byAgent(
    all,
    new Map([...agents.values()].map((a) => [a.id, a.display_name])),
  );
  // The heights of the nodes follow their lines (FB-22): a host has name
  // and agent with state and count, the warning line only for an older
  // agent.
  const older = (id: string) => {
    const a = agents.get(id);
    return a ? agentOlder(a.version, panelVersion) : false;
  };
  const columns = hosts.map((h) => ({
    host: nodeHeight(older(h.agentId) ? 3 : 2),
    servers: h.servers.map((s) => nodeHeight(serverLines(s))),
  }));
  if (rest.length > 0)
    columns.push({ host: nodeHeight(2), servers: rest.map((s) => nodeHeight(serverLines(s))) });
  const layout = layoutTopology(columns, width);
  let unnamed = 0;
  return (
    <div className="flex flex-col gap-section">
      <PageHeader title={t('nav.consoles')} description={t('topology.explain')} tabs={tabs} />
      {servers.isPending && <p className="text-body text-muted">{t('app.loading')}</p>}
      {!servers.isPending && all.length === 0 && (
        <p className="text-body text-muted">{t('home.empty')}</p>
      )}
      <div ref={ref} className="overflow-x-auto">
        {all.length > 0 && (
          <div className="relative" style={{ width: layout.width, height: layout.height }}>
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
              <span className="truncate text-muted">
                {t('topology.panelInfo', { version: panelVersion, ...panelPorts })}
              </span>
            </div>
            <ul aria-label={t('topology.hosts')}>
              {layout.hosts.map((column, i) => {
                const h = hosts[i];
                if (!h)
                  return (
                    <li key="rest" className="absolute" style={place(column.box)}>
                      <div
                        className={cn(box, 'border-l-4 border-border')}
                        style={place({ ...column.box, x: 0, y: 0 })}
                      >
                        <span className="font-semibold">{t('topology.noAgent')}</span>
                        <span className="text-muted">
                          {t('topology.servers', { count: rest.length })}
                        </span>
                      </div>
                      <ServerNodes servers={rest} column={column} />
                    </li>
                  );
                const agent = agents.get(h.agentId);
                const connected =
                  agent?.connected ??
                  h.servers.find((s) => s.runtime?.container)?.runtime?.container?.agent_connected;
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
                      agent={agent}
                      connected={connected}
                      count={h.servers.length}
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
