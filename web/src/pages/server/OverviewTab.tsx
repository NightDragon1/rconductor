// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Section } from '@/components/layout/Section';
import { playerCount, playersOf } from '@/lib/players';
import { usePlayers, useRoleHere, type Server } from '@/api/servers';
import { ago, decimal, gib, useNow } from '@/lib/format';
import { useTopic } from '@/lib/live-context';
import { isAdmin } from '@/lib/serverpage';
import { serverFacts } from '@/lib/status';
import { useMemoryText, useStatusText } from '@/lib/facttext';
import { useHidden } from '@/api/session';
import { useServer } from '@/api/live-servers';
import { PortChips } from '@/components/PortChips';
import { portsOf } from '@/lib/ports';
import { ForeignText } from '@/components/ForeignText';
import { PlayerName } from './CommandsTab';
import { formatDateTime } from '@/lib/datetime';

interface Metrics {
  // CPU and RAM are missing for a server admin while the panel hides them
  // (UI-032).
  // Of one core; the server has the share of what the container may use.
  cpu_percent?: number;
  mem_bytes?: number;
  mem_limit?: number;
  net_rx: number;
  net_tx: number;
  blk_read: number;
  blk_write: number;
  at: string;
  stale: boolean;
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex justify-between gap-4 py-1 text-body">
      <dt className="text-muted">{label}</dt>
      <dd className="font-mono">{children}</dd>
    </div>
  );
}

function StatusText({ server }: { server: Server }) {
  return useStatusText(serverFacts(server));
}

// OverviewTab shows status, the players online and, for admins of a
// server with agent, the load (Design 6.3); for admins also the ports and
// the volumes with their size and its age (UI-005). Values that are old
// are marked (Design 6.1).
export function OverviewTab() {
  const { t, i18n } = useTranslation();
  const lng = i18n.language;
  const server = useServer();
  const now = useNow();
  const memory = useMemoryText();
  const players = usePlayers(server?.id ?? '');
  const role = useRoleHere(server?.id);
  const withLoad = isAdmin(role) && !!server?.agent_id;
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  useTopic(withLoad && server ? `server.${server.id}.metrics` : undefined, (m) => {
    if (m.type === 'event' && m.data && typeof m.data === 'object') setMetrics(m.data as Metrics);
  });
  const hidden = useHidden();
  if (!server) return null;

  // As in the head and on the card (D-354); an agent before 1.5 has only
  // the plain value.
  const cpu = server.runtime?.container?.cpu_load ?? metrics?.cpu_percent;
  const mb = (bytes: number) =>
    bytes >= 2 ** 30
      ? t('overview.bytes', { value: decimal(lng, gib(bytes)), unit: 'GB' })
      : t('overview.bytes', { value: decimal(lng, bytes / 2 ** 20), unit: 'MB' });
  const p = players.data;
  const pc = playerCount(p);
  const admin = isAdmin(role);
  const ports = admin ? portsOf(server) : [];
  const volumes = admin ? (server.runtime?.container?.volumes ?? []) : [];
  return (
    <div className="grid gap-section lg:grid-cols-2">
      <Section title={t('overview.status')}>
        <dl>
          <Row label={t('overview.status')}>
            <StatusText server={server} />
          </Row>
          <Row label={t('overview.rcon')}>
            {t('overview.since', { time: formatDateTime(server.status_since, i18n.language) })}
          </Row>
        </dl>
      </Section>
      <Section title={t('overview.players')}>
        {p && !p.available && <p className="text-body text-muted">{t('overview.noPlayerList')}</p>}
        {p?.available && (
          <p className="text-body" data-testid="player-count">
            {pc.max
              ? t('overview.playerCountOf', { count: pc.count, max: pc.max })
              : t('overview.playerCount', { count: pc.count })}
          </p>
        )}
        {p?.available && pc.count === 0 && (
          <p className="text-body text-muted">{t('overview.noPlayers')}</p>
        )}
        {pc.noNames && <p className="text-body text-muted">{t('overview.noNames')}</p>}
        {p?.available && p.players.length > 0 && (
          <ul className="flex flex-wrap gap-2">
            {playersOf(p).map((x, i) => (
              <li
                key={`${x.value}:${i}`}
                className="rounded-md border border-border px-2 py-1 font-mono text-body"
              >
                <PlayerName p={x} />
              </li>
            ))}
          </ul>
        )}
        {p?.updated_at && (
          <p className={p.stale ? 'text-hint text-warn' : 'text-hint text-muted'}>
            {t('overview.playersAt', { ago: ago(t, p.updated_at, now) })}
            {p.stale && ` · ${t('overview.stale')}`}
          </p>
        )}
      </Section>
      {ports.length > 0 && (
        <Section title={t('ports.label')}>
          <PortChips ports={ports} label={t('ports.label')} />
        </Section>
      )}
      {volumes.length > 0 && (
        <Section title={t('volumes.label')}>
          <ul className="flex flex-col gap-1">
            {volumes.map((v) => (
              <li key={v.name} className="flex flex-wrap justify-between gap-x-4 text-body">
                <bdi className="font-mono">
                  <ForeignText text={v.name} />
                </bdi>
                {v.size_bytes !== undefined && v.measured_at && (
                  <span className={v.stale ? 'text-warn' : 'text-muted'}>
                    {t('volumes.size', { size: mb(v.size_bytes), ago: ago(t, v.measured_at, now) })}
                    {v.stale && ` · ${t('overview.stale')}`}
                  </span>
                )}
              </li>
            ))}
          </ul>
        </Section>
      )}
      {withLoad && (
        <Section title={t('overview.load')}>
          {metrics ? (
            <>
              <dl>
                {!hidden.cpu && cpu !== undefined && (
                  <Row label={t('overview.cpu')}>
                    {t('card.percent', { value: Math.round(cpu) })}
                  </Row>
                )}
                {!hidden.mem && metrics.mem_bytes !== undefined && (
                  <Row label={t('overview.ram')}>
                    {memory(metrics.mem_bytes, metrics.mem_limit)}
                  </Row>
                )}
                <Row label={t('overview.net')}>
                  {t('overview.netValue', { rx: mb(metrics.net_rx), tx: mb(metrics.net_tx) })}
                </Row>
                <Row label={t('overview.disk')}>
                  {t('overview.diskValue', {
                    read: mb(metrics.blk_read),
                    write: mb(metrics.blk_write),
                  })}
                </Row>
              </dl>
              <p className={metrics.stale ? 'text-hint text-warn' : 'text-hint text-muted'}>
                {t('overview.metricsAt', { ago: ago(t, metrics.at, now) })}
                {metrics.stale && ` · ${t('overview.stale')}`}
              </p>
            </>
          ) : (
            <p className="text-body text-muted">{t('overview.noMetrics')}</p>
          )}
        </Section>
      )}
    </div>
  );
}
