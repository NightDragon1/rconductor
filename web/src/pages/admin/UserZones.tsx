// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must, patchVersioned } from '@/api/client';
import { managedUsersKey, type User } from '@/api/users';
import { zoneAssignmentsKey, useZones, type Assignment } from '@/api/zones';
import { Field } from '@/components/layout/Field';
import { Button } from '@/components/ui/button';
import { reasonText } from '@/lib/admin';
import { InviteAssignDialog } from './InviteAssign';
import { useText } from '@/lib/message';

// UserZones edits the assignments of one user in the side panel of Users
// (UI-028, D-127): command list, may manage supporters, approval and
// removal, each with the version read before (ROLE-019). The panel lists
// what the backend shows the caller; it decides every change.
export function UserZones({
  user,
  rconAdmin,
  readOnly,
}: {
  user: User;
  rconAdmin: boolean;
  readOnly: boolean;
}) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const zones = useZones();
  const key = [...zoneAssignmentsKey, 'user', user.id];
  const list = useQuery({
    queryKey: key,
    queryFn: async () =>
      must(await api.GET('/assignments', { params: { query: { user_id: user.id } } })).items,
  });
  const [error, setError] = useText();
  const [assign, setAssign] = useState(0);
  const refresh = () => {
    for (const k of [zoneAssignmentsKey, managedUsersKey])
      void qc.invalidateQueries({ queryKey: k });
  };
  const run = async (call: () => Promise<{ error?: unknown; response: Response }>) => {
    setError();
    try {
      must(await call());
      refresh();
    } catch (e) {
      const conflict = e instanceof ApiError && e.status === 409;
      setError((t) =>
        conflict
          ? t('zones.conflict')
          : reasonText(t, e instanceof ApiError ? e.problem : undefined),
      );
      if (conflict) refresh();
    }
  };
  const change = (
    a: Assignment,
    body: { command_list_id?: string; may_manage_supporters?: boolean },
  ) => run(() => patchVersioned('/assignments/{id}', a.version, { path: { id: a.id }, body }));
  const zoneName = (a: Assignment) =>
    a.zone_name ?? zones.data?.find((z) => z.id === a.zone_id)?.name ?? a.zone_id;

  return (
    <section aria-label={t('userZones.title')} className="flex flex-col gap-2">
      <h3 className="text-body font-medium">{t('userZones.title')}</h3>
      {list.data?.length === 0 && <p className="text-body text-muted">{t('userZones.none')}</p>}
      {(list.data ?? []).map((a) => (
        <div key={a.id} className="flex flex-col gap-2 rounded-md border border-border p-card">
          <div className="flex items-center justify-between gap-2">
            <span className="text-body font-semibold">
              {t('userZones.row', { role: t(`role.${a.role}`), zone: zoneName(a) })}
            </span>
            {!readOnly && (
              <Button
                variant="secondary"
                size="sm"
                onClick={() =>
                  void run(() =>
                    api.DELETE('/assignments/{id}', { params: { path: { id: a.id } } }),
                  )
                }
              >
                {t('userZones.remove')}
              </Button>
            )}
          </div>
          <ListChoice
            assignment={a}
            disabled={readOnly}
            onChange={(id) => void change(a, { command_list_id: id })}
          />
          {a.role === 'moderator' && (
            <label className="flex min-h-11 items-center gap-2 text-body">
              <input
                type="checkbox"
                checked={a.may_manage_supporters}
                disabled={readOnly}
                onChange={(e) => void change(a, { may_manage_supporters: e.target.checked })}
              />
              {t('invite14.mayManage')}
            </label>
          )}
          {a.status === 'pending_approval' && (
            <div className="flex items-center gap-2 text-body text-warn">
              {t('zones.awaitingApproval')}
              {!readOnly && (
                <Button
                  size="sm"
                  onClick={() =>
                    void run(() =>
                      api.POST('/assignments/{id}/approve', { params: { path: { id: a.id } } }),
                    )
                  }
                >
                  {t('userZones.approve')}
                </Button>
              )}
            </div>
          )}
        </div>
      ))}
      {error && (
        <p role="alert" className="text-body text-danger">
          {error}
        </p>
      )}
      {!readOnly && (
        <Button variant="secondary" className="self-start" onClick={() => setAssign(Date.now())}>
          {t('userZones.assign')}
        </Button>
      )}
      {!rconAdmin && <p className="text-hint text-muted">{t('userZones.accountRcon')}</p>}
      {assign > 0 && (
        <InviteAssignDialog
          key={assign}
          open
          rconAdmin={rconAdmin}
          userID={user.id}
          onClose={() => {
            setAssign(0);
            refresh();
          }}
        />
      )}
    </section>
  );
}

// ListChoice picks a command list of the assignment's area (M-9).
function ListChoice({
  assignment,
  disabled,
  onChange,
}: {
  assignment: Assignment;
  disabled: boolean;
  onChange: (id: string) => void;
}) {
  const { t } = useTranslation();
  const area = assignment.area_key;
  const lists = useQuery({
    queryKey: ['command-lists', 'area', area ?? ''],
    queryFn: async () =>
      must(await api.GET('/command-lists', { params: { query: { area } } })).items,
    enabled: area !== undefined,
  });
  return (
    <Field label={t('invite14.list')}>
      {(c) => (
        <select
          {...c}
          className="h-11 rounded-md border border-control bg-surface px-3 text-body text-text"
          value={assignment.command_list_id}
          disabled={disabled}
          onChange={(e) => onChange(e.target.value)}
        >
          {!(lists.data ?? []).some((l) => l.id === assignment.command_list_id) && (
            <option value={assignment.command_list_id}>{t('userZones.currentList')}</option>
          )}
          {(lists.data ?? []).map((l) => (
            <option key={l.id} value={l.id}>
              {l.name}
            </option>
          ))}
        </select>
      )}
    </Field>
  );
}
