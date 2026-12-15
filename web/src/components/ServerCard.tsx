// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { ServerNumber } from '@/components/ServerNumber';
import { Link } from '@tanstack/react-router';
import { Cpu, MemoryStick, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { PortChips } from '@/components/PortChips';
import { portsOf } from '@/lib/ports';
import type { Server } from '@/api/servers';
import { decimal, gib, span } from '@/lib/format';
import { formatDateTime } from '@/lib/datetime';
import { stripCodes } from '@/lib/serverpage';
import { cardStatus, loadOf, shownImage, sinceOf, toneOf, type Tone } from '@/lib/status';
import { cn } from '@/lib/utils';
import { ForeignText } from '@/components/ForeignText';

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
// LoadFact is one load value with its icon (FB-15); value and icon take
// the warning colour from the threshold (D-238).
function LoadFact({
  icon: Icon,
  label,
  shown,
  warn,
}: {
  icon: LucideIcon;
  label: string;
  shown: string;
  warn: boolean;
}) {
  return (
    <span className={cn('flex items-center gap-1.5', warn && 'text-warn')}>
      <Icon className={cn('size-4', !warn && 'text-muted')} aria-hidden />
      <span className="sr-only">{label}</span>
      <span className="font-mono">{shown}</span>
    </span>
  );
}

// ServerCard shows one server (UI-004): status edge, name, status with
// since when (FB-15), image or profile, load and players. Fields without a source are left
// out; stale values are marked, not hidden (Design 6.1). Moderators and
// supporters get no container part from the API, so their card has no
// agent data (UI-006).
export function ServerCard({
  server,
  profile,
  now,
}: {
  server: Server;
  profile?: string;
  now: number;
}) {
  const { t, i18n } = useTranslation();
  const status = cardStatus(server);
  const tone = toneOf[status];
  const rt = server.runtime;
  const c = rt?.container;
  const image = shownImage(server);
  const load = loadOf(server);
  const since = sinceOf(server);
  const lng = i18n.language;
  return (
    <article
      aria-label={server.name}
      data-status={status}
      className={cn(
        'relative flex min-w-0 flex-col gap-3 rounded-lg border border-l-4 border-border bg-surface p-card',
        'hover:border-control hover:bg-surface-raised has-[a:focus-visible]:bg-surface-raised',
        edge[tone],
        status === 'stopped' && 'opacity-90',
      )}
    >
      <div className="min-w-0">
        <h3 className="wrap-anywhere md:truncate font-mono font-semibold">
          <ServerNumber number={server.number} />
          <Link
            to="/consoles/$serverId"
            params={{ serverId: server.id }}
            className="tap max-w-full after:absolute after:inset-0 hover:underline"
            aria-label={t('card.open', { name: server.name })}
          >
            <bdi>{server.name}</bdi>
          </Link>
        </h3>
        <p className={cn('text-body', text[tone])}>
          {since
            ? t('card.statusSince', {
                status: t(`status.${status}`),
                date: formatDateTime(since),
              })
            : t(`status.${status}`)}
        </p>
        {(image ?? profile) && (
          <p className="wrap-anywhere md:truncate font-mono text-body text-muted">
            {image ? (
              <ForeignText text={stripCodes(image)} />
            ) : (
              t('card.profile', { name: profile })
            )}
          </p>
        )}
      </div>
      {load && (
        <div className="flex flex-wrap gap-x-4 gap-y-1 text-body">
          <LoadFact
            icon={Cpu}
            label={t('card.cpu')}
            warn={load.cpu.warn}
            shown={
              load.cpu.value === undefined
                ? t('card.none')
                : t('card.percent', { value: Math.round(load.cpu.value) })
            }
          />
          <LoadFact
            icon={MemoryStick}
            label={t('card.ram')}
            warn={load.ram.warn}
            shown={
              load.ram.value === undefined
                ? t('card.none')
                : load.ram.limit
                  ? t('card.memory', {
                      used: decimal(lng, gib(load.ram.value)),
                      limit: decimal(lng, gib(load.ram.limit)),
                    })
                  : t('card.gb', { value: decimal(lng, gib(load.ram.value)) })
            }
          />
        </div>
      )}
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-body">
        {rt?.players !== undefined && (
          <span>
            <span className="text-muted">{t('card.players')}</span>{' '}
            <span className="font-mono">{t('card.playersValue', { count: rt.players })}</span>
          </span>
        )}
        {rt?.game_version && (
          <span>
            <span className="text-muted">{t('card.version')}</span>{' '}
            <span className="font-mono">
              <ForeignText text={stripCodes(rt.game_version)} />
            </span>
          </span>
        )}
      </div>
      <PortChips
        ports={portsOf(server).filter((p) => p.kind === 'game')}
        label={t('ports.label')}
      />
      {((c?.stale && c.metrics_at) || rt?.players_stale) && (
        <div className="flex flex-wrap gap-2">
          {c?.stale && c.metrics_at && (
            <span className="rounded border border-warn px-1.5 text-hint text-warn">
              {t('card.stale', { age: span(t, now - Date.parse(c.metrics_at)) })}
            </span>
          )}
          {rt?.players_stale && (
            <span className="rounded border border-warn px-1.5 text-hint text-warn">
              {t('card.playersStale')}
            </span>
          )}
        </div>
      )}
    </article>
  );
}
