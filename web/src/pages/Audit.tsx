// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useInfiniteQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import { useServers } from '@/api/servers';
import { useSession } from '@/api/session';
import { useManagedUsers } from '@/api/users';
import { actionsColumn, DataTable, rowButton } from '@/components/layout/DataTable';
import { Field } from '@/components/layout/Field';
import { ForeignText } from '@/components/ForeignText';
import { Button } from '@/components/ui/button';
import { stripCodes } from '@/lib/serverpage';
import { cn } from '@/lib/utils';
import { useWide } from '@/lib/wide';
import { PageHeader } from '@/components/PageHeader';
import { formatDateTime } from '@/lib/datetime';

type Kind = 'command' | 'agent' | 'admin' | 'auth';

const resultTone: Record<string, string> = {
  ok: 'text-ok',
  denied: 'text-danger',
  error: 'text-danger',
  timeout: 'text-warn',
};

// AuditPage shows the audit log with filters (AUD-001): the RCON admin
// all, a server admin his scope; the backend decides. Payloads are shown
// as text.
export function AuditPage() {
  const { t } = useTranslation();
  const { data: session } = useSession();
  const [kind, setKind] = useState<Kind | ''>('');
  const [server, setServer] = useState('');
  const servers = useServers();
  const users = useManagedUsers();
  const log = useInfiniteQuery({
    queryKey: ['audit', kind, server],
    queryFn: async ({ pageParam }) =>
      must(
        await api.GET('/audit', {
          params: {
            query: {
              kind: kind || undefined,
              server_id: server || undefined,
              limit: 50,
              cursor: pageParam,
            },
          },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
  });
  const entries = log.data?.pages.flatMap((p) => p.items) ?? [];
  const who = (id?: string) =>
    !id
      ? ''
      : id === session?.user.id
        ? session.user.pseudonym
        : (users.data?.find((u) => u.id === id)?.pseudonym ?? '');
  const serverName = (id?: string) => servers.data?.find((s) => s.id === id)?.name ?? '';
  const select =
    'h-9 max-md:h-11 max-md:w-full rounded-md border border-control bg-surface px-2 text-body';
  const wide = useWide();
  const [shownPayload, setShownPayload] = useState<Set<string>>(new Set());
  const hasPayload = (p: unknown) =>
    p !== undefined && p !== null && Object.keys(p as object).length > 0;
  const togglePayload = (id: string) =>
    setShownPayload((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });
  const payloadText = (p: unknown) => (
    <pre className="mt-1 rounded bg-surface-raised p-2 font-mono text-hint whitespace-pre-wrap wrap-anywhere">
      <ForeignText text={stripCodes(JSON.stringify(p, null, 2))} />
    </pre>
  );

  return (
    <div className="flex flex-col gap-4">
      <PageHeader title={t('nav.audit')} description={t('audit.explain')} />
      <div className="flex flex-wrap items-end gap-3">
        <div className="max-md:w-full">
          <Field label={t('audit.kind')}>
            {(c) => (
              <select
                {...c}
                className={select}
                value={kind}
                onChange={(e) => setKind(e.target.value as Kind | '')}
              >
                <option value="">{t('audit.allKinds')}</option>
                {(['command', 'agent', 'admin', 'auth'] as const).map((k) => (
                  <option key={k} value={k}>
                    {t(`audit.kinds.${k}`)}
                  </option>
                ))}
              </select>
            )}
          </Field>
        </div>
        <div className="max-md:w-full">
          <Field label={t('audit.server')}>
            {(c) => (
              <select
                {...c}
                className={select}
                value={server}
                onChange={(e) => setServer(e.target.value)}
              >
                <option value="">{t('audit.allServers')}</option>
                {(servers.data ?? []).map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
        </div>
      </div>
      {wide ? (
        // From 1024 px the log is a dense table, one row per entry (O6).
        <DataTable
          label={t('audit.entries')}
          rows={entries}
          rowKey={(e) => e.id}
          empty={log.isPending ? t('app.loading') : log.isSuccess ? t('audit.none') : undefined}
          detail={(e) => shownPayload.has(e.id) && payloadText(e.payload)}
          columns={[
            {
              key: 'time',
              header: t('audit.time'),
              className: 'font-mono whitespace-nowrap text-muted',
              cell: (e) => <time dateTime={e.ts}>{formatDateTime(e.ts)}</time>,
            },
            {
              key: 'kind',
              header: t('audit.kind'),
              cell: (e) => (
                <span className="rounded border border-border px-1.5 text-hint whitespace-nowrap">
                  {t(`audit.kinds.${e.kind}`)}
                </span>
              ),
            },
            {
              key: 'action',
              header: t('audit.action'),
              className: 'font-mono',
              cell: (e) => <code>{e.action}</code>,
            },
            {
              key: 'user',
              header: t('audit.user'),
              className: 'font-semibold',
              cell: (e) => <bdi>{who(e.actor_id)}</bdi>,
            },
            {
              key: 'role',
              header: t('audit.role'),
              className: 'text-muted',
              cell: (e) => e.actor_role && t(`role.${e.actor_role}`),
            },
            {
              key: 'server',
              header: t('audit.server'),
              className: 'font-mono text-muted',
              cell: (e) => <bdi>{serverName(e.server_id)}</bdi>,
            },
            {
              key: 'result',
              header: t('audit.result'),
              cell: (e) => (
                <span className={resultTone[e.result] ?? 'text-muted'}>
                  {t(`history.result.${e.result}`)}
                  {e.reason && <code className="ml-1 font-mono text-hint">({e.reason})</code>}
                </span>
              ),
            },
            actionsColumn<(typeof entries)[number]>(
              '',
              (e) =>
                hasPayload(e.payload) && (
                  <Button
                    variant="quiet"
                    size="sm"
                    className={rowButton}
                    aria-expanded={shownPayload.has(e.id)}
                    onClick={() => togglePayload(e.id)}
                  >
                    {t('audit.details')}
                  </Button>
                ),
            ),
          ]}
        />
      ) : (
        <ol aria-label={t('audit.entries')} className="rounded-lg border border-border bg-surface">
          {entries.map((e) => (
            <li
              key={e.id}
              className="flex flex-col gap-1 border-t border-border px-4 py-2.5 text-body first:border-t-0"
            >
              <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
                <time dateTime={e.ts} className="font-mono text-muted">
                  {formatDateTime(e.ts)}
                </time>
                <span className="rounded border border-border px-1.5 text-hint">
                  {t(`audit.kinds.${e.kind}`)}
                </span>
                <code className="font-mono">{e.action}</code>
                {who(e.actor_id) && <bdi className="font-semibold">{who(e.actor_id)}</bdi>}
                {e.actor_role && <span className="text-muted">{t(`role.${e.actor_role}`)}</span>}
                {serverName(e.server_id) && (
                  <bdi className="font-mono text-muted">{serverName(e.server_id)}</bdi>
                )}
                <span className={cn('ml-auto', resultTone[e.result] ?? 'text-muted')}>
                  {t(`history.result.${e.result}`)}
                  {e.reason && <code className="ml-1 font-mono text-hint">({e.reason})</code>}
                </span>
              </div>
              {hasPayload(e.payload) && (
                <details>
                  <summary className="cursor-pointer text-muted max-md:py-3">
                    {t('audit.details')}
                  </summary>
                  {payloadText(e.payload)}
                </details>
              )}
            </li>
          ))}
          {log.isSuccess && entries.length === 0 && (
            <li className="p-6 text-center text-muted">{t('audit.none')}</li>
          )}
          {log.isPending && <li className="p-6 text-center text-muted">{t('app.loading')}</li>}
        </ol>
      )}
      {log.hasNextPage && (
        <Button
          variant="secondary"
          className="self-start"
          disabled={log.isFetchingNextPage}
          onClick={() => void log.fetchNextPage()}
        >
          {t('history.more')}
        </Button>
      )}
    </div>
  );
}
