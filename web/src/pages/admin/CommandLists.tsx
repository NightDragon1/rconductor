// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueryClient } from '@tanstack/react-query';
import { X } from 'lucide-react';
import { useId, useState, type FormEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must, patchVersioned } from '@/api/client';
import { useProfiles } from '@/api/servers';
import { useAreas, useZones } from '@/api/zones';
import { commandListsKey, outcome, useCommandLists, type CommandList } from '@/api/users';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { cell, headCell } from '@/components/DenseTable';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { usePhone, useReveal } from '@/lib/phone';
import { useShortcuts } from '@/lib/shortcuts';
import { useUndo, useUnsaved } from '@/lib/undo';
import { cn } from '@/lib/utils';
import { lockedOk, reasonText } from '@/lib/admin';
import { plainText } from '@/lib/foreign';
import { areaTitle } from '@/lib/zones';
import { Card, Cards } from './Cards';
import { PhoneNote } from './PhoneNote';
import { PageHeader } from '@/components/PageHeader';

function ListPanel({
  list,
  readOnly,
  onClose,
}: {
  list: CommandList;
  readOnly: boolean;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const panel = useReveal<HTMLElement>();
  const qc = useQueryClient();
  const { saved, saving } = useUndo();
  const profiles = useProfiles();
  const lists = useCommandLists(true);
  const [draft, setDraft] = useState<CommandList>(list);
  const [path, setPath] = useState('');
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null);
  const [removing, setRemoving] = useState(false);
  const [conflict, setConflict] = useState(false);
  const [base, setBase] = useState(list);
  const dirty = JSON.stringify(draft.entries) !== JSON.stringify(base.entries);
  useUnsaved(dirty);
  const pathId = useId();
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
      setMessage({ ok: false, text: t('admin.conflict') });
      return null;
    }
    setMessage(r.ok ? { ok: true, text: t('admin.saved') } : { ok: false, text: reasonText(t, r) });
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
      saved(t('lists.undo.changed', { name: after.name }), () => void write(after, before));
  };
  const change = (next: CommandList) => {
    if (conflict) return;
    setDraft(next);
    setMessage(lockedOk(next.entries) ? null : { ok: false, text: t('lists.oneLocked') });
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
      className="flex w-full flex-col gap-4 rounded-lg border border-border bg-surface p-5 xl:w-[28rem]"
    >
      <div className="flex items-start justify-between gap-3">
        <h2 className="wrap-anywhere md:truncate text-lg font-semibold">
          <bdi>{draft.name}</bdi>
        </h2>
        <Button variant="ghost" size="sm" aria-label={t('admin.closePanel')} onClick={onClose}>
          <X aria-hidden className="size-4" />
        </Button>
      </div>
      <p className="text-sm text-muted">{t('lists.explain')}</p>
      {readOnly ? (
        <Cards label={t('lists.entries')}>
          {draft.entries.map((e) => (
            <Card
              key={e.path}
              mono
              title={<bdi>{e.path}</bdi>}
              facts={[
                { label: t('lists.passable'), value: t(e.passable ? 'lists.yes' : 'lists.no') },
              ]}
            />
          ))}
        </Cards>
      ) : (
        <table className="w-full text-sm">
          <thead className="text-left text-muted">
            <tr>
              <th className="py-2 font-medium">{t('lists.path')}</th>
              <th className="py-2 font-medium">{t('lists.passable')}</th>
              <th className="w-8" />
            </tr>
          </thead>
          <tbody>
            {draft.entries.map((e, i) => (
              <tr key={e.path} className="border-t border-border">
                <td className="py-2 font-mono">
                  <bdi>{e.path}</bdi>
                </td>
                <td className="py-2">
                  <input
                    type="checkbox"
                    aria-label={t('lists.passableFor', { path: e.path })}
                    disabled={readOnly}
                    checked={e.passable}
                    onChange={(ev) =>
                      change({
                        ...draft,
                        entries: draft.entries.map((x, j) =>
                          j === i ? { ...x, passable: ev.target.checked } : x,
                        ),
                      })
                    }
                  />
                </td>
                <td className="py-2">
                  {!readOnly && (
                    <button
                      type="button"
                      className="text-muted hover:text-danger"
                      aria-label={t('admin.removeItem', { name: e.path })}
                      onClick={() =>
                        change({ ...draft, entries: draft.entries.filter((_, j) => j !== i) })
                      }
                    >
                      <X aria-hidden className="size-4" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {!readOnly && (
        <form onSubmit={add} className="flex gap-2">
          <label htmlFor={pathId} className="sr-only">
            {t('lists.addLabel')}
          </label>
          <Input
            id={pathId}
            className="font-mono"
            list={catalogId}
            placeholder={t('lists.addPlaceholder')}
            autoComplete="off"
            value={path}
            onChange={(e) => setPath(e.target.value)}
          />
          <datalist id={catalogId}>
            {catalog.map((c) => (
              <option key={c} value={c} />
            ))}
          </datalist>
          <Button type="submit" variant="outline">
            {t('lists.add')}
          </Button>
        </form>
      )}
      {message && (
        <p
          role={message.ok ? 'status' : 'alert'}
          className={message.ok ? 'text-sm text-ok' : 'text-sm text-danger'}
        >
          {message.text}
        </p>
      )}
      {!readOnly && !conflict && (
        <Button
          className="self-start"
          disabled={!dirty || !lockedOk(draft.entries)}
          onClick={() => void save()}
        >
          {t('admin.save')}
        </Button>
      )}
      {conflict && (
        <Button
          variant="outline"
          className="self-start"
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
      {!readOnly && (
        <Button
          variant="outline"
          className="self-start border-danger text-danger"
          onClick={() => setRemoving(true)}
        >
          {t('lists.delete')}
        </Button>
      )}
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
          else setMessage({ ok: false, text: reasonText(t, r) });
        }}
      />
    </aside>
  );
}

// CommandListsPage manages the command lists and the passable commands
// (ROLE-005, ROLE-007): all for the RCON admin, his own for a server
// admin; the backend decides. A new list belongs to one of the areas the
// caller sees; with only one there is nothing to choose (FB-1). The
// servers without an admin form no area for a list.
export function CommandListsPage() {
  const { t } = useTranslation();
  const phone = usePhone();
  const qc = useQueryClient();
  const lists = useCommandLists(true);
  const [q, setQ] = useState('');
  const [open, setOpen] = useState<string | null>(null);
  const { guard } = useUndo();
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  const nameId = useId();
  const areas = useAreas();
  const zones = useZones();
  const choices = (areas.data ?? []).filter((a) => a.key !== '');
  const [picked, setPicked] = useState('');
  const areaKey = choices.length === 1 ? (choices[0]?.key ?? '') : picked;
  const areaOf = (key?: string) =>
    key
      ? areaTitle(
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
    setError('');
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
      setError(reasonText(t, (err as { problem?: { reason?: string; detail?: string } }).problem));
    }
  };

  return (
    <div className="flex flex-col gap-4 xl:flex-row xl:items-start">
      <div className="flex min-w-0 flex-1 flex-col gap-4">
        <PageHeader title={t('nav.commandLists')} description={t('lists.intro')}>
          <p className="text-sm text-muted">{t('lists.summary', { count: all.length })}</p>
        </PageHeader>
        <PhoneNote />
        <div className="flex flex-wrap gap-2">
          <Input
            type="search"
            className="w-full sm:w-72"
            placeholder={t('lists.search')}
            aria-label={t('lists.searchLabel')}
            value={q}
            onChange={(e) => setQ(e.target.value)}
          />
          {!phone && (
            <form onSubmit={create} className="flex gap-2">
              <label htmlFor={nameId} className="sr-only">
                {t('lists.newName')}
              </label>
              <Input
                id={nameId}
                placeholder={t('lists.newName')}
                value={name}
                onChange={(e) => setName(e.target.value)}
              />
              {choices.length > 1 && (
                <select
                  aria-label={t('lists.areaOfNew')}
                  className="h-10 rounded-md border border-control bg-surface px-2 text-sm"
                  value={picked}
                  onChange={(e) => setPicked(e.target.value)}
                >
                  <option value="">{t('lists.areaChoose')}</option>
                  {choices.map((a) => (
                    <option key={a.key} value={a.key}>
                      {plainText(areaOf(a.key))}
                    </option>
                  ))}
                </select>
              )}
              <Button type="submit" disabled={!name.trim() || !areaKey}>
                {t('lists.create')}
              </Button>
            </form>
          )}
        </div>
        {error && (
          <p role="alert" className="text-sm text-danger">
            {error}
          </p>
        )}
        {phone ? (
          <Cards
            label={t('nav.commandLists')}
            empty={
              shown.length === 0 ? t(lists.isPending ? 'app.loading' : 'lists.none') : undefined
            }
          >
            {shown.map((l) => (
              <Card
                key={l.id}
                title={<bdi>{l.name}</bdi>}
                selected={open === l.id}
                onOpen={() => guard(() => setOpen(l.id))}
                facts={[
                  { label: t('lists.area'), value: <bdi>{areaOf(l.area_key)}</bdi> },
                  {
                    label: t('lists.entries'),
                    value: (
                      <bdi className="font-mono">{l.entries.map((e) => e.path).join(', ')}</bdi>
                    ),
                  },
                  {
                    label: t('lists.passable'),
                    value: t('lists.passableCount', {
                      count: l.entries.filter((e) => e.passable).length,
                    }),
                  },
                ]}
              />
            ))}
          </Cards>
        ) : (
          <div className="overflow-x-auto rounded-lg border border-border bg-surface">
            <table className="w-full text-sm">
              <thead className="text-left text-muted">
                <tr>
                  <th className={headCell}>{t('lists.name')}</th>
                  <th className={headCell}>{t('lists.area')}</th>
                  <th className={headCell}>{t('lists.entries')}</th>
                  <th className={headCell}>{t('lists.passable')}</th>
                </tr>
              </thead>
              <tbody>
                {shown.map((l) => (
                  <tr
                    key={l.id}
                    className={cn('border-t border-border', open === l.id && 'bg-surface-raised')}
                  >
                    <td className={cell}>
                      <button
                        type="button"
                        className="hover:underline"
                        onClick={() => guard(() => setOpen(l.id))}
                      >
                        <bdi>{l.name}</bdi>
                      </button>
                    </td>
                    <td className={cell}>
                      <bdi>{areaOf(l.area_key)}</bdi>
                    </td>
                    <td className={`max-w-80 wrap-anywhere md:truncate ${cell} font-mono`}>
                      <bdi>{l.entries.map((e) => e.path).join(', ')}</bdi>
                    </td>
                    <td className={cell}>
                      {t('lists.passableCount', {
                        count: l.entries.filter((e) => e.passable).length,
                      })}
                    </td>
                  </tr>
                ))}
                {shown.length === 0 && (
                  <tr>
                    <td colSpan={4} className="p-6 text-center text-muted">
                      {t(lists.isPending ? 'app.loading' : 'lists.none')}
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
      {current && (
        <ListPanel
          key={current.id}
          list={current}
          readOnly={phone}
          onClose={() => guard(() => setOpen(null))}
        />
      )}
    </div>
  );
}
