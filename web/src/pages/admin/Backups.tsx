// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { TFunction } from 'i18next';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import type { components } from '@/api/schema';
import { outcome } from '@/api/users';
import { ConfirmDialog } from '@/components/ConfirmDialog';
import { DataTable, rowButton, type Column } from '@/components/layout/DataTable';
import { PageHeader } from '@/components/PageHeader';
import { Button } from '@/components/ui/button';
import { reasonText } from '@/lib/admin';
import { formatDateTime } from '@/lib/datetime';
import { formatDuration, isGoDuration } from '@/lib/duration';
import { decimal } from '@/lib/format';
import { useNote, type Say } from '@/lib/message';

type Backup = components['schemas']['Backup'];
const backupsKey = ['backups'] as const;

// every names the interval of the automatic backups, in whole hours where it
// has them.
function every(t: TFunction, interval: string): string {
  const hours = /^(\d+)h(?:0m)?(?:0s)?$/.exec(interval)?.[1];
  return hours
    ? t('backups.everyHours', { count: Number(hours) })
    : t('backups.every', { span: formatDuration(interval) });
}

// BackupsPage lists the copies of the panel database (NFR-022): write one
// now, download, delete. Only the RCON admin reaches it, and only on the
// desktop; the backend checks every request.
export function BackupsPage() {
  const { t, i18n } = useTranslation();
  const qc = useQueryClient();
  const [running, setRunning] = useState(false);
  const [removing, setRemoving] = useState<Backup | null>(null);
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

  const time = (b: Backup) => formatDateTime(b.created_at, i18n.language);
  const columns: Column<Backup>[] = [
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
            size="sm"
            variant="quiet"
            className={rowButton}
            aria-label={t('backups.downloadOf', { time: time(b) })}
            onClick={() => void download(b)}
          >
            {t('backups.download')}
          </Button>
          <Button
            size="sm"
            variant="danger"
            className={rowButton}
            aria-label={t('backups.deleteOf', { time: time(b) })}
            onClick={() => setRemoving(b)}
          >
            {t('backups.delete')}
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
      />
      {message && (
        <p
          role={message.ok ? 'status' : 'alert'}
          className={message.ok ? 'text-body text-ok' : 'text-body text-danger'}
        >
          {message.text}
        </p>
      )}
      {backups.isError ? (
        <p role="alert" className="text-body text-danger">
          {t('app.error')}
        </p>
      ) : (
        <DataTable
          label={t('nav.backups')}
          columns={columns}
          rows={backups.data ?? []}
          rowKey={(b) => b.name}
          rowProps={() => ({ 'data-testid': 'backup' })}
          empty={t(backups.isPending ? 'app.loading' : 'backups.none')}
        />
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
              async () =>
                must(await api.DELETE('/backups/{name}', { params: { path: { name: b.name } } })),
              (t) => t('backups.deleted'),
            );
        }}
      />
    </div>
  );
}
