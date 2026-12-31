// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must, patchVersioned } from '@/api/client';
import { useProfiles } from '@/api/servers';
import { useSession } from '@/api/session';
import { useAreas, useZones } from '@/api/zones';
import { commandListsKey, outcome, useCommandLists, type CommandList } from '@/api/users';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { ActionBar } from '@/components/layout/ActionBar';
import { actionsColumn, DataTable, rowButton } from '@/components/layout/DataTable';
import { Field } from '@/components/layout/Field';
import { RequiredLegend } from '@/components/layout/RequiredLegend';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { useReveal } from '@/lib/phone';
import { useShortcuts } from '@/lib/shortcuts';
import { useUndo, useUnsaved } from '@/lib/undo';
import { cn } from '@/lib/utils';
import { lockedOk, reasonText } from '@/lib/admin';
import { plainText } from '@/lib/foreign';
import { ownAreaTitle } from '@/lib/area';
import type { Refusal } from '@/lib/problem';
import { PageHeader } from '@/components/PageHeader';
import { useNote, useText } from '@/lib/message';

function ListPanel({ list, onClose }: { list: CommandList; onClose: () => void }) {
  const { t } = useTranslation();
  const panel = useReveal<HTMLElement>();
  const qc = useQueryClient();
  const { saved, saving } = useUndo();
  const profiles = useProfiles();
  const lists = useCommandLists(true);
  const [draft, setDraft] = useState<CommandList>(list);
  const [path, setPath] = useState('');
  const [message, setMessage] = useNote();
  const [removing, setRemoving] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [base, setBase] = useState(list);
  const dirty = JSON.stringify(draft.entries) !== JSON.stringify(base.entries);
  useUnsaved(dirty);
  const catalogId = useId();
  const catalog = [
    ...new Set((profiles.data ?? []).flatMap((p) => p.catalog.map((c) => c.path))),
  ].sort();

  // Edits change the draft; Save sends it as a whole at once (D-048). The
  // version goes along as If-Match (revision 2.4 candidate 24).
  const write = async (from: CommandList, to: CommandList) => {
    let done = null as CommandList | null;
    const r = await saving(
      outcome(list.id, async () => {
        done = must(
          await patchVersioned('/command-lists/{id}', from.version, {
            path: { id: list.id },
            body: { name: to.name, entries: to.entries },
          }),
        );
      }),
    );
    if (r.reason === 'conflict') {
      setConflict(true);
      setMessage({ ok: false, text: (t) => t('admin.conflict') });
      return null;
    }
    setMessage(
      r.ok
        ? { ok: true, text: (t) => t('admin.saved') }
        : { ok: false, text: (t) => reasonText(t, r) },
    );
    if (done) {
      setBase(done);
      setDraft(done);
    }
    void qc.invalidateQueries({ queryKey: commandListsKey });
    return done;
  };
  const save = async () => {
    const before = base;
    const after = await write(before, draft);
    if (after)
      saved(
        (t) => t('lists.undo.changed', { name: after.name }),
        () => void write(after, before),
      );
  };
  const change = (next: CommandList) => {
    if (conflict) return;
    setDraft(next);
    setMessage(lockedOk(next.entries) ? null : { ok: false, text: (t) => t('lists.oneLocked') });
  };
  const add = (e: FormEvent) => {
    e.preventDefault();
    const p = path.trim().replace(/\s+/g, ' ');
    if (!p || draft.entries.some((x) => x.path === p)) return;
    setPath('');
    change({ ...draft, entries: [...draft.entries, { path: p, passable: false }] });
  };

  return (
    <aside
      ref={panel}
      aria-label={t('admin.panel', { name: draft.name })}
      className="flex w-full flex-col gap-stack rounded-lg border border-border bg-surface p-card xl:w-[28rem]"
    >
      <div className="flex items-start justify-between gap-3">
        <h2 className="wrap-anywhere md:truncate text-section-title font-semibold">
          <bdi>{draft.name}</bdi>
        </h2>
        <Button variant="quiet" size="sm" aria-label={t('admin.closePanel')} onClick={onClose}>
          <X aria-hidden className="size-4" />
        </Button>
      </div>
      <p className="text-body text-muted">{t('lists.explain')}</p>
      <DataTable
        label={t('lists.entries')}
        rows={draft.entries.map((e, i) => ({ ...e, i }))}
        rowKey={(e) => e.path}
        columns={[
          {
            key: 'path',
            header: t('lists.path'),
            className: 'font-mono',
            cell: (e) => <bdi>{e.path}</bdi>,
          },
          {
            key: 'passable',
            header: t('lists.passable'),
            cell: (e) => (
              <input
                type="checkbox"
                aria-label={t('lists.passableFor', { path: e.path })}
                checked={e.passable}
                onChange={(ev) =>
                  change({
                    ...draft,
                    entries: draft.entries.map((x, j) =>
                      j === e.i ? { ...x, passable: ev.target.checked } : x,
                    ),
                  })
                }
              />
            ),
          },
          actionsColumn<CommandList['entries'][number] & { i: number }>('', (e) => (
            <Button
              variant="quiet"
              size="sm"
              className={rowButton}
              aria-label={t('admin.removeItem', { name: e.path })}
              onClick={() =>
                change({ ...draft, entries: draft.entries.filter((_, j) => j !== e.i) })
              }
            >
              <X aria-hidden className="size-4" />
            </Button>
          )),
        ]}
      />
      <form onSubmit={add} className="flex items-end gap-2">
        <Field label={t('lists.addLabel')}>
          {(c) => (
            <Input
              {...c}
              className="font-mono"
              list={catalogId}
              placeholder={t('lists.addPlaceholder')}
              autoComplete="off"
              value={path}
              onChange={(e) => setPath(e.target.value)}
            />
          )}
        </Field>
        <datalist id={catalogId}>
          {catalog.map((c) => (
            <option key={c} value={c} />
          ))}
        </datalist>
        <Button type="submit" variant="secondary">
          {t('lists.add')}
        </Button>
      </form>
      {message && (
        <p
          role={message.ok ? 'status' : 'alert'}
          className={message.ok ? 'text-body text-ok' : 'text-body text-danger'}
        >
          {message.text}
        </p>
      )}
      <ActionBar>
        <Button
          variant="secondary"
          className="mr-auto border-danger text-danger"
          onClick={() => setRemoving(true)}
        >
          {t('lists.delete')}
        </Button>
        {conflict && (
          <Button
            variant="secondary"
            onClick={async () => {
              const fresh = (await lists.refetch()).data?.find((x) => x.id === list.id);
              if (fresh) {
                setBase(fresh);
                setDraft(fresh);
              }
              setConflict(false);
              setMessage(null);
            }}
          >
            {t('admin.reload')}
          </Button>
        )}
        {!conflict && (
          <Button disabled={!dirty || !lockedOk(draft.entries)} onClick={() => void save()}>
            {t('admin.save')}
          </Button>
        )}
      </ActionBar>
      <ConfirmDialog
        open={removing}
        title={t('lists.deleteTitle', { name: draft.name })}
        text={t('lists.deleteText')}
        action={t('lists.delete')}
        onClose={() => setRemoving(false)}
        onConfirm={async () => {
          setRemoving(false);
          const r = await outcome(list.id, async () =>
            must(await api.DELETE('/command-lists/{id}', { params: { path: { id: list.id } } })),
          );
          void qc.invalidateQueries({ queryKey: commandListsKey });
          if (r.ok) onClose();
          else setMessage({ ok: false, text: (t) => reasonText(t, r) });
        }}
      />
    </aside>
  );
}

// noAdminOption stands for the empty key of the area without a server
// admin in the select, where empty means nothing chosen yet.
const noAdminOption = 'none';

// CommandListsPage manages the command lists and the passable commands
// (ROLE-005, ROLE-007): all for the RCON admin, his own for a server
// admin; the backend decides. A new list belongs to one of the areas the
// caller sees; with only one there is nothing to choose (FB-1). The servers
// without a server admin are an area for the RCON admin alone.
export function CommandListsPage() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const rconAdmin = session?.user.role === 'rcon_admin';
  const qc = useQueryClient();
  const lists = useCommandLists(true);
  const [q, setQ] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const { guard } = useUndo();
  const [name, setName] = useState('');
  const [error, setError] = useText();
  const areas = useAreas();
  const zones = useZones();
  const choices = (areas.data ?? []).filter((a) => a.key !== '' || rconAdmin);
  // The area without a server admin has the empty key: undefined is no choice.
  const [picked, setPicked] = useState<string>();
  const areaKey = choices.length === 1 ? choices[0]?.key : picked;
  const areaOf = (key?: string) =>
    key !== undefined
      ? ownAreaTitle(
          t,
          areas.data?.find((a) => a.key === key),
          zones.data ?? [],
        )
      : '';
  useShortcuts({ Escape: () => guard(() => setOpen(null)) });
  const all = lists.data ?? [];
  const needle = q.trim().toLowerCase();
  const shown = all.filter(
    (l) =>
      !needle ||
      l.name.toLowerCase().includes(needle) ||
      l.entries.some((e) => e.path.includes(needle)),
  );
  const current = all.find((l) => l.id === open);

  const create = async (e: FormEvent) => {
    e.preventDefault();
    if (areaKey === undefined) return;
    setError();
    try {
      const l = must(
        await api.POST('/command-lists', {
          body: { name: name.trim(), area_key: areaKey, entries: [] },
        }),
      );
      setName('');
      await qc.invalidateQueries({ queryKey: commandListsKey });
      setOpen(l.id);
    } catch (err) {
      setError((t) => reasonText(t, (err as { problem?: Refusal }).problem));
    }
  };

  return (
    <div className="flex flex-col gap-4 xl:flex-row xl:items-start">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <PageHeader title={t('nav.commandLists')} description={t('lists.intro')}>
          <p className="text-body text-muted">{t('lists.summary', { count: all.length })}</p>
        </PageHeader>
        <div className="flex flex-col gap-stack">
          <Input
            type="search"
            className="w-full sm:w-96"
            placeholder={t('lists.search')}
            aria-label={t('lists.searchLabel')}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          <form onSubmit={create} className="flex flex-col gap-2">
            <div className="flex flex-wrap items-end gap-2">
              <Field label={t('lists.newName')} required width="short">
                {(c) => <Input {...c} value={name} onChange={(e) => setName(e.target.value)} />}
              </Field>
              {choices.length > 1 && (
                <Field label={t('lists.areaOfNew')} required width="short">
                  {(c) => (
                    <select
                      {...c}
                      className="h-10 rounded-md border border-control bg-surface px-2 text-body"
                      value={picked === '' ? noAdminOption : (picked ?? '')}
                      onChange={(e) =>
                        setPicked(
                          e.target.value === noAdminOption ? '' : e.target.value || undefined,
                        )
                      }
                    >
                      <option value="">{t('lists.areaChoose')}</option>
                      {choices.map((a) => (
                        <option key={a.key} value={a.key || noAdminOption}>
                          {plainText(areaOf(a.key))}
                        </option>
                      ))}
                    </select>
                  )}
                </Field>
              )}
              <Button type="submit" disabled={!name.trim() || areaKey === undefined}>
                {t('lists.create')}
              </Button>
            </div>
            <RequiredLegend />
          </form>
        </div>
        {error && (
          <p role="alert" className="text-body text-danger">
            {error}
          </p>
        )}
        <DataTable
          label={t('nav.commandLists')}
          rows={shown}
          rowKey={(l) => l.id}
          rowProps={(l) => ({ className: cn(open === l.id && 'bg-surface-raised') })}
          empty={t(lists.isPending ? 'app.loading' : 'lists.none')}
          columns={[
            {
              key: 'name',
              header: t('lists.name'),
              cell: (l) => <bdi>{l.name}</bdi>,
            },
            {
              key: 'area',
              header: t('lists.area'),
              cell: (l) => <bdi>{areaOf(l.area_key)}</bdi>,
            },
            {
              key: 'entries',
              header: t('lists.entries'),
              cell: (l) => (
                <bdi className="block max-w-80 font-mono wrap-anywhere md:truncate">
                  {l.entries.map((e) => e.path).join(', ') || '–'}
                </bdi>
              ),
            },
            {
              key: 'passable',
              header: t('lists.passable'),
              cell: (l) =>
                t('lists.passableCount', { count: l.entries.filter((e) => e.passable).length }),
            },
            // The name is text; Edit opens the details (FB-24, D-300).
            actionsColumn<CommandList>('', (l) => (
              <Button
                variant="secondary"
                size="sm"
                className={rowButton}
                onClick={() => guard(() => setOpen(l.id))}
              >
                {t('lists.edit')}
              </Button>
            )),
          ]}
        />
      </div>
      {current && (
        <ListPanel key={current.id} list={current} onClose={() => guard(() => setOpen(null))} />
      )}
    </div>
  );
}
