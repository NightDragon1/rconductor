// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { MoreHorizontal } from 'lucide-react';
import { useRef, useState, type DragEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/api/client';
import type { Server } from '@/api/servers';
import type { User } from '@/api/users';
import {
  applyAdmins,
  areasKey,
  changedSets,
  previewAdmins,
  serverAdminsKey,
  zonesKey,
  type Preview,
  type ServerAdmins,
  type ZoneDecision,
} from '@/api/zones';
import { ActionBar } from '@/components/layout/ActionBar';
import { Button } from '@/components/ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu';
import { reasonText } from '@/lib/admin';
import { usePhone } from '@/lib/phone';
import { PreviewDialog } from './ZonesPreview';
import { useText } from '@/lib/message';

// AdminColumns is the RCON admin's view of the server admins (UI-026,
// D-132): one column per server admin plus "No admin", a server card in
// the column of each of its admins. Dragging a card replaces its admins,
// with Ctrl it adds one; the card menu does the same without a mouse.
// Changes stay local until the preview is confirmed (M-4). A phone has the
// menu only (UI-012).
export function AdminColumns({
  admins,
  servers,
  users,
  zoneName,
}: {
  admins: ServerAdmins;
  servers: Server[];
  users: User[];
  zoneName: (id: string) => string;
}) {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const phone = usePhone();
  const [pending, setPending] = useState<Map<string, string[]>>(new Map());
  const [preview, setPreview] = useState<Preview | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useText();

  const stored = new Map(admins.servers.map((s) => [s.server_id, s.admin_ids]));
  const adminsOf = (id: string) => pending.get(id) ?? stored.get(id) ?? [];
  const name = (id: string) => users.find((u) => u.id === id)?.pseudonym ?? id;
  // Everyone but the RCON admins can become a server admin (ROLE-011).
  const candidates = users
    .filter((u) => u.role !== 'rcon_admin' && !u.disabled)
    .sort((a, b) => a.pseudonym.localeCompare(b.pseudonym, i18n.language));
  const columns = [...new Set(servers.flatMap((s) => adminsOf(s.id)))].sort((a, b) =>
    name(a).localeCompare(name(b), i18n.language),
  );
  const changes = changedSets(admins.servers, pending);

  const set = (serverID: string, ids: string[]) =>
    setPending((m) => new Map(m).set(serverID, [...new Set(ids)]));
  const drop = (e: DragEvent, admin: string | null) => {
    e.preventDefault();
    const id = e.dataTransfer.getData('text/x-rcd-server');
    if (!id) return;
    if (admin === null) set(id, []);
    else if (e.ctrlKey || e.metaKey) set(id, [...adminsOf(id), admin]);
    else set(id, [admin]);
  };

  const fail = (e: unknown) => {
    const p = e instanceof ApiError ? e.problem : undefined;
    setError((t) =>
      e instanceof ApiError && e.status === 409 ? t('zones.conflict') : reasonText(t, p),
    );
    if (e instanceof ApiError && e.status === 409) {
      void qc.invalidateQueries({ queryKey: serverAdminsKey });
    }
  };
  // Only the answer to the last question counts, and none after Back.
  const asked = useRef(0);
  const ask = async (decisions?: ZoneDecision[]) => {
    const n = ++asked.current;
    setError();
    setBusy(true);
    try {
      const p = await previewAdmins(changes, decisions);
      if (n === asked.current) setPreview(p);
    } catch (e) {
      if (n === asked.current) fail(e);
    } finally {
      if (n === asked.current) setBusy(false);
    }
  };
  const save = async (decisions: ZoneDecision[]) => {
    if (!preview) return;
    setBusy(true);
    setError();
    try {
      await applyAdmins(preview.base_version, changes, decisions);
      setPreview(null);
      setPending(new Map());
      for (const key of [serverAdminsKey, zonesKey, areasKey]) {
        void qc.invalidateQueries({ queryKey: key });
      }
    } catch (e) {
      fail(e);
    } finally {
      setBusy(false);
    }
  };

  const card = (s: Server, column: string | null) => {
    const others = adminsOf(s.id).filter((a) => a !== column);
    const changed = changes.some((c) => c.server_id === s.id);
    return (
      <article
        key={s.id}
        aria-label={s.name}
        data-server-id={s.id}
        data-zone-move=""
        draggable={!phone}
        onDragStart={(e) => e.dataTransfer.setData('text/x-rcd-server', s.id)}
        className={`flex min-h-11 items-center gap-2 rounded-md border bg-surface-raised px-3 py-2 ${
          changed ? 'border-warn' : 'border-border'
        }`}
      >
        <span className="min-w-0 flex-1 wrap-anywhere font-mono text-body md:truncate">
          {s.name}
        </span>
        {others.map((a) => (
          <span key={a} className="rounded-full border border-border px-2 text-hint">
            +<bdi>{name(a)}</bdi>
          </span>
        ))}
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="quiet"
              size="icon"
              aria-label={t('zones.actionsFor', { name: s.name })}
            >
              <MoreHorizontal aria-hidden className="size-4" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>{t('zones.moveTo')}</DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                <DropdownMenuItem onSelect={() => set(s.id, [])}>
                  {t('zones.noAdmin')}
                </DropdownMenuItem>
                {candidates.map((u) => (
                  <DropdownMenuItem key={u.id} onSelect={() => set(s.id, [u.id])}>
                    <bdi>{u.pseudonym}</bdi>
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>{t('zones.alsoAssign')}</DropdownMenuSubTrigger>
              <DropdownMenuSubContent>
                {candidates
                  .filter((u) => !adminsOf(s.id).includes(u.id))
                  .map((u) => (
                    <DropdownMenuItem
                      key={u.id}
                      onSelect={() => set(s.id, [...adminsOf(s.id), u.id])}
                    >
                      <bdi>{u.pseudonym}</bdi>
                    </DropdownMenuItem>
                  ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
            {column && (
              <DropdownMenuItem
                onSelect={() =>
                  set(
                    s.id,
                    adminsOf(s.id).filter((a) => a !== column),
                  )
                }
              >
                {t('zones.removeAdmin', { name: name(column) })}
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </article>
    );
  };

  const column = (admin: string | null) => {
    const list = servers.filter((s) =>
      admin === null ? adminsOf(s.id).length === 0 : adminsOf(s.id).includes(admin),
    );
    const title = admin === null ? t('zones.noAdmin') : name(admin);
    return (
      <section
        key={admin ?? ''}
        aria-label={title}
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => drop(e, admin)}
        className={`flex w-64 shrink-0 flex-col max-md:w-auto gap-2 rounded-lg border bg-surface p-card ${
          admin === null ? 'border-dashed border-control' : 'border-border'
        }`}
      >
        <div className="flex items-baseline justify-between">
          <h2 className="text-body font-semibold">{admin === null ? title : <bdi>{title}</bdi>}</h2>
          <span className="text-hint text-muted">{t('zones.servers', { count: list.length })}</span>
        </div>
        {list.map((s) => card(s, admin))}
      </section>
    );
  };

  return (
    <div className="flex flex-col gap-3">
      <p className="text-body text-muted">
        {t(phone ? 'zones.adminsHintPhone' : 'zones.adminsHint')}
      </p>
      <div
        data-scrolls
        className="flex items-start gap-4 overflow-x-auto pb-2 max-md:flex-col max-md:items-stretch max-md:overflow-visible"
      >
        {column(null)}
        {columns.map((a) => column(a))}
      </div>
      {error && !preview && (
        <p role="alert" className="text-body text-danger">
          {error}
        </p>
      )}
      {changes.length > 0 && (
        <ActionBar
          changes={changes.length}
          busy={busy}
          onDiscard={() => setPending(new Map())}
          onSave={() => void ask()}
        />
      )}
      {preview && (
        <PreviewDialog
          preview={preview}
          zoneName={zoneName}
          busy={busy}
          error={error}
          onBack={() => {
            asked.current++;
            setBusy(false);
            setPreview(null);
            setError();
          }}
          onChoose={(d) => void ask(d)}
          onSave={(d) => void save(d)}
        />
      )}
    </div>
  );
}
