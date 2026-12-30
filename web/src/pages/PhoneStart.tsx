// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link, type LinkProps } from '@tanstack/react-router';
import { ChevronRight } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import type { Server } from '@/api/servers';
import { useHidden, useSession } from '@/api/session';
import { useAreas, useZones } from '@/api/zones';
import { GroupFrame } from '@/components/GroupFrame';
import { hostCounts } from '@/lib/hostgroups';
import { useStatusText } from '@/lib/facttext';
import { isAdmin } from '@/lib/serverpage';
import { serverFacts, summaryOf, type LoadValue, type Tone } from '@/lib/status';
import { cn } from '@/lib/utils';
import { byZone } from '@/lib/zones';
import { entryFor, roleOf } from '@/nav';
import type { Notice } from '@/pages/Home';

const edge: Record<Tone, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-danger',
  muted: 'bg-control',
};
const text: Record<Tone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
  muted: 'text-muted',
};

const box =
  'divide-y divide-border overflow-hidden rounded-lg border border-border bg-surface text-body';
const name = 'block font-mono font-semibold wrap-anywhere';

// Row is one line of the start page: the status line on the left, the whole
// row the target; without one it is text.
function Row({
  tone,
  children,
  chevron = false,
  ...target
}: {
  tone: Tone;
  children: ReactNode;
  chevron?: boolean;
} & Pick<LinkProps, 'to' | 'params' | 'hash'>) {
  const look = 'flex min-h-[60px] items-center gap-3 py-2 pr-3';
  const content = (
    <>
      <span aria-hidden data-edge={tone} className={cn('h-9 w-1 shrink-0 rounded-r', edge[tone])} />
      {children}
      {chevron && target.to && (
        <ChevronRight aria-hidden className="ml-auto size-[18px] shrink-0 text-muted" />
      )}
    </>
  );
  return (
    <li>
      {target.to ? (
        <Link {...target} className={cn(look, 'hover:bg-surface-raised')}>
          {content}
        </Link>
      ) : (
        <div className={look}>{content}</div>
      )}
    </li>
  );
}

// LoadShare is one load value of a row: its name, a point and the percent,
// both in the warning colour in a lasting overload (UI-030).
function LoadShare({ label, load }: { label: string; load: LoadValue }) {
  const { t } = useTranslation();
  return (
    <>
      <span className="text-muted">{label}</span>
      <span
        aria-hidden
        className={cn('size-2 rounded-full', load.warn ? 'bg-warn' : 'bg-accent')}
      />
      <span className={cn('text-right font-mono', load.warn && 'text-warn')}>
        {load.share === undefined
          ? t('card.none')
          : t('card.percent', { value: Math.round(load.share) })}
      </span>
    </>
  );
}

function ServerRow({ server }: { server: Server }) {
  const { t } = useTranslation();
  const hidden = useHidden();
  const facts = serverFacts(server);
  const running = summaryOf(facts.status) === 'running';
  // A running server tells its players, any other one since when it is so.
  const status = useStatusText(running ? { status: facts.status } : facts);
  const players = server.runtime?.players;
  const load = running ? facts.load : undefined;
  return (
    <Row tone={facts.tone} to="/consoles/$serverId/console" params={{ serverId: server.id }}>
      <span className="min-w-0 flex-1">
        <span className={name}>
          {server.number && (
            <span className="font-normal text-muted">
              <span aria-hidden>#{server.number}</span>
              <span className="sr-only">
                {t('servers.numberLabel', { number: server.number })}
              </span>{' '}
            </span>
          )}
          <bdi>{server.name}</bdi>
        </span>
        <span className="block">
          <span className={text[facts.tone]}>{status}</span>
          {running && players !== undefined && (
            <span className="text-muted">
              {' · '}
              {t('phoneStart.players', { count: players })}
            </span>
          )}
        </span>
      </span>
      {load && !(hidden.cpu && hidden.mem) && (
        <span
          data-testid="load"
          className="grid shrink-0 grid-cols-[auto_8px_auto] items-center gap-x-1.5 text-hint"
        >
          {!hidden.cpu && <LoadShare label={t('card.cpu')} load={load.cpu} />}
          {!hidden.mem && <LoadShare label={t('card.ram')} load={load.ram} />}
        </span>
      )}
    </Row>
  );
}

// PhoneStart is the start page of a phone (UI-031): what needs the user,
// then all his servers as rows by zone. It shows the same as the overview
// and the cards of the desktop, only denser.
export function PhoneStart({
  notices,
  servers,
  pending,
  failed,
}: {
  notices: Notice[];
  servers: Server[];
  pending: boolean;
  failed: boolean;
}) {
  const { t, i18n } = useTranslation();
  const { data: session } = useSession();
  const admin = !!session && isAdmin(roleOf(session));
  const zones = useZones();
  const areas = useAreas(admin);

  let list: ReactNode;
  if (pending || zones.isPending) list = <p className="text-body text-muted">{t('app.loading')}</p>;
  else if (failed) list = <p className="text-body text-danger">{t('app.error')}</p>;
  else if (servers.length === 0) list = <p className="text-body text-muted">{t('home.empty')}</p>;
  else
    list = byZone(servers, zones.data ?? [], areas.data ?? [], i18n.language).map((g) => (
      <GroupFrame
        key={g.id}
        level="h3"
        name={g.name ?? t('zones.unassigned')}
        summary={
          <>
            {t('home.hostSummary', { count: g.servers.length, ...g.counts })}
            {g.admins.length > 0 && (
              <>
                {' · '}
                <bdi>{g.admins.join(', ')}</bdi>
              </>
            )}
          </>
        }
      >
        <ul className={box}>
          {g.servers.map((s) => (
            <ServerRow key={s.id} server={s} />
          ))}
        </ul>
      </GroupFrame>
    ));

  return (
    <div className="flex flex-col gap-section">
      <h1 className="sr-only">{t('home.title')}</h1>
      <section aria-label={t('landing.attention')} className="flex flex-col gap-2">
        <h2 className="flex items-baseline gap-2 text-section-title font-semibold">
          {t('landing.attention')}
          {notices.length > 0 && (
            <span className="text-body font-normal text-muted">{notices.length}</span>
          )}
        </h2>
        {notices.length === 0 ? (
          <p className="text-body text-muted">{t('landing.nothing')}</p>
        ) : (
          <ul className={box}>
            {notices.map((n) => (
              <Row
                key={n.key}
                tone={n.tone}
                chevron
                // A page for the desktop only is no target on a phone.
                to={entryFor(String(n.to))?.desktop ? undefined : n.to}
                params={n.params}
                hash={n.hash}
              >
                <span className="min-w-0">
                  <span className={name}>{n.name}</span>
                  <span className="block">{n.text}</span>
                  {n.time && <span className="block text-muted">{n.time}</span>}
                </span>
              </Row>
            ))}
          </ul>
        )}
      </section>
      <section aria-label={t('landing.yours')} className="flex flex-col gap-3">
        <div>
          <h2 className="text-section-title font-semibold">{t('landing.yours')}</h2>
          {servers.length > 0 && (
            <p className="text-body text-muted">
              {t('home.summaryServers', { count: servers.length })}
              {' · '}
              {t('landing.serversSub', { ...hostCounts(servers) })}
            </p>
          )}
        </div>
        {list}
      </section>
    </div>
  );
}
