// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { useLiveServers } from '@/api/live-servers';
import { useMe } from '@/api/me';
import { messagesKey, messageTitle } from '@/api/messages';
import { useAgents, useUsers, type Server } from '@/api/servers';
import { useSession } from '@/api/session';
import { useInvites } from '@/api/users';
import { useZoneAssignments } from '@/api/zones';
import { ForeignText } from '@/components/ForeignText';
import { PageHeader } from '@/components/PageHeader';
import { ago, useNow } from '@/lib/format';
import { cardStatus, summaryOf, toneOf, type CardStatus } from '@/lib/status';
import { cn } from '@/lib/utils';
import { roleOf } from '@/nav';
import { formatDateTime } from '@/lib/datetime';

// The pages the overview leads to; the router builds them from the navigation.
const agentsPage: string = '/admin/agents';
const usersPage: string = '/admin/users';
const messagesPage: string = '/messages';
const yoursMax = 8;
const latestMax = 3;

const dot = { ok: 'bg-ok', warn: 'bg-warn', danger: 'bg-danger', muted: 'bg-muted' };

function Tile({
  label,
  value,
  sub,
  alert,
}: {
  label: string;
  value: string;
  sub?: ReactNode;
  alert?: boolean;
}) {
  return (
    <section
      aria-label={label}
      className={cn('rounded-lg border bg-surface p-4', alert ? 'border-danger' : 'border-border')}
    >
      <h2 className="text-sm text-muted">{label}</h2>
      <p className={cn('font-mono text-2xl font-semibold', alert && 'text-danger')}>{value}</p>
      {sub && <p className="text-sm text-muted">{sub}</p>}
    </section>
  );
}

function Panel({
  title,
  link,
  children,
}: {
  title: string;
  link?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section aria-label={title} className="rounded-lg border border-border bg-surface">
      <div className="flex items-baseline justify-between gap-3 px-4 pt-3 pb-2">
        <h2 className="text-sm font-semibold">{title}</h2>
        {link}
      </div>
      {children}
    </section>
  );
}

interface Notice {
  key: string;
  tone: 'warn' | 'danger' | 'muted';
  name: ReactNode;
  text: string;
  time?: string;
  link: ReactNode;
}

const link = 'tap text-accent underline';

// reason tells why a server is in error (UI-003).
function reason(t: (k: string) => string, s: Server, st: CardStatus): string {
  if (st === 'restartLoop') return t('health.restartLoop');
  let base = t(`status.${st}`);
  if (st === 'authFailed' || s.status === 'auth_failed') base = t('health.rconAuth');
  else if (st === 'certMismatch' || s.status === 'cert_mismatch') base = t('health.certMismatch');
  else if (st === 'rconError' || st === 'offline') base = t('health.rconOffline');
  return st === 'rconError' ? `${base} · ${t('health.containerRunning')}` : base;
}

// HomePage is the overview of every role (UI-002, D-222): what needs the
// user now, the latest messages and his servers as short links; the full
// list is under Servers. Each part reads only what the role reads through
// the API today: agents for the RCON admin (UI-003), approvals for who may
// give them (R2). It only hides; the backend decides on every request.
export function HomePage() {
  const { t } = useTranslation();
  const now = useNow();
  const { data: session } = useSession();
  const rconAdmin = session?.user.role === 'rcon_admin';
  const approver = !!session && (rconAdmin || roleOf(session) === 'server_admin');
  const servers = useLiveServers();
  const agents = useAgents(rconAdmin);
  const users = useUsers(rconAdmin);
  const assignments = useZoneAssignments(approver);
  const invites = useInvites(approver);
  const messages = useQuery({
    queryKey: [...messagesKey, 'latest'],
    queryFn: async () =>
      must(await api.GET('/messages', { params: { query: { limit: latestMax } } })),
    enabled: !!session,
  });
  const me = useMe();
  const myId = session?.user.id;

  const all = servers.data ?? [];
  const states = all.map((s) => [s, cardStatus(s)] as const);
  const count = (part: 'running' | 'stopped' | 'error') =>
    states.filter(([, st]) => summaryOf(st) === part).length;
  const failing = states.filter(([, st]) => summaryOf(st) === 'error');
  const active = (agents.data ?? []).filter((a) => a.status === 'active');
  const gone = active.filter((a) => !a.connected);
  // Approvals another one asked for; nobody approves his own (R2).
  const waitingAssignments = approver
    ? (assignments.data ?? []).filter(
        (a) => a.status === 'pending_approval' && a.assigned_by !== myId,
      )
    : [];
  const waitingInvites = approver
    ? (invites.data ?? []).filter((i) => i.status === 'pending_approval' && i.created_by !== myId)
    : [];
  const waiting = waitingAssignments.length + waitingInvites.length;
  const review = (hash?: string) => (
    <Link to={usersPage} hash={hash} className={link}>
      {t('landing.review')}
    </Link>
  );

  const notices: Notice[] = [
    ...failing.map(([s, st]) => ({
      key: `server-${s.id}`,
      tone: toneOf[st] === 'warn' ? ('warn' as const) : ('danger' as const),
      name: <bdi>{s.name}</bdi>,
      text: reason(t, s, st),
      time:
        st === 'restartLoop' && s.runtime?.container?.started_at
          ? t('health.at', { time: formatDateTime(s.runtime.container.started_at) })
          : t('health.since', { time: formatDateTime(s.status_since) }),
      link: (
        <Link to="/servers/$serverId" params={{ serverId: s.id }} className={link}>
          {t('health.openServer')}
        </Link>
      ),
    })),
    ...(rconAdmin ? gone : []).map((a) => ({
      key: `agent-${a.id}`,
      tone: 'danger' as const,
      name: <ForeignText text={a.name} />,
      text: t('health.agentGone'),
      time: a.last_seen_at
        ? t('health.since', { time: formatDateTime(a.last_seen_at) })
        : undefined,
      link: (
        <Link to={agentsPage} hash={a.id} className={link}>
          {t('health.openAgents')}
        </Link>
      ),
    })),
    ...(rconAdmin ? (users.data ?? []).filter((u) => u.disabled) : []).map((u) => ({
      key: `user-${u.id}`,
      tone: 'muted' as const,
      name: <bdi>{u.pseudonym}</bdi>,
      text: t('health.userLocked'),
      link: (
        <Link to={usersPage} hash={u.id} className={link}>
          {t('health.openUser')}
        </Link>
      ),
    })),
    ...waitingAssignments.map((a) => ({
      key: `assignment-${a.id}`,
      tone: 'warn' as const,
      name: <bdi>{a.zone_name ?? ''}</bdi>,
      text: t('landing.assignmentWaits', { role: t(`role.${a.role}`) }),
      link: review(a.user_id),
    })),
    ...waitingInvites.map((i) => ({
      key: `invite-${i.id}`,
      tone: 'warn' as const,
      name: t('landing.invite'),
      text: t('landing.inviteWaits', { role: t(`role.${i.role}`) }),
      link: review(),
    })),
    ...(me.data?.pending_email
      ? [
          {
            key: 'email',
            tone: 'muted' as const,
            name: <bdi>{me.data.pending_email}</bdi>,
            text: t('landing.emailWaits'),
            link: (
              <Link to="/profile" className={link}>
                {t('landing.myProfile')}
              </Link>
            ),
          },
        ]
      : []),
  ];

  const latest = (messages.data?.items ?? []).slice(0, latestMax);

  return (
    <div className="flex flex-col gap-6">
      <PageHeader title={t('home.title')} description={t('home.explain')} />
      <div className="grid grid-cols-2 gap-3 xl:grid-cols-4">
        <Tile
          label={t('health.servers')}
          value={String(all.length)}
          sub={t('landing.serversSub', {
            running: count('running'),
            stopped: count('stopped'),
            error: count('error'),
          })}
          alert={failing.length > 0}
        />
        {rconAdmin && (
          <Tile
            label={t('landing.agents')}
            value={`${active.length - gone.length} / ${active.length}`}
            sub={t('health.agentsSub')}
            alert={gone.length > 0}
          />
        )}
        {approver && (
          <Tile
            label={t('landing.waiting')}
            value={String(waiting)}
            sub={t('landing.waitingSub')}
          />
        )}
        <Tile
          label={t('landing.unread')}
          value={String(messages.data?.unread ?? 0)}
          sub={
            <Link to={messagesPage} className={link}>
              {t('landing.allMessages')}
            </Link>
          }
        />
      </div>

      <Panel title={t('landing.attention')}>
        {notices.length === 0 ? (
          <p className="px-4 pb-3 text-sm text-muted">{t('landing.nothing')}</p>
        ) : (
          <ul>
            {notices.map((n) => (
              <li
                key={n.key}
                className="flex flex-wrap items-baseline gap-x-3 gap-y-1 border-t border-border px-4 py-2.5 text-sm"
              >
                {/* On a phone the time and the link wrap below the text. */}
                <div className="flex min-w-0 flex-1 basis-64 items-baseline gap-x-3">
                  <span
                    className={cn('size-2 shrink-0 self-center rounded-full', dot[n.tone])}
                    aria-hidden
                  />
                  <span className="min-w-0 wrap-anywhere md:truncate font-mono font-semibold">
                    {n.name}
                  </span>
                  <span className="min-w-0 text-muted">{n.text}</span>
                </div>
                <div className="ml-5 flex items-baseline gap-x-3 sm:ml-auto">
                  {n.time && <span className="text-muted">{n.time}</span>}
                  {n.link}
                </div>
              </li>
            ))}
          </ul>
        )}
      </Panel>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        <Panel
          title={t('landing.latest')}
          link={
            <Link to={messagesPage} className={link}>
              {t('landing.allMessages')}
            </Link>
          }
        >
          {latest.length === 0 ? (
            <p className="px-4 pb-3 text-sm text-muted">{t('landing.noMessages')}</p>
          ) : (
            <ul>
              {latest.map((m) => (
                <li key={m.id} className="border-t border-border px-4 py-2.5 text-sm">
                  <p className={cn('wrap-anywhere', !m.read && 'font-semibold')}>
                    <ForeignText text={messageTitle(m.text)} />
                  </p>
                  <p className="text-muted">
                    <bdi>{m.sender.pseudonym}</bdi> · {ago(t, m.created_at, now)}
                  </p>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel
          title={t('landing.yours')}
          link={
            <Link to="/servers" className={link}>
              {t('landing.allServers')}
            </Link>
          }
        >
          {all.length === 0 ? (
            <p className="px-4 pb-3 text-sm text-muted">
              {t(servers.isPending ? 'app.loading' : 'home.empty')}
            </p>
          ) : (
            <ul className="flex flex-wrap gap-2 px-4 pb-3">
              {states.slice(0, yoursMax).map(([s, st]) => (
                <li key={s.id} className="max-w-full min-w-0">
                  <Link
                    to="/servers/$serverId"
                    params={{ serverId: s.id }}
                    data-status={st}
                    className="flex min-h-11 items-center gap-2 rounded-md border border-border px-3 font-mono text-sm wrap-anywhere hover:bg-surface-raised md:min-h-9"
                  >
                    <span
                      className={cn('size-2 shrink-0 rounded-full', dot[toneOf[st]])}
                      aria-hidden
                    />
                    <bdi>{s.name}</bdi>
                  </Link>
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>
    </div>
  );
}
