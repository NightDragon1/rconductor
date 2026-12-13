// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { Link } from '@tanstack/react-router';
import { Check, LogOut, X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import { meKey, useMe } from '@/api/me';
import { useServers } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { ownAssignmentsKey, useOwnAssignments } from '@/api/zones';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { PageHeader } from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { reasonText } from '@/lib/admin';

type Leave = { id: string; title: string; text: string };

// ProfileAssignmentsPage lists the own assignments, server admin roles
// and open invitations (UI-027, D-126): leave with a confirmation, accept
// or decline an invitation. The managers get a panel message (D-140).
export function ProfileAssignmentsPage() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const own = useOwnAssignments();
  const me = useMe();
  const servers = useServers();
  const [leave, setLeave] = useState<Leave | null>(null);
  const [error, setError] = useState('');
  const serverNames = (ids: string[]) =>
    ids.map((id) => servers.data?.find((s) => s.id === id)?.name ?? id).join(', ');

  const refresh = () => {
    for (const key of [ownAssignmentsKey, meKey, sessionKey, ['servers']]) {
      void qc.invalidateQueries({ queryKey: key });
    }
  };
  const run = async (call: () => Promise<{ error?: unknown; response: Response }>) => {
    setError('');
    try {
      const r = await call();
      if (!r.response.ok) must(r);
      refresh();
    } catch (e) {
      setError(reasonText(t, e instanceof ApiError ? e.problem : undefined));
    }
  };
  const doLeave = (id: string) => {
    setLeave(null);
    void run(() => api.POST('/me/assignments/{id}/leave', { params: { path: { id } } }));
  };

  const data = own.data;
  const rows = data ? data.assignments.length + data.admin_areas.length + data.invites.length : 0;
  const last = rows === 1;

  return (
    <div className="flex flex-col gap-4">
      <PageHeader title={t('nav.profile')} description={t('assignments.description')} />
      <ProfileTabs current="assignments" />
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      {data && rows === 0 && <p className="text-sm text-muted">{t('assignments.none')}</p>}
      {data && rows > 0 && (
        <div className="overflow-x-auto rounded-lg border border-border bg-surface">
          <table className="w-full text-sm">
            <thead>
              <tr className="text-left text-xs text-muted">
                <th className="p-2">{t('assignments.role')}</th>
                <th className="p-2">{t('assignments.where')}</th>
                <th className="p-2">{t('assignments.servers')}</th>
                <th className="p-2 text-right">{t('assignments.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {data.admin_areas.map((a) => {
                const names = serverNames(a.server_ids);
                return (
                  <tr key={a.id} className="border-t border-border">
                    <td className="p-2">{t('role.server_admin')}</td>
                    <td className="p-2">{t('assignments.area')}</td>
                    <td className="p-2 font-mono">{names}</td>
                    <td className="p-2 text-right">
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={t('assignments.leaveAdmin', { servers: names })}
                        onClick={() =>
                          setLeave({
                            id: a.id,
                            title: t('assignments.leaveAdminTitle'),
                            text: t('assignments.leaveAdminText', { servers: names }),
                          })
                        }
                      >
                        <LogOut aria-hidden className="size-4" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
              {data.assignments.map((a) => {
                const zone = a.zone_name ?? a.zone_id;
                return (
                  <tr key={a.id} className="border-t border-border">
                    <td className="p-2">
                      {t(`role.${a.role}`)}
                      {a.status === 'pending_approval' && (
                        <span className="ml-2 text-xs text-warn">
                          {t('zones.awaitingApproval')}
                        </span>
                      )}
                    </td>
                    <td className="p-2">{t('assignments.zone', { zone })}</td>
                    <td className="p-2 text-muted">–</td>
                    <td className="p-2 text-right">
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={t('assignments.leaveZone', { zone })}
                        onClick={() =>
                          setLeave({
                            id: a.id,
                            title: t('assignments.leaveZoneTitle', { zone }),
                            text: t('assignments.leaveZoneText'),
                          })
                        }
                      >
                        <LogOut aria-hidden className="size-4" />
                      </Button>
                    </td>
                  </tr>
                );
              })}
              {data.invites.map((i) => (
                <tr key={i.id} className="border-t border-border bg-surface-raised">
                  <td className="p-2">
                    {i.role === 'member' ? t('invite14.member') : t(`role.${i.role}`)}
                    <span className="ml-2 rounded-full border border-accent px-2 text-xs text-accent">
                      {t('assignments.invitationOpen')}
                    </span>
                  </td>
                  <td className="p-2">
                    {t('assignments.zones', { count: i.zone_ids?.length ?? 0 })}
                  </td>
                  <td className="p-2 text-muted">–</td>
                  <td className="p-2 text-right whitespace-nowrap">
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('assignments.accept')}
                      onClick={() =>
                        void run(() =>
                          api.POST('/me/invites/{id}/accept', { params: { path: { id: i.id } } }),
                        )
                      }
                    >
                      <Check aria-hidden className="size-4 text-ok" />
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon"
                      aria-label={t('assignments.decline')}
                      onClick={() =>
                        void run(() =>
                          api.POST('/me/invites/{id}/decline', { params: { path: { id: i.id } } }),
                        )
                      }
                    >
                      <X aria-hidden className="size-4 text-danger" />
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {data && data.admin_areas.length > 0 && me.data && (
        <label className="flex items-start gap-2 text-sm">
          <input
            type="checkbox"
            className="mt-1"
            checked={me.data.approve_supporter_invites === true}
            onChange={(e) => {
              const on = e.target.checked;
              void run(() => api.PATCH('/me', { body: { approve_supporter_invites: on } }));
            }}
          />
          <span>
            {t('assignments.approveSupporters')}
            <span className="block text-xs text-muted">
              {t('assignments.approveSupportersHint')}
            </span>
          </span>
        </label>
      )}
      {leave && (
        <ConfirmDialog
          open
          title={leave.title}
          text={leave.text}
          action={t('assignments.leave')}
          onConfirm={() => doLeave(leave.id)}
          onClose={() => setLeave(null)}
        >
          {last && <p className="text-sm text-warn">{t('assignments.lastOne')}</p>}
        </ConfirmDialog>
      )}
    </div>
  );
}

// ProfileTabs switch between the profile and the assignments (D-126).
export function ProfileTabs({ current }: { current: 'profile' | 'assignments' }) {
  const { t } = useTranslation();
  const tab = (to: '/profile' | '/profile/assignments', key: 'profile' | 'assignments') => (
    <Link
      to={to}
      aria-current={current === key ? 'page' : undefined}
      className={`tap min-h-11 px-3 py-2 text-sm ${
        current === key ? 'border-b-2 border-accent font-semibold' : 'text-muted'
      }`}
    >
      {t(`assignments.tab.${key}`)}
    </Link>
  );
  return (
    <nav aria-label={t('nav.profile')} className="flex gap-1 border-b border-border">
      {tab('/profile', 'profile')}
      {tab('/profile/assignments', 'assignments')}
    </nav>
  );
}
