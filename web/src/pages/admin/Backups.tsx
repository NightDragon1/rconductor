// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { Download, Trash2 } from 'lucide-react';
import { Fragment, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import type { components } from '@/api/schema';
import { outcome, type Outcome } from '@/api/users';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { DataTable, type Column } from '@/components/layout/DataTable';
import { PageHeader } from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { reasonText } from '@/lib/admin';
import { formatDateTime } from '@/lib/datetime';
import { formatDuration, isGoDuration } from '@/lib/duration';
import { decimal } from '@/lib/format';
import { useNote, type Say } from '@/lib/message';
import { cn } from '@/lib/utils';

type Backup = components['schemas']['Backup'];
const backupsKey = ['backups'] as const;
const kinds = ['auto', 'manual', 'pre_migrate'] as const;
// A symbol in a row of the table.
const rowIcon = 'size-9 min-h-9 px-0 lg:size-6 lg:min-h-6';

// every names the interval of the automatic backups, in whole hours where it
// has them.
function every(t: TFunction, interval: string): string {
  const hours = /^(\d+)h(?:0m)?(?:0s)?$/.exec(interval)?.[1];
  return hours
    ? t('backups.everyHours', { count: Number(hours) })
    : t('backups.every', { span: formatDuration(interval) });
}

// BackupsPage lists the copies of the panel database (NFR-022): write one
// now, download, delete, also several at once. Only the RCON admin reaches it, and only on the
// desktop; the backend checks every request.
export function BackupsPage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const [running, setRunning] = useState(false);
  const [removing, setRemoving] = useState<Backup | null>(null);
  const [filter, setFilter] = useState<'all' | Backup['kind']>('all');
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  // The backups a question about several is about; what it says is deleted,
  // also when the list changes meanwhile.
  const [several, setSeveral] = useState<Backup[] | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [message, setMessage] = useNote();
  const backups = useQuery({
    queryKey: backupsKey,
    queryFn: async () => must(await api.GET('/backups')).items,
  });
  const settings = useQuery({
    queryKey: ['settings'],
    queryFn: async () => {
      const r = await api.GET('/settings');
      return { values: must(r), etag: r.response.headers.get('ETag') ?? '' };
    },
  });
  const interval = settings.data?.values['backup.interval'];
  const keep = settings.data?.values['backup.keep_auto'];

  const act = async (id: string, run: () => Promise<unknown>, done?: Say) => {
    setMessage(null);
    const r = await outcome(id, run);
    if (!r.ok) setMessage({ ok: false, text: (t) => reasonText(t, r) });
    else if (done) setMessage({ ok: true, text: done });
    void qc.invalidateQueries({ queryKey: backupsKey });
  };
  const create = async () => {
    setRunning(true);
    await act(
      'create',
      async () => must(await api.POST('/backups')),
      (t) => t('backups.done'),
    );
    setRunning(false);
  };
  const download = (b: Backup) =>
    act(b.name, async () => {
      const blob = must(
        await api.GET('/backups/{name}/file', {
          params: { path: { name: b.name } },
          parseAs: 'blob',
        }),
      ) as unknown as Blob;
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = b.name;
      a.click();
      URL.revokeObjectURL(url);
    });

  const list = backups.data ?? [];
  const count = (k: Backup['kind'], of = list) => of.filter((b) => b.kind === k).length;
  const shown = list.filter((b) => filter === 'all' || b.kind === filter);
  const chosen = shown.filter((b) => selected.has(b.name));
  const toggle = (b: Backup) => {
    const next = new Set(selected);
    if (!next.delete(b.name)) next.add(b.name);
    setSelected(next);
  };
  const remove = async (name: string) =>
    must(await api.DELETE('/backups/{name}', { params: { path: { name } } }));
  // One request after another, each with its own audit entry; a failure
  // stops none of the others, and what failed stays chosen.
  const removeSeveral = async (targets: Backup[]) => {
    setMessage(null);
    setDeleting(true);
    const failed: { b: Backup; r: Outcome }[] = [];
    for (const b of targets) {
      const r = await outcome(b.name, () => remove(b.name));
      if (!r.ok) failed.push({ b, r });
    }
    await qc.invalidateQueries({ queryKey: backupsKey });
    setSelected(new Set(failed.map(({ b }) => b.name)));
    setDeleting(false);
    setMessage(
      failed.length === 0
        ? { ok: true, text: (t) => t('backups.deletedMany', { count: targets.length }) }
        : {
            ok: false,
            text: (t) =>
              [
                t('backups.deletedSome', {
                  done: targets.length - failed.length,
                  all: targets.length,
                }),
                ...failed.map(({ b, r }) =>
                  t('backups.notDeleted', {
                    time: time(b),
                    kind: t(`backups.kindOf.${b.kind}`),
                    reason: reasonText(t, r),
                  }),
                ),
              ].join('\n'),
          },
    );
  };

  const time = (b: Backup) => formatDateTime(b.created_at, i18n.language);
  const columns: Column<Backup>[] = [
    {
      key: 'select',
      className: 'w-10',
      header: (
        <input
          type="checkbox"
          aria-label={t('admin.selectAll')}
          ref={(e) => {
            if (e) e.indeterminate = chosen.length > 0 && chosen.length < shown.length;
          }}
          checked={chosen.length === shown.length}
          disabled={deleting}
          onChange={(e) => setSelected(new Set(e.target.checked ? shown.map((b) => b.name) : []))}
        />
      ),
      cell: (b) => (
        <input
          type="checkbox"
          aria-label={t('backups.select', { time: time(b) })}
          checked={selected.has(b.name)}
          disabled={deleting}
          onChange={() => toggle(b)}
        />
      ),
    },
    { key: 'time', header: t('backups.time'), className: 'whitespace-nowrap', cell: time },
    { key: 'kind', header: t('backups.kind'), cell: (b) => t(`backups.kindOf.${b.kind}`) },
    {
      key: 'size',
      header: t('backups.size'),
      className: 'whitespace-nowrap',
      cell: (b) => t('backups.megabytes', { size: decimal(i18n.language, b.size / 1e6) }),
    },
    {
      key: 'actions',
      header: t('backups.actions'),
      className: 'whitespace-nowrap text-right',
      cell: (b) => (
        <div className="flex justify-end gap-2">
          <Button
            size="icon"
            variant="quiet"
            className={cn(rowIcon, 'text-muted')}
            aria-label={t('backups.downloadOf', { time: time(b) })}
            title={t('backups.download')}
            onClick={() => void download(b)}
          >
            <Download aria-hidden size={16} />
          </Button>
          <Button
            size="icon"
            variant="quiet"
            className={cn(rowIcon, 'text-danger')}
            aria-label={t('backups.deleteOf', { time: time(b) })}
            title={t('backups.delete')}
            disabled={deleting}
            onClick={() => setRemoving(b)}
          >
            <Trash2 aria-hidden size={16} />
          </Button>
        </div>
      ),
    },
  ];
  return (
    <div className="flex flex-col gap-4">
      <PageHeader
        title={t('nav.backups')}
        description={t('backups.explain')}
        actions={
          <Button disabled={running} onClick={() => void create()}>
            {t(running ? 'backups.running' : 'backups.now')}
          </Button>
        }
      >
        <dl
          data-testid="backup-facts"
          className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-body"
        >
          {(['included', 'excluded', 'location'] as const).map((k) => (
            <Fragment key={k}>
              <dt className="font-medium">{t(`backups.${k}Label`)}</dt>
              <dd className="text-muted">{t(`backups.${k}`)}</dd>
            </Fragment>
          ))}
        </dl>
      </PageHeader>
      {message && (
        <p
          role={message.ok ? 'status' : 'alert'}
          className={cn('text-body whitespace-pre-line', message.ok ? 'text-ok' : 'text-danger')}
        >
          {message.text}
        </p>
      )}
      {backups.isError ? (
        <p role="alert" className="text-body text-danger">
          {t('app.error')}
        </p>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-3">
            <div
              role="group"
              aria-label={t('backups.filter')}
              className="flex flex-wrap rounded-md border border-control p-0.5"
            >
              {(['all', ...kinds] as const).map((k) => (
                <button
                  key={k}
                  type="button"
                  aria-pressed={filter === k}
                  disabled={deleting}
                  onClick={() => {
                    // Nothing out of sight is ever chosen.
                    setFilter(k);
                    setSelected(new Set());
                  }}
                  className={cn(
                    'h-8 rounded px-3 text-body disabled:opacity-50',
                    filter === k ? 'bg-surface-raised font-semibold text-text' : 'text-muted',
                  )}
                >
                  {t('backups.filterOf', {
                    kind: t(k === 'all' ? 'backups.filterAll' : `backups.kindOf.${k}`),
                    number: k === 'all' ? list.length : count(k),
                  })}
                </button>
              ))}
            </div>
            {chosen.length > 0 && (
              <div
                role="toolbar"
                aria-label={t('admin.bulk.label')}
                className="flex items-center gap-3"
              >
                <span className="text-body font-semibold">
                  {t('backups.selected', { number: chosen.length })}
                </span>
                <Button
                  variant="danger"
                  size="sm"
                  disabled={deleting}
                  onClick={() => setSeveral(chosen)}
                >
                  {t('backups.delete')}
                </Button>
              </div>
            )}
          </div>
          <DataTable
            label={t('nav.backups')}
            columns={columns}
            rows={shown}
            rowKey={(b) => b.name}
            rowProps={() => ({ 'data-testid': 'backup' })}
            empty={t(
              backups.isPending
                ? 'app.loading'
                : list.length === 0
                  ? 'backups.none'
                  : 'backups.noneOfKind',
            )}
          />
        </>
      )}
      <p className="text-body text-muted">
        {isGoDuration(interval) && typeof keep === 'number' && (
          <>{t('backups.schedule', { interval: every(t, interval), keep })} </>
        )}
        {t('backups.hint')}
      </p>
      <ConfirmDialog
        open={!!removing}
        title={t('backups.deleteTitle')}
        text={t('backups.deleteText')}
        action={t('backups.delete')}
        onClose={() => setRemoving(null)}
        onConfirm={() => {
          const b = removing;
          setRemoving(null);
          if (b)
            void act(
              b.name,
              () => remove(b.name),
              (t) => t('backups.deleted'),
            );
        }}
      />
      <ConfirmDialog
        open={!!several}
        title={t('backups.deleteManyTitle')}
        text={t('backups.deleteMany', { count: several?.length ?? 0 })}
        action={t('backups.delete')}
        onClose={() => setSeveral(null)}
        onConfirm={() => {
          setSeveral(null);
          if (several) void removeSeveral(several);
        }}
      >
        <p className="text-body">
          {kinds
            .filter((k) => several && count(k, several) > 0)
            .map((k) =>
              t('backups.perKind', {
                kind: t(`backups.kindOf.${k}`),
                number: count(k, several ?? []),
              }),
            )
            .join(', ')}
        </p>
        {several?.length === list.length && (
          <p className="text-body font-medium text-danger">{t('backups.deleteAll')}</p>
        )}
      </ConfirmDialog>
    </div>
  );
}
