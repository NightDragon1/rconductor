// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { MoreHorizontal } from 'lucide-react';
import { useState, type DragEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, ApiError, must, patchVersioned } from '@/api/client';
import type { Server } from '@/api/servers';
import type { User } from '@/api/users';
import {
  areasKey,
  zoneAssignmentsKey,
  zonesKey,
  type Area,
  type Assignment,
  type PreviewEffect,
  type Zone,
} from '@/api/zones';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { ActionBar } from '@/components/layout/ActionBar';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { Input } from '@/components/ui/input';
import { reasonText } from '@/lib/admin';
import { usePhone } from '@/lib/phone';

type Move = { zone: Zone; servers: string[]; effects: PreviewEffect[] };

// AreaZones shows the zones of one area as columns (UI-026): the
// Unassigned zone first, then the others with their servers and, read
// only, the people assigned (D-127: people are edited under Users).
// Moving servers between zones shows the effects first (M-5); on a phone
// only "Move to …" is offered (D-128).
export function AreaZones({
  area,
  zones,
  servers,
  assignments,
  users,
  onInvite,
}: {
  area: Area;
  zones: Zone[];
  servers: Server[];
  assignments: Assignment[];
  users: User[];
  onInvite: (zoneID?: string) => void;
}) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const phone = usePhone();
  const [move, setMove] = useState<Move | null>(null);
  const [edit, setEdit] = useState<Zone | 'new' | null>(null);
  const [remove, setRemove] = useState<Zone | null>(null);
  const [error, setError] = useState('');
  const own = zones
    .filter((z) => z.area_key === area.key)
    .sort((a, b) =>
      a.is_unassigned === b.is_unassigned ? a.name.localeCompare(b.name) : a.is_unassigned ? -1 : 1,
    );
  const serverName = (id: string) => servers.find((s) => s.id === id)?.name ?? id;
  const userName = (id: string) => users.find((u) => u.id === id)?.pseudonym ?? id;

  const refresh = () => {
    for (const key of [zonesKey, areasKey, zoneAssignmentsKey]) {
      void qc.invalidateQueries({ queryKey: key });
    }
  };
  const fail = (e: unknown) =>
    setError(reasonText(t, e instanceof ApiError ? e.problem : undefined));

  const askMove = async (zone: Zone, serverIDs: string[]) => {
    setError('');
    try {
      const r = must(
        await api.POST('/zones/{id}/servers', {
          params: { path: { id: zone.id } },
          body: { server_ids: serverIDs, dry_run: true },
        }),
      );
      setMove({ zone, servers: serverIDs, effects: r.effects });
    } catch (e) {
      fail(e);
    }
  };
  const doMove = async () => {
    if (!move) return;
    try {
      must(
        await api.POST('/zones/{id}/servers', {
          params: { path: { id: move.zone.id } },
          body: { server_ids: move.servers },
        }),
      );
      setMove(null);
      refresh();
    } catch (e) {
      setMove(null);
      fail(e);
    }
  };
  const drop = (e: DragEvent, zone: Zone) => {
    e.preventDefault();
    const id = e.dataTransfer.getData('text/x-rcd-server');
    if (id && !zone.server_ids.includes(id)) void askMove(zone, [id]);
  };
  const doRemove = async () => {
    if (!remove) return;
    try {
      must(await api.DELETE('/zones/{id}', { params: { path: { id: remove.id } } }));
      refresh();
    } catch (e) {
      fail(e);
    }
    setRemove(null);
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <p className="flex-1 text-body text-muted">
          {t(phone ? 'zones.areaHintPhone' : 'zones.areaHint')}
        </p>
        {!phone && <Button onClick={() => setEdit('new')}>{t('zones.newZone')}</Button>}
      </div>
      {error && (
        <p role="alert" className="text-body text-danger">
          {error}
        </p>
      )}
      <div data-scrolls className="flex items-start gap-4 overflow-x-auto pb-2">
        {own.map((z) => {
          const label = z.is_unassigned ? t('zones.unassigned') : z.name;
          const people = assignments.filter((a) => a.zone_id === z.id);
          return (
            <section
              key={z.id}
              aria-label={t('zones.preview.zone', { name: label })}
              onDragOver={(e) => e.preventDefault()}
              onDrop={(e) => drop(e, z)}
              className={`flex w-72 shrink-0 flex-col gap-2 rounded-lg border bg-surface p-card ${
                z.is_unassigned ? 'border-dashed border-control' : 'border-border'
              }`}
            >
              <div className="flex items-center justify-between gap-2">
                <h2 className="text-body font-semibold">
                  {z.is_unassigned ? label : <bdi>{label}</bdi>}
                </h2>
                {!z.is_unassigned && !phone && (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={t('zones.zoneSettings', { name: z.name })}
                      >
                        <MoreHorizontal aria-hidden className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent>
                      <DropdownMenuItem onSelect={() => setEdit(z)}>
                        {t('zones.edit')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => onInvite(z.id)}>
                        {t('zones.inviteHere')}
                      </DropdownMenuItem>
                      <DropdownMenuItem onSelect={() => setRemove(z)}>
                        {t('zones.delete')}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                )}
              </div>
              {!z.is_unassigned && (
                <p className="text-hint text-muted">
                  {z.say_prefix ? t('zones.prefix', { prefix: z.say_prefix }) : t('zones.noPrefix')}
                </p>
              )}
              {z.server_ids.map((id) => (
                <article
                  key={id}
                  aria-label={serverName(id)}
                  data-server-id={id}
                  data-zone-move=""
                  draggable={!phone}
                  onDragStart={(e) => e.dataTransfer.setData('text/x-rcd-server', id)}
                  className="flex min-h-11 items-center gap-2 rounded-md border border-border bg-surface-raised px-3 py-1"
                >
                  <span className="flex-1 truncate font-mono text-body">{serverName(id)}</span>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={t('zones.actionsFor', { name: serverName(id) })}
                      >
                        <MoreHorizontal aria-hidden className="size-4" />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent>
                      <DropdownMenuSub>
                        <DropdownMenuSubTrigger>{t('zones.moveTo')}</DropdownMenuSubTrigger>
                        <DropdownMenuSubContent>
                          {own
                            .filter((o) => o.id !== z.id)
                            .map((o) => (
                              <DropdownMenuItem key={o.id} onSelect={() => void askMove(o, [id])}>
                                {o.is_unassigned ? t('zones.unassigned') : o.name}
                              </DropdownMenuItem>
                            ))}
                        </DropdownMenuSubContent>
                      </DropdownMenuSub>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </article>
              ))}
              {people.length > 0 && (
                <ul className="flex flex-col gap-1 border-t border-border pt-2 text-body">
                  {people.map((a) => (
                    <li key={a.id} className="flex justify-between gap-2">
                      <bdi>{userName(a.user_id)}</bdi>
                      <span className="text-muted">
                        {t(`role.${a.role}`)}
                        {a.status === 'pending_approval' && ` · ${t('zones.awaitingApproval')}`}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
              {!z.is_unassigned && z.server_ids.length === 0 && people.length > 0 && (
                <p className="text-hint text-warn">{t('zones.noServersYet')}</p>
              )}
            </section>
          );
        })}
      </div>
      {move && (
        <ConfirmDialog
          open
          danger={false}
          title={t('zones.moveTitle', {
            zone: move.zone.is_unassigned ? t('zones.unassigned') : move.zone.name,
          })}
          text={move.servers.map(serverName).join(', ')}
          action={t('zones.moveConfirm')}
          onConfirm={() => void doMove()}
          onClose={() => setMove(null)}
        >
          {move.effects.length > 0 && (
            <ul className="list-disc pl-5 text-body">
              {move.effects.map((e, i) => (
                <li key={i}>{e.text}</li>
              ))}
            </ul>
          )}
        </ConfirmDialog>
      )}
      {remove && (
        <ConfirmDialog
          open
          title={t('zones.deleteTitle', { name: remove.name })}
          text={t('zones.deleteText')}
          action={t('zones.delete')}
          onConfirm={() => void doRemove()}
          onClose={() => setRemove(null)}
        />
      )}
      {edit && (
        <ZoneDialog
          area={area}
          zone={edit === 'new' ? undefined : edit}
          onClose={() => setEdit(null)}
          onDone={() => {
            setEdit(null);
            refresh();
          }}
        />
      )}
    </div>
  );
}

// ZoneDialog creates a zone in the area or renames it and sets its say
// prefix (D-131), with the version read before (ROLE-019).
function ZoneDialog({
  area,
  zone,
  onClose,
  onDone,
}: {
  area: Area;
  zone?: Zone;
  onClose: () => void;
  onDone: () => void;
}) {
  const { t } = useTranslation();
  const [name, setName] = useState(zone?.name ?? '');
  const [prefix, setPrefix] = useState(zone?.say_prefix ?? '');
  const [error, setError] = useState('');
  const save = async () => {
    setError('');
    try {
      if (zone) {
        must(
          await patchVersioned('/zones/{id}', zone.version, {
            path: { id: zone.id },
            body: { name: name.trim(), say_prefix: prefix.trim() },
          }),
        );
      } else {
        must(await api.POST('/zones', { body: { area_key: area.key, name: name.trim() } }));
      }
      onDone();
    } catch (e) {
      const conflict = e instanceof ApiError && e.status === 409;
      setError(
        conflict
          ? t('zones.conflict')
          : reasonText(t, e instanceof ApiError ? e.problem : undefined),
      );
    }
  };
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogTitle>{zone ? t('zones.edit') : t('zones.newZone')}</DialogTitle>
        <DialogDescription>{t('zones.zoneExplain')}</DialogDescription>
        <Field label={t('zones.name')} required>
          {(c) => <Input {...c} value={name} onChange={(e) => setName(e.target.value)} />}
        </Field>
        {zone && (
          <Field label={t('zones.sayPrefix')}>
            {(c) => <Input {...c} value={prefix} onChange={(e) => setPrefix(e.target.value)} />}
          </Field>
        )}
        <RequiredLegend />
        {error && (
          <p role="alert" className="text-body text-danger">
            {error}
          </p>
        )}
        <ActionBar>
          <Button variant="ghost" onClick={onClose}>
            {t('actions.cancel')}
          </Button>
          <Button disabled={!name.trim()} onClick={() => void save()}>
            {t('admin.save')}
          </Button>
        </ActionBar>
      </DialogContent>
    </Dialog>
  );
}
