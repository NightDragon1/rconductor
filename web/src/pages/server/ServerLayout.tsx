// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link, Outlet } from '@tanstack/react-router';
import { ChevronLeft, Star } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  useAgents,
  useAllowedCommands,
  useFavorites,
  useSetFavorites,
  useProfiles,
  type Server,
} from '@/api/servers';
import { useSession } from '@/api/session';
import { DockerHost, dockerHostParts } from '@/components/DockerHost';
import { PageHeader } from '@/components/PageHeader';
import { ServerNumber } from '@/components/ServerNumber';
import { TabBar } from '@/components/TabBar';
import { useServer } from '@/api/live-servers';
import { useZones } from '@/api/zones';
import { decimal, gib, span, useNow } from '@/lib/format';
import { usePhone } from '@/lib/phone';
import { topProfile } from '@/lib/profiles';
import { agentCan, isAdmin, stripCodes, tabsFor } from '@/lib/serverpage';
import { cardStatus, toneOf, type Tone } from '@/lib/status';
import { cn } from '@/lib/utils';
import { ServerActions } from './ServerActions';
import { ForeignText } from '@/components/ForeignText';
import { roleOf } from '@/nav';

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
const dot: Record<Tone, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-danger',
  muted: 'bg-muted',
};

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <span>
      <span className="text-muted">{label}</span> <span className="font-mono">{children}</span>
    </span>
  );
}

// FavoriteStar puts the server on the admin's favorites for the console
// (CMD-001).
function FavoriteStar({ id }: { id: string }) {
  const { t } = useTranslation();
  const favorites = useFavorites();
  const set = useSetFavorites();
  const on = favorites.data?.includes(id) ?? false;
  const label = t(on ? 'server.unfavorite' : 'server.favorite');
  return (
    <button
      type="button"
      aria-pressed={on}
      aria-label={label}
      title={label}
      disabled={!favorites.data || set.isPending}
      className="flex size-9 items-center justify-center rounded-md text-muted hover:text-text max-md:size-11"
      onClick={() => {
        const ids = favorites.data ?? [];
        set.mutate(on ? ids.filter((x) => x !== id) : [...ids, id]);
      }}
    >
      <Star aria-hidden className={cn('size-5', on && 'fill-warn text-warn')} />
    </button>
  );
}

function Head({ server, role }: { server: Server; role?: string }) {
  const { t, i18n } = useTranslation();
  const now = useNow();
  const phone = usePhone();
  const admin = isAdmin(role);
  const profiles = useProfiles();
  const agents = useAgents(role === 'rcon_admin' && !!server.agent_id);
  const commands = useAllowedCommands(server.id, !admin);
  const status = cardStatus(server);
  const tone = toneOf[status];
  const c = server.runtime?.container;
  const profile = topProfile(t, server.profile_ids, profiles.data ?? []) || undefined;
  // Only the RCON admin may read the agents; the server admin sees the
  // state alone (F10).
  const agent = agents.data?.find((a) => a.id === server.agent_id);
  const agentName = agent?.name;
  const lng = i18n.language;
  return (
    <section
      aria-label={server.name}
      className={cn(
        'flex flex-wrap items-start justify-between gap-4 rounded-lg border border-l-4 border-border bg-surface p-card max-md:gap-2 max-md:p-3',
        edge[tone],
      )}
    >
      {phone && (
        <Link
          to="/consoles"
          aria-label={t('nav.consoles')}
          title={t('nav.consoles')}
          className="flex size-11 shrink-0 items-center justify-center rounded-md border border-control"
        >
          <ChevronLeft aria-hidden className="size-5" />
        </Link>
      )}
      <div className="flex min-w-0 flex-col gap-2 max-md:flex-1">
        <div className="flex flex-wrap items-center gap-3 max-md:gap-x-2 max-md:gap-y-0">
          {admin && <FavoriteStar id={server.id} />}
          <span className={cn('flex items-center gap-1.5 text-body', text[tone])}>
            <span className={cn('size-2 rounded-full', dot[tone])} aria-hidden />
            {status === 'running' && c?.started_at
              ? t('server.runningSince', { span: span(t, now - Date.parse(c.started_at)) })
              : t(`status.${status}`)}
          </span>
        </div>
        <div className="flex flex-wrap gap-x-5 gap-y-1 text-body max-md:gap-x-3">
          {profile && (
            <span className="max-md:hidden">
              <span className="text-muted">{t('server.profile')}</span> {profile}
            </span>
          )}
          {server.runtime?.players !== undefined && (
            <Fact label={t('server.players')}>
              {t('card.playersValue', { count: server.runtime.players })}
            </Fact>
          )}
          {server.runtime?.game_version && (
            <Fact label={t('card.version')}>
              <ForeignText text={stripCodes(server.runtime.game_version)} />
            </Fact>
          )}
          {c?.cpu_percent !== undefined && (
            <Fact label={t('card.cpu')}>
              {t('card.percent', { value: Math.round(c.cpu_percent) })}
            </Fact>
          )}
          {c?.mem_bytes !== undefined && !!c.mem_limit && (
            <Fact label={t('card.ram')}>
              {t('card.memory', {
                used: decimal(lng, gib(c.mem_bytes)),
                limit: decimal(lng, gib(c.mem_limit)),
              })}
            </Fact>
          )}
          {admin && server.agent_id && c && (
            <span className="max-md:hidden">
              <span className="text-muted">{t('server.agent')}</span>{' '}
              {agentName && (
                <span className="mr-1">
                  <ForeignText text={agentName} />
                </span>
              )}
              <span className={c.agent_connected ? 'text-ok' : 'text-danger'}>
                {t(c.agent_connected ? 'server.agentConnected' : 'server.agentGone')}
              </span>
              {dockerHostParts(agent).any && (
                <span className="ml-2">
                  <span className="text-muted">{t('agents.dockerHost')}</span>{' '}
                  <DockerHost agent={agent} />
                </span>
              )}
            </span>
          )}
          {!admin && commands.data && (
            <span>
              <span className="text-muted">{t('server.commandList')}</span>{' '}
              {t('server.commandCount', { count: commands.data.commands.length })}
            </span>
          )}
        </div>
      </div>
      <ServerActions server={server} role={role} />
    </section>
  );
}

// ServerLayout is the server page (Design 6.1, 6.4, UI-011): breadcrumb,
// head with status and actions, and the tabs of the role (Design 6.3).
export function ServerLayout() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const role = session ? roleOf(session) : undefined;
  const server = useServer();
  const zones = useZones(isAdmin(role));
  if (!server) return <p className="text-body text-muted">{t('app.loading')}</p>;
  // The zone of the server, not the Unassigned one (Design 9.6).
  const group = zones.data?.find((z) => !z.is_unassigned && z.server_ids.includes(server.id));
  const tabs = tabsFor(role, !!server.agent_id, agentCan(server, 'logs'));
  // The head of every page (FB-13): the name, the breadcrumb as its line
  // and the tabs; status, facts and actions follow below the tabs.
  return (
    <div className="flex flex-col gap-section">
      <PageHeader
        title={
          <span className="font-mono">
            <ServerNumber number={server.number} />
            <bdi>{server.name}</bdi>
          </span>
        }
        titleText={server.name}
        description={
          <nav aria-label={t('server.breadcrumb')}>
            {/* On a phone the back arrow of the head links to Servers. */}
            <Link to="/consoles" className="underline max-md:hidden">
              {t('nav.consoles')}
            </Link>
            <span className="md:hidden">{t('nav.consoles')}</span>
            {group && (
              <>
                {' / '}
                <bdi className="uppercase">{group.name}</bdi>
              </>
            )}
            {' / '}
            <bdi className="text-text">{server.name}</bdi>
          </nav>
        }
        descriptionText={[t('nav.consoles'), group?.name.toUpperCase(), server.name]
          .filter(Boolean)
          .join(' / ')}
        tabs={
          <TabBar
            label={t('server.tabs')}
            exact={false}
            tabs={tabs.map((tab) => ({
              to: `/consoles/$serverId/${tab}`,
              params: { serverId: server.id },
              label: t(`server.tab.${tab}`),
            }))}
          />
        }
      />
      <Head server={server} role={role} />
      <Outlet />
    </div>
  );
}
