// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { useServers } from '@/api/servers';
import { useSession } from '@/api/session';
import {
  invitesKey,
  patchUser,
  managedUsersKey,
  outcome,
  useInvites,
  useManagedUsers,
  type Invite,
  type Outcome,
  type Role,
  type User,
} from '@/api/users';
import { useAreas, useZoneAssignments } from '@/api/zones';
import { roleOf } from '@/nav';
import { OwnedObjects } from '@/pages/admin/OwnedObjects';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { cell, headCell, rowButton } from '@/components/DenseTable';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { ago, span, useNow } from '@/lib/format';
import { usePhone } from '@/lib/phone';
import { useShortcuts } from '@/lib/shortcuts';
import { useUndo } from '@/lib/undo';
import { cn } from '@/lib/utils';
import { BulkResults } from './BulkResults';
import { Card, Cards } from './Cards';
import { InviteAssignDialog } from './InviteAssign';
import { UnassignedUsers } from './UnassignedUsers';
import { PhoneNote } from './PhoneNote';
import { UserPanel } from './UserPanel';
import { PageHeader } from '@/components/PageHeader';

type Status = 'all' | 'active' | 'locked' | 'invited';

const initials = (p: string) =>
  p
    .replace(/[^\p{L}\p{N}]/gu, '')
    .slice(0, 2)
    .toUpperCase();

// UsersPage is the user administration (UI-007, UI-008, AUTH-009): the
// managed users and open invitations with search, filters, multiple
// selection with mass actions and a side panel. The backend limits all to
// the caller's area (Design 3.6); the page only hides. A phone reads;
// locking, unlocking and ending sessions stay in the panel (UI-012, revision 2.4
// candidate 26).
export function UsersPage() {
  const { t } = useTranslation();
  const phone = usePhone();
  const qc = useQueryClient();
  const now = useNow(30_000);
  const { saved, undoLast, guard } = useUndo();
  const { data: session } = useSession();
  const role = session ? roleOf(session) : undefined;
  const admin = role === 'rcon_admin' || role === 'server_admin';
  const users = useManagedUsers();
  const invites = useInvites();
  const servers = useServers();
  const areas = useAreas(admin);
  const assignments = useZoneAssignments();
  const list = users.data ?? [];

  const [q, setQ] = useState('');
  const [roleFilter, setRoleFilter] = useState<Role | 'all'>('all');
  const [status, setStatus] = useState<Status>('all');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [open, setOpen] = useState<string | null>(null);
  const [locking, setLocking] = useState(false);
  const [invite, setInvite] = useState<{ key: number } | null>(null);
  const [results, setResults] = useState<{ title: string; items: Outcome[] } | null>(null);
  const [removing, setRemoving] = useState(false);
  const [withdrawing, setWithdrawing] = useState<Invite | null>(null);
  const search = useRef<HTMLInputElement>(null);
  const roleId = useId();
  const statusId = useId();

  useShortcuts({
    '/': () => search.current?.focus(),
    i: () => !phone && setInvite({ key: Date.now() }),
    Escape: () => guard(() => setOpen(null)),
    z: undoLast,
  });

  const serverNames = new Map((servers.data ?? []).map((s) => [s.id, s.name]));
  // The servers a user administers and his assignments per zone (Design
  // 9.6); names come from the lists, an ID missing there is never shown.
  const adminOf = (u: User) =>
    (areas.data ?? [])
      .filter((a) => a.admins.some((x) => x.id === u.id))
      .flatMap((a) => a.server_ids);
  const zonesOf = (u: User) => (assignments.data ?? []).filter((a) => a.user_id === u.id);
  // roleText is the highest role a member has somewhere (ROLE-011).
  const roleText = (u: User): Role => {
    if (u.role === 'rcon_admin' || adminOf(u).length > 0) {
      return u.role === 'rcon_admin' ? 'rcon_admin' : 'server_admin';
    }
    const z = zonesOf(u);
    if (z.some((a) => a.role === 'moderator')) return 'moderator';
    return z.length > 0 ? 'supporter' : u.role;
  };
  const scopeText = (u: User): string => {
    if (u.role === 'rcon_admin') return t('admin.allServers');
    if (!servers.isSuccess) return '';
    return [
      ...adminOf(u).map((id) => serverNames.get(id) ?? t('admin.unknownServer')),
      ...zonesOf(u).map((a) => a.zone_name ?? ''),
    ]
      .filter(Boolean)
      .join(', ');
  };

  const needle = q.trim().toLowerCase();
  const shown = list.filter(
    (u) =>
      (roleFilter === 'all' || roleText(u) === roleFilter) &&
      (status === 'all' ||
        (status === 'locked' ? u.disabled : status === 'active' ? !u.disabled : false)) &&
      (!needle ||
        u.pseudonym.toLowerCase().includes(needle) ||
        (u.first_name ?? '').toLowerCase().includes(needle) ||
        (u.last_name ?? '').toLowerCase().includes(needle) ||
        scopeText(u).toLowerCase().includes(needle)),
  );
  const openInvites = (invites.data ?? []).filter(
    (i) =>
      !i.used_at &&
      (roleFilter === 'all' || i.role === roleFilter) &&
      (status === 'all' || status === 'invited'),
  );
  const chosen = list.filter((u) => selected.has(u.id));
  // Who made an invitation: only the RCON admin sees those of others.
  const inviter = (i: Invite) =>
    i.created_by === session?.user.id
      ? ''
      : (list.find((u) => u.id === i.created_by)?.pseudonym ?? '');
  // The backend lets the RCON admin withdraw any, everyone else his own.
  const mayWithdraw = (i: Invite) => role === 'rcon_admin' || i.created_by === session?.user.id;
  // R2: an admin of the area approves an invitation of a moderator, never
  // its creator (ROLE-014, ROLE-015); the backend decides.
  const waiting = (i: Invite) => i.status === 'pending_approval';
  const mayApprove = (i: Invite) =>
    waiting(i) &&
    (role === 'rcon_admin' || role === 'server_admin') &&
    i.created_by !== session?.user.id;
  const approve = async (i: Invite) => {
    await outcome(i.id, async () =>
      must(await api.POST('/invites/{id}/approve', { params: { path: { id: i.id } } })),
    );
    void qc.invalidateQueries({ queryKey: invitesKey });
  };
  const withdraw = async (i: Invite) => {
    await outcome(i.id, async () =>
      must(await api.DELETE('/invites/{id}', { params: { path: { id: i.id } } })),
    );
    void qc.invalidateQueries({ queryKey: invitesKey });
  };
  const panelUser = list.find((u) => u.id === open);

  // A mass action runs per user and reports each outcome (UI-007): no
  // overall success when some fail.
  // run gives back how to restore the user, for Undo (D-048).
  type Restore = () => Promise<Outcome>;
  const bulk = async (title: string, run: (u: User) => Promise<Restore | undefined>) => {
    const targets = chosen;
    const restores: Restore[] = [];
    const refresh = () => void qc.invalidateQueries({ queryKey: managedUsersKey });
    const items = await Promise.all(
      targets.map((u) =>
        outcome(u.id, async () => {
          const r = await run(u);
          if (r) restores.push(r);
        }),
      ),
    );
    setResults({ title, items });
    refresh();
    if (restores.length === 0) return;
    saved(t('admin.undo.bulk', { action: title, count: restores.length }), () => {
      void (async () => {
        // Each user reports on his own, as with the action itself.
        const undone = await Promise.all(restores.map((r) => r()));
        setResults({ title: t('undo.undo'), items: undone });
        refresh();
      })();
    });
  };
  const setDisabled = (u: User, disabled: boolean) => patchUser(u.id, u.version, { disabled });
  const lock = () =>
    bulk(t('admin.lock'), async (u) => {
      await setDisabled(u, true);
      return undefined;
    });
  // An unlock has no Undo: that would lock without the question.
  const unlock = () =>
    bulk(t('admin.unlock'), async (u) => {
      await setDisabled(u, false);
      return undefined;
    });

  const toggle = (id: string) =>
    setSelected((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const select = 'h-9 max-md:h-11 rounded-md border border-control bg-surface px-2 text-sm';
  const locked = list.filter((u) => u.disabled).length;
  const pendingInvites = (invites.data ?? []).filter(
    (i) => !i.used_at && Date.parse(i.expires_at) > now,
  ).length;

  return (
    <div className="flex flex-col gap-4 xl:flex-row xl:items-start">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <PageHeader
          title={t('nav.users')}
          description={t(
            role === 'moderator'
              ? 'admin.explainModerator'
              : role === 'rcon_admin'
                ? 'admin.explainRcon'
                : 'admin.explain',
          )}
          actions={
            !phone && (
              <Button onClick={() => setInvite({ key: Date.now() })}>{t('invite14.title')}</Button>
            )
          }
        >
          <p className="text-sm text-muted">
            {[
              t('admin.summary', { count: list.length, locked }),
              t('admin.invitesOpen', { count: pendingInvites }),
            ].join(' · ')}
          </p>
        </PageHeader>
        <PhoneNote users />
        <UnassignedUsers rconAdmin={role === 'rcon_admin'} readOnly={phone} />

        <div className="flex flex-wrap gap-2">
          <Input
            ref={search}
            type="search"
            className="w-full sm:w-72"
            placeholder={t('admin.search')}
            aria-label={t('admin.searchLabel')}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <label htmlFor={roleId} className="sr-only">
            {t('admin.filterRole')}
          </label>
          <select
            id={roleId}
            className={select}
            value={roleFilter}
            onChange={(e) => setRoleFilter(e.target.value as Role | 'all')}
          >
            <option value="all">{t('admin.allRoles')}</option>
            {(['server_admin', 'moderator', 'supporter'] as const).map((r) => (
              <option key={r} value={r}>
                {t(`role.${r}`)}
              </option>
            ))}
          </select>
          <label htmlFor={statusId} className="sr-only">
            {t('admin.filterStatus')}
          </label>
          <select
            id={statusId}
            className={select}
            value={status}
            onChange={(e) => setStatus(e.target.value as Status)}
          >
            {(['all', 'active', 'locked', 'invited'] as const).map((s) => (
              <option key={s} value={s}>
                {t(`admin.status.${s}`)}
              </option>
            ))}
          </select>
        </div>

        {chosen.length > 0 && !phone && (
          <div
            role="toolbar"
            aria-label={t('admin.bulk.label')}
            className="flex flex-wrap items-center gap-2 rounded-lg border border-accent bg-surface-raised p-3"
          >
            <span className="font-semibold">
              {t('admin.bulk.selected', { count: chosen.length })}
            </span>
            <Button variant="outline" size="sm" onClick={() => setLocking(true)}>
              {t('admin.lock')}
            </Button>
            <Button variant="outline" size="sm" onClick={() => void unlock()}>
              {t('admin.unlock')}
            </Button>
            <Button
              variant="outline"
              size="sm"
              className="border-danger text-danger"
              onClick={() => setRemoving(true)}
            >
              {t('admin.remove')}
            </Button>
          </div>
        )}

        {phone ? (
          <Cards
            label={t('nav.users')}
            empty={
              shown.length === 0 && openInvites.length === 0
                ? t(users.isPending ? 'app.loading' : 'admin.noMatch')
                : undefined
            }
          >
            {shown.map((u) => (
              <Card
                key={u.id}
                mono
                title={<bdi>{u.pseudonym}</bdi>}
                selected={open === u.id}
                onOpen={() => guard(() => setOpen(u.id))}
                facts={[
                  { label: t('admin.role'), value: t(`role.${roleText(u)}`) },
                  {
                    label: t('admin.statusLabel'),
                    value: t(u.disabled ? 'admin.status.locked' : 'admin.status.active'),
                    className: u.disabled ? 'text-danger' : 'text-ok',
                  },
                ]}
              />
            ))}
            {openInvites.map((i) => {
              const expired = Date.parse(i.expires_at) <= now;
              return (
                <Card
                  key={i.id}
                  title={t('admin.invitation')}
                  facts={[
                    { label: t('admin.role'), value: t(`role.${i.role}`) },
                    {
                      label: t('admin.statusLabel'),
                      value: t(
                        expired
                          ? 'admin.expired'
                          : waiting(i)
                            ? 'admin.inviteWaiting'
                            : 'admin.inviteOpen',
                      ),
                      className: expired ? 'text-muted' : 'text-warn',
                    },
                    { label: t('admin.inviteCreated'), value: ago(t, i.created_at, now) },
                    ...(expired
                      ? []
                      : [
                          {
                            label: t('admin.inviteExpires'),
                            value: t('admin.expiresIn', {
                              span: span(t, Date.parse(i.expires_at) - now),
                            }),
                          },
                        ]),
                    ...(inviter(i)
                      ? [{ label: t('admin.invitedBy'), value: <bdi>{inviter(i)}</bdi> }]
                      : []),
                  ]}
                />
              );
            })}
          </Cards>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-border bg-surface">
            <table className="w-full text-sm">
              <thead className="text-left text-muted">
                <tr>
                  <th className={`w-10 ${cell}`}>
                    <input
                      type="checkbox"
                      aria-label={t('admin.selectAll')}
                      checked={shown.length > 0 && shown.every((u) => selected.has(u.id))}
                      onChange={(e) =>
                        setSelected(e.target.checked ? new Set(shown.map((u) => u.id)) : new Set())
                      }
                    />
                  </th>
                  <th className={headCell}>{t('login.pseudonym')}</th>
                  <th className={headCell}>{t('admin.role')}</th>
                  <th className={headCell}>{t('admin.groupsScope')}</th>
                  <th className={headCell}>{t('admin.lastActive')}</th>
                  <th className={headCell}>{t('admin.statusLabel')}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((u) => (
                  <tr
                    key={u.id}
                    aria-selected={open === u.id}
                    className={cn(
                      'border-t border-border',
                      (selected.has(u.id) || open === u.id) && 'bg-surface-raised',
                    )}
                  >
                    <td className={cell}>
                      <input
                        type="checkbox"
                        aria-label={t('admin.select', { name: u.pseudonym })}
                        checked={selected.has(u.id)}
                        onChange={() => toggle(u.id)}
                      />
                    </td>
                    <td className={cell}>
                      <button
                        type="button"
                        className="flex items-center gap-2 font-mono hover:underline"
                        onClick={() => guard(() => setOpen(u.id))}
                      >
                        <span
                          className="flex size-7 items-center justify-center rounded-full bg-surface-raised text-xs lg:size-5 lg:text-[0.625rem]"
                          aria-hidden
                        >
                          {initials(u.pseudonym)}
                        </span>
                        <bdi>{u.pseudonym}</bdi>
                      </button>
                    </td>
                    <td className={cell}>
                      <span className="rounded border border-border px-1.5 text-xs">
                        {t(`role.${roleText(u)}`)}
                      </span>
                    </td>
                    <td className={`max-w-64 wrap-anywhere md:truncate ${cell}`}>
                      <bdi>{scopeText(u)}</bdi>
                    </td>
                    <td className={`${cell} text-muted`}>
                      {u.last_login_at ? ago(t, u.last_login_at, now) : t('admin.never')}
                    </td>
                    <td className={cn(cell, u.disabled ? 'text-danger' : 'text-ok')}>
                      {t(u.disabled ? 'admin.status.locked' : 'admin.status.active')}
                    </td>
                  </tr>
                ))}
                {openInvites.map((i) => {
                  const expired = Date.parse(i.expires_at) <= now;
                  return (
                    <tr key={i.id} data-testid="invite" className="border-t border-border">
                      <td className={cell} />
                      <td className={`${cell} font-medium`}>{t('admin.invitation')}</td>
                      <td className={cell}>
                        <span className="rounded border border-border px-1.5 text-xs">
                          {t(`role.${i.role}`)}
                        </span>
                      </td>
                      <td className={`${cell} text-muted`}>
                        {t('admin.inviteCreatedAgo', { when: ago(t, i.created_at, now) })}
                        {inviter(i) && (
                          <>
                            {' · '}
                            {t('admin.invitedBy')} <bdi>{inviter(i)}</bdi>
                          </>
                        )}
                      </td>
                      <td className={`${cell} text-muted`}>
                        {!expired &&
                          t('admin.expiresIn', { span: span(t, Date.parse(i.expires_at) - now) })}
                      </td>
                      <td className={cell}>
                        <span className={expired ? 'text-muted' : 'text-warn'}>
                          {t(
                            expired
                              ? 'admin.expired'
                              : waiting(i)
                                ? 'admin.inviteWaiting'
                                : 'admin.inviteOpen',
                          )}
                        </span>
                        {mayApprove(i) && !expired && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className={cn('ml-2', rowButton)}
                            onClick={() => void approve(i)}
                          >
                            {t('admin.approveInvite')}
                          </Button>
                        )}
                        {mayWithdraw(i) && (
                          <Button
                            variant="ghost"
                            size="sm"
                            className={cn('ml-2', rowButton)}
                            onClick={() => setWithdrawing(i)}
                          >
                            {t('admin.withdraw')}
                          </Button>
                        )}
                      </td>
                    </tr>
                  );
                })}
                {shown.length === 0 && openInvites.length === 0 && (
                  <tr>
                    <td colSpan={6} className="p-6 text-center text-muted">
                      {t(users.isPending ? 'app.loading' : 'admin.noMatch')}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {panelUser && (
        <UserPanel
          key={panelUser.id}
          user={panelUser}
          callerRole={role}
          readOnly={phone}
          onClose={() => guard(() => setOpen(null))}
        />
      )}

      {invite && (
        <InviteAssignDialog
          key={invite.key}
          open
          rconAdmin={role === 'rcon_admin'}
          onClose={() => setInvite(null)}
        />
      )}
      <BulkResults
        title={results?.title ?? ''}
        results={results?.items ?? null}
        users={list}
        onClose={() => {
          setResults(null);
          setSelected(new Set());
        }}
      />
      <ConfirmDialog
        open={removing}
        title={t('admin.removeTitle', { count: chosen.length })}
        text={t('admin.removeText')}
        action={t('admin.remove')}
        onClose={() => setRemoving(false)}
        onConfirm={() => {
          setRemoving(false);
          void bulk(t('admin.remove'), async (u) => {
            must(await api.DELETE('/users/{id}', { params: { path: { id: u.id } } }));
            return undefined;
          });
        }}
      >
        <OwnedObjects ids={chosen.map((u) => u.id)} />
      </ConfirmDialog>
      <ConfirmDialog
        open={!!withdrawing}
        title={t('admin.withdrawTitle')}
        text={t('admin.withdrawText')}
        action={t('admin.withdraw')}
        onClose={() => setWithdrawing(null)}
        onConfirm={() => {
          const i = withdrawing;
          setWithdrawing(null);
          if (i) void withdraw(i);
        }}
      />
      <ConfirmDialog
        open={locking}
        title={t('admin.lockManyTitle', { count: chosen.length })}
        text={t('admin.lockText')}
        action={t('admin.lock')}
        onClose={() => setLocking(false)}
        onConfirm={() => {
          setLocking(false);
          void lock();
        }}
      />
    </div>
  );
}
