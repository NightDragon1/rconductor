// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import { invitesKey, managedUsersKey, useManagedUsers } from '@/api/users';
import { zoneAssignmentsKey, useAreas, useZones } from '@/api/zones';
import { CopyButton } from '@/components/CopyButton';
import { Button } from '@/components/ui/button';
import {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogTitle,
} from '@/components/ui/dialog';
import { reasonText } from '@/lib/admin';
import { areaLabel } from '@/lib/zones';

type Role = 'member' | 'moderator' | 'supporter';
type Mode = 'user' | 'link';

const select = 'h-11 rounded-md border border-control bg-surface px-3';

// InviteAssignDialog is the one dialog for inviting and assigning (UI-028,
// D-127): an existing user gets assignments in the chosen zones, or a link
// invites a new or an existing account (D-123). All zones lie in one area
// (ROLE-015). The roles offered only hide what the caller cannot use; the
// backend decides every request (403, 404, 422).
export function InviteAssignDialog({
  open,
  rconAdmin,
  zoneID,
  userID,
  onClose,
}: {
  open: boolean;
  rconAdmin: boolean;
  zoneID?: string;
  userID?: string;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const zones = useZones(open);
  const areas = useAreas(open);
  const users = useManagedUsers();
  const [mode, setMode] = useState<Mode>(userID ? 'user' : 'link');
  const [role, setRole] = useState<Role>(rconAdmin && !zoneID ? 'member' : 'moderator');
  const [chosen, setChosen] = useState<string[]>(zoneID ? [zoneID] : []);
  const [list, setList] = useState('');
  const [mayManage, setMayManage] = useState(false);
  const [user, setUser] = useState(userID ?? '');
  const [url, setURL] = useState('');
  const [done, setDone] = useState(false);
  const [error, setError] = useState('');
  const link = useRef<HTMLParagraphElement>(null);
  const ids = { role: useId(), list: useId(), user: useId() };

  const roles: Role[] = rconAdmin
    ? ['member', 'moderator', 'supporter']
    : ['moderator', 'supporter'];
  const zoneless = role === 'member';
  const all = (zones.data ?? []).filter((z) => !z.is_unassigned);
  const area = all.find((z) => chosen.includes(z.id))?.area_key;
  const lists = useQuery({
    queryKey: ['command-lists', 'area', area ?? ''],
    queryFn: async () =>
      must(await api.GET('/command-lists', { params: { query: { area } } })).items,
    enabled: open && area !== undefined,
  });
  const byArea = [...new Set(all.map((z) => z.area_key))];
  const toggle = (id: string) =>
    setChosen((c) => (c.includes(id) ? c.filter((x) => x !== id) : [...c, id]));
  const ready =
    (zoneless ? mode === 'link' : chosen.length > 0 && list !== '') && (mode === 'link' || user);

  const submit = async () => {
    setError('');
    try {
      if (mode === 'link') {
        const r = must(
          await api.POST('/invites', {
            body: zoneless
              ? { role }
              : {
                  role,
                  zone_ids: chosen,
                  command_list_id: list,
                  may_manage_supporters: role === 'moderator' ? mayManage : undefined,
                },
          }),
        );
        setURL(r.url);
        void qc.invalidateQueries({ queryKey: invitesKey });
        return;
      }
      for (const zone of chosen) {
        must(
          await api.POST('/assignments', {
            body: {
              user_id: user,
              zone_id: zone,
              role: role as 'moderator' | 'supporter',
              command_list_id: list,
              may_manage_supporters: role === 'moderator' ? mayManage : undefined,
            },
          }),
        );
      }
      for (const key of [zoneAssignmentsKey, managedUsersKey]) {
        void qc.invalidateQueries({ queryKey: key });
      }
      setDone(true);
    } catch (e) {
      const p = e instanceof ApiError ? e.problem : undefined;
      setError(
        e instanceof ApiError && e.status === 409 ? t('invite14.duplicate') : reasonText(t, p),
      );
    }
  };

  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogTitle>{t('invite14.title')}</DialogTitle>
        <DialogDescription>
          {t(mode === 'link' ? 'invite14.explainLink' : 'invite14.explainUser')}
        </DialogDescription>
        {url ? (
          <div className="flex flex-col gap-2">
            <p ref={link} className="rounded bg-surface-raised p-2 font-mono text-xs break-all">
              {url}
            </p>
            <p className="text-sm text-warn">{t('admin.invite.once')}</p>
            <CopyButton text={url} target={link} label={t('admin.invite.copy')} />
          </div>
        ) : done ? (
          <p role="status" className="text-sm text-ok">
            {t('invite14.assigned')}
          </p>
        ) : (
          <div className="flex flex-col gap-3">
            <div
              role="tablist"
              className="flex gap-1 rounded-lg border border-border bg-surface p-1"
            >
              {(['user', 'link'] as const).map((m) => (
                <button
                  key={m}
                  type="button"
                  role="tab"
                  aria-selected={mode === m}
                  className={`min-h-11 flex-1 rounded-md text-sm ${mode === m ? 'bg-surface-raised font-semibold' : 'text-muted'}`}
                  onClick={() => setMode(m)}
                >
                  {t(`invite14.mode.${m}`)}
                </button>
              ))}
            </div>
            {mode === 'user' && (
              <>
                <label htmlFor={ids.user} className="text-sm text-muted">
                  {t('invite14.user')}
                </label>
                <select
                  id={ids.user}
                  className={select}
                  value={user}
                  onChange={(e) => setUser(e.target.value)}
                >
                  <option value="">{t('invite14.chooseUser')}</option>
                  {(users.data ?? [])
                    .filter((u) => u.role !== 'rcon_admin' && !u.disabled)
                    .map((u) => (
                      <option key={u.id} value={u.id}>
                        {u.pseudonym}
                      </option>
                    ))}
                </select>
              </>
            )}
            <label htmlFor={ids.role} className="text-sm text-muted">
              {t('admin.role')}
            </label>
            <select
              id={ids.role}
              className={select}
              value={role}
              onChange={(e) => setRole(e.target.value as Role)}
            >
              {roles
                .filter((r) => mode === 'link' || r !== 'member')
                .map((r) => (
                  <option key={r} value={r}>
                    {t(r === 'member' ? 'invite14.member' : `role.${r}`)}
                  </option>
                ))}
            </select>
            {zoneless ? (
              <p className="text-sm text-muted">{t('invite14.memberHint')}</p>
            ) : (
              <>
                {byArea.map((key) => (
                  <fieldset key={key} className="flex flex-col gap-1">
                    <legend className="mb-1 text-sm text-muted">
                      {t('invite14.zonesOf', {
                        area: areaLabel(
                          t,
                          (areas.data ?? []).find((a) => a.key === key),
                        ),
                      })}
                    </legend>
                    {all
                      .filter((z) => z.area_key === key)
                      .map((z) => (
                        <label key={z.id} className="flex min-h-11 items-center gap-2 text-sm">
                          <input
                            type="checkbox"
                            checked={chosen.includes(z.id)}
                            disabled={area !== undefined && area !== key}
                            onChange={() => toggle(z.id)}
                          />
                          {z.name}
                        </label>
                      ))}
                  </fieldset>
                ))}
                {all.length === 0 && <p className="text-sm text-muted">{t('invite14.noZones')}</p>}
                <label htmlFor={ids.list} className="text-sm text-muted">
                  {t('invite14.list')}
                </label>
                <select
                  id={ids.list}
                  className={select}
                  value={list}
                  onChange={(e) => setList(e.target.value)}
                >
                  <option value="">{t('invite14.chooseList')}</option>
                  {(lists.data ?? []).map((l) => (
                    <option key={l.id} value={l.id}>
                      {l.name}
                    </option>
                  ))}
                </select>
                {role === 'supporter' && (
                  <p className="text-xs text-muted">{t('invite14.passableOnly')}</p>
                )}
                {role === 'moderator' && (
                  <label className="flex min-h-11 items-center gap-2 text-sm">
                    <input
                      type="checkbox"
                      checked={mayManage}
                      onChange={(e) => setMayManage(e.target.checked)}
                    />
                    {t('invite14.mayManage')}
                  </label>
                )}
              </>
            )}
            {error && (
              <p role="alert" className="text-sm text-danger">
                {error}
              </p>
            )}
          </div>
        )}
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="ghost">{t('admin.close')}</Button>
          </DialogClose>
          {!url && !done && (
            <Button disabled={!ready} onClick={() => void submit()}>
              {t(mode === 'link' ? 'admin.invite.create' : 'invite14.assign')}
            </Button>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
