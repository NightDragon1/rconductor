// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must } from '@/api/client';
import { invitesKey, managedUsersKey, useManagedUsers } from '@/api/users';
import { zoneAssignmentsKey, useAreas, useZones } from '@/api/zones';
import { CopyButton } from '@/components/CopyButton';
import { UserCombobox, type Candidate } from '@/components/UserCombobox';
import { ActionBar } from '@/components/layout/ActionBar';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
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
import { adminsHidden } from '@/lib/area';
import { useText } from '@/lib/message';

type Role = 'member' | 'moderator' | 'supporter';

// conflictText reads a 409 of an assignment: a server admin of the area
// needs none there, any other is a double assignment (ROLE-014 Rev 3).
function conflictText(t: (k: string) => string, p?: { reason?: string }): string {
  return t(
    p?.reason === 'server_admin_of_area' ? 'invite14.serverAdminOfArea' : 'invite14.duplicate',
  );
}
type Mode = 'user' | 'link';

const select = 'h-11 rounded-md border border-control bg-surface px-3 text-body text-text';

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
  const [role, setRole] = useState<Role>(rconAdmin && !zoneID && !userID ? 'member' : 'moderator');
  const [chosen, setChosen] = useState<string[]>(zoneID ? [zoneID] : []);
  const [list, setList] = useState('');
  const [mayManage, setMayManage] = useState(false);
  // undefined until the field changes: then the user given by the caller.
  const [picked, setPicked] = useState<Candidate | null>();
  const [url, setURL] = useState('');
  const [done, setDone] = useState(false);
  // The username an invitation was bound to (F-RC4-1).
  const [sent, setSent] = useState('');
  const [error, setError] = useText();
  const link = useRef<HTMLParagraphElement>(null);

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
  // A user given by the caller is one he sees; its name comes from /users.
  const preset = (users.data ?? []).find((u) => u.id === userID);
  const user =
    picked !== undefined
      ? picked
      : userID
        ? {
            id: userID,
            pseudonym: preset?.pseudonym ?? '',
            has_avatar: preset?.has_avatar ?? false,
          }
        : null;
  // The zones where the chosen user already is: grey, never chosen
  // (ROLE-014 Rev 3); the backend still answers 409. An account the caller
  // could not see before holds none he may know of (F-RC4-1).
  const held = useQuery({
    queryKey: [...zoneAssignmentsKey, 'user', user?.id ?? ''],
    queryFn: async () => {
      const r = await api.GET('/assignments', { params: { query: { user_id: user?.id } } });
      return r.response.status === 404 ? [] : must(r).items;
    },
    enabled: open && mode === 'user' && !!user && !user.invite,
  });
  const taken = new Set(mode === 'user' ? (held.data ?? []).map((a) => a.zone_id) : []);
  const zonesFor = chosen.filter((z) => !taken.has(z));
  const ready =
    (zoneless ? mode === 'link' : zonesFor.length > 0 && list !== '') && (mode === 'link' || user);

  const submit = async () => {
    setError();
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
        setURL(r.url ?? '');
        void qc.invalidateQueries({ queryKey: invitesKey });
        return;
      }
      // An account the caller could not see gets one invitation bound to
      // it for all chosen zones, not assignments (F-RC4-1).
      if (user?.invite) {
        must(
          await api.POST('/invites', {
            body: {
              user_id: user.id,
              role,
              zone_ids: zonesFor,
              command_list_id: list,
              may_manage_supporters: role === 'moderator' ? mayManage : undefined,
            },
          }),
        );
        setSent(user.pseudonym);
        void qc.invalidateQueries({ queryKey: invitesKey });
        return;
      }
      for (const zone of zonesFor) {
        must(
          await api.POST('/assignments', {
            body: {
              user_id: user?.id ?? '',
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
      setError((t) =>
        e instanceof ApiError && e.status === 409 ? conflictText(t, p) : reasonText(t, p),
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
            <p ref={link} className="rounded bg-surface-raised p-2 font-mono text-hint break-all">
              {url}
            </p>
            <p className="text-body text-warn">{t('admin.invite.once')}</p>
            <CopyButton text={url} target={link} label={t('admin.invite.copy')} />
          </div>
        ) : sent ? (
          <p role="status" className="text-body text-ok">
            {t('invite14.sent', { name: sent })}
          </p>
        ) : done ? (
          <p role="status" className="text-body text-ok">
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
                  className={`min-h-11 flex-1 rounded-md text-body ${mode === m ? 'bg-surface-raised font-semibold' : 'text-muted'}`}
                  onClick={() => {
                    setMode(m);
                    // An existing user gets no account role here.
                    if (m === 'user' && role === 'member') setRole('moderator');
                  }}
                >
                  {t(`invite14.mode.${m}`)}
                </button>
              ))}
            </div>
            {mode === 'user' && (
              <Field label={t('invite14.user')} required>
                {(c) => (
                  <UserCombobox
                    key={user?.pseudonym ? 'named' : 'empty'}
                    control={c}
                    value={user}
                    zoneIDs={chosen}
                    onChange={setPicked}
                  />
                )}
              </Field>
            )}
            <Field label={t('admin.role')} required>
              {(c) => (
                <select
                  {...c}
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
              )}
            </Field>
            {zoneless ? (
              <p className="text-body text-muted">{t('invite14.memberHint')}</p>
            ) : (
              <>
                {byArea.map((key) => {
                  const known = (areas.data ?? []).find((a) => a.key === key);
                  return (
                    <fieldset key={key} className="flex flex-col gap-1">
                      <legend className="mb-1 text-body font-medium">
                        {adminsHidden(known)
                          ? t('invite14.zones')
                          : t('invite14.zonesOf', { area: areaLabel(t, known) })}
                        <span aria-hidden className="ml-0.5 text-danger">
                          *
                        </span>
                      </legend>
                      {all
                        .filter((z) => z.area_key === key)
                        .map((z) => (
                          <label
                            key={z.id}
                            className={`flex min-h-11 items-center gap-2 text-body ${taken.has(z.id) ? 'text-muted' : ''}`}
                          >
                            <input
                              type="checkbox"
                              checked={chosen.includes(z.id) && !taken.has(z.id)}
                              disabled={taken.has(z.id) || (area !== undefined && area !== key)}
                              onChange={() => toggle(z.id)}
                            />
                            {z.name}
                            {taken.has(z.id) && (
                              <span className="text-hint">{t('invite14.alreadyAssigned')}</span>
                            )}
                          </label>
                        ))}
                    </fieldset>
                  );
                })}
                {all.length === 0 && (
                  <p className="text-body text-muted">{t('invite14.noZones')}</p>
                )}
                <Field
                  label={t('invite14.list')}
                  required
                  hint={role === 'supporter' && t('invite14.passableOnly')}
                >
                  {(c) => (
                    <select
                      {...c}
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
                  )}
                </Field>
                {role === 'moderator' && (
                  <label className="flex min-h-11 items-center gap-2 text-body">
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
            <RequiredLegend />
            {error && (
              <p role="alert" className="text-body text-danger">
                {error}
              </p>
            )}
          </div>
        )}
        <ActionBar>
          <DialogClose asChild>
            <Button variant="quiet">{t('admin.close')}</Button>
          </DialogClose>
          {!url && !done && !sent && (
            <Button disabled={!ready} onClick={() => void submit()}>
              {t(
                mode === 'link'
                  ? 'admin.invite.create'
                  : user?.invite
                    ? 'invite14.invite'
                    : 'invite14.assign',
              )}
            </Button>
          )}
        </ActionBar>
      </DialogContent>
    </Dialog>
  );
}
