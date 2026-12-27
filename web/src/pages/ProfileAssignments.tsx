// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { Check, LogOut, X } from 'lucide-react';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import { meKey, useMe } from '@/api/me';
import { useServers } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { ownAssignmentsKey, useOwnAssignments } from '@/api/zones';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { DataTable, type Column } from '@/components/layout/DataTable';
import { PageHeader } from '@/components/PageHeader';
import { TabBar } from '@/components/TabBar';
import { Button } from '@/components/ui/button';
import { reasonText } from '@/lib/admin';
import { useText } from '@/lib/message';

type Leave = { id: string; title: string; text: string };
type Row = {
  id: string;
  role: ReactNode;
  where: ReactNode;
  servers: ReactNode;
  actions: ReactNode;
};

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
  const [error, setError] = useText();
  const serverNames = (ids: string[]) =>
    ids.map((id) => servers.data?.find((s) => s.id === id)?.name ?? id).join(', ');

  const refresh = () => {
    for (const key of [ownAssignmentsKey, meKey, sessionKey, ['servers']]) {
      void qc.invalidateQueries({ queryKey: key });
    }
  };
  const run = async (call: () => Promise<{ error?: unknown; response: Response }>) => {
    setError();
    try {
      const r = await call();
      if (!r.response.ok) must(r);
      refresh();
    } catch (e) {
      setError((t) => reasonText(t, e instanceof ApiError ? e.problem : undefined));
    }
  };
  const doLeave = (id: string) => {
    setLeave(null);
    void run(() => api.POST('/me/assignments/{id}/leave', { params: { path: { id } } }));
  };

  const data = own.data;
  const rows = data ? data.assignments.length + data.admin_areas.length + data.invites.length : 0;
  const last = rows === 1;

  const leaveButton = (label: string, l: Leave) => (
    <Button variant="quiet" size="icon" aria-label={label} onClick={() => setLeave(l)}>
      <LogOut aria-hidden className="size-4" />
    </Button>
  );
  const answer = (id: string, verb: 'accept' | 'decline') => {
    const path = verb === 'accept' ? '/me/invites/{id}/accept' : '/me/invites/{id}/decline';
    void run(() => api.POST(path, { params: { path: { id } } }));
  };
  // One row per server admin role, assignment and open invitation.
  const table: Row[] = data
    ? [
        ...data.admin_areas.map((a) => {
          const names = serverNames(a.server_ids);
          return {
            id: a.id,
            role: t('role.server_admin'),
            where: t('assignments.area'),
            servers: <span className="font-mono">{names}</span>,
            actions: leaveButton(t('assignments.leaveAdmin', { servers: names }), {
              id: a.id,
              title: t('assignments.leaveAdminTitle'),
              text: t('assignments.leaveAdminText', { servers: names }),
            }),
          };
        }),
        ...data.assignments.map((a) => {
          const zone = a.zone_name ?? a.zone_id;
          return {
            id: a.id,
            role: (
              <>
                {t(`role.${a.role}`)}
                {a.status === 'pending_approval' && (
                  <span className="ml-2 text-hint text-warn">{t('zones.awaitingApproval')}</span>
                )}
              </>
            ),
            where: t('assignments.zone', { zone }),
            servers: <span className="text-muted">–</span>,
            actions: leaveButton(t('assignments.leaveZone', { zone }), {
              id: a.id,
              title: t('assignments.leaveZoneTitle', { zone }),
              text: t('assignments.leaveZoneText'),
            }),
          };
        }),
        ...data.invites.map((i) => ({
          id: i.id,
          role: (
            <>
              {i.role === 'member' ? t('invite14.member') : t(`role.${i.role}`)}
              <span className="ml-2 rounded-full border border-accent px-2 text-hint text-accent">
                {t('assignments.invitationOpen')}
              </span>
            </>
          ),
          where: t('assignments.zones', { count: i.zone_ids?.length ?? 0 }),
          servers: <span className="text-muted">–</span>,
          actions: (
            <span className="whitespace-nowrap">
              <Button
                variant="quiet"
                size="icon"
                aria-label={t('assignments.accept')}
                onClick={() => answer(i.id, 'accept')}
              >
                <Check aria-hidden className="size-4 text-ok" />
              </Button>
              <Button
                variant="quiet"
                size="icon"
                aria-label={t('assignments.decline')}
                onClick={() => answer(i.id, 'decline')}
              >
                <X aria-hidden className="size-4 text-danger" />
              </Button>
            </span>
          ),
        })),
      ]
    : [];
  const columns: Column<Row>[] = [
    { key: 'role', header: t('assignments.role'), cell: (r) => r.role },
    { key: 'where', header: t('assignments.where'), cell: (r) => r.where },
    { key: 'servers', header: t('assignments.servers'), cell: (r) => r.servers },
    {
      key: 'actions',
      header: t('assignments.actions'),
      cell: (r) => r.actions,
      className: 'text-right',
    },
  ];

  return (
    <div className="flex flex-col gap-section">
      <PageHeader
        title={t('nav.profile')}
        description={t('assignments.description')}
        tabs={<ProfileTabs current="assignments" />}
      />
      {error && (
        <p role="alert" className="text-body text-danger">
          {error}
        </p>
      )}
      {data && (
        <DataTable
          label={t('assignments.tab.assignments')}
          columns={columns}
          rows={table}
          rowKey={(r) => r.id}
          empty={t('assignments.none')}
        />
      )}
      {data && data.admin_areas.length > 0 && me.data && (
        <label className="flex items-start gap-2 text-body max-md:min-h-11">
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
            <span className="block text-hint text-muted">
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
          {last && <p className="text-body text-warn">{t('assignments.lastOne')}</p>}
        </ConfirmDialog>
      )}
    </div>
  );
}

// ProfileTabs switch between the profile and the assignments (D-126).
export function ProfileTabs({ current }: { current: 'profile' | 'assignments' }) {
  const { t } = useTranslation();
  return (
    <TabBar
      label={t('nav.profile')}
      current={current === 'profile' ? '/profile' : '/profile/assignments'}
      tabs={[
        { to: '/profile', label: t('assignments.tab.profile') },
        { to: '/profile/assignments', label: t('assignments.tab.assignments') },
      ]}
    />
  );
}
