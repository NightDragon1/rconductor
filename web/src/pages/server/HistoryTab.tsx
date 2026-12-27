// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useHistory, type HistoryEntry } from '@/api/servers';
import { Button } from '@/components/ui/button';
import { CopyButton } from '@/components/CopyButton';
import { ForeignText } from '@/components/ForeignText';
import { stripCodes } from '@/lib/serverpage';
import { cn } from '@/lib/utils';
import { useServer } from '@/api/live-servers';
import { formatDateTime } from '@/lib/datetime';

const resultTone: Record<HistoryEntry['result'], string> = {
  ok: 'text-ok',
  denied: 'text-danger',
  error: 'text-danger',
  timeout: 'text-warn',
};

function Entry({ e }: { e: HistoryEntry }) {
  const { t, i18n } = useTranslation();
  const pre = useRef<HTMLPreElement>(null);
  // Answers are foreign data: text only, color codes dropped (SEC-006).
  const answer = e.response ? stripCodes(e.response) : '';
  return (
    <li className="flex flex-col gap-1.5 border-t border-border px-4 py-3 first:border-t-0">
      <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-body">
        <time dateTime={e.ts} className="font-mono text-muted">
          {formatDateTime(e.ts, i18n.language)}
        </time>
        {e.pseudonym && <bdi className="font-semibold">{e.pseudonym}</bdi>}
        {e.role && <span className="text-muted">{t(`role.${e.role}`)}</span>}
        <code className="rounded bg-surface-raised px-1.5 py-0.5 font-mono">
          <ForeignText text={e.command} />
        </code>
        <span className={cn('ml-auto', resultTone[e.result])}>
          {t(`history.result.${e.result}`)}
          {e.reason && <span className="ml-1 font-mono text-hint">({e.reason})</span>}
        </span>
      </div>
      {answer && (
        <details className="text-body">
          <summary className="cursor-pointer text-muted max-md:py-3">
            {t('history.response')}
          </summary>
          <pre
            ref={pre}
            className="mt-1 overflow-x-auto rounded bg-surface-raised p-2 font-mono wrap-anywhere text-hint whitespace-pre-wrap"
          >
            <ForeignText text={answer} />
          </pre>
          <div className="mt-1 flex items-center gap-3">
            <CopyButton text={answer} target={pre} label={t('history.copy')} />
            {e.truncated && <span className="text-hint text-warn">{t('history.truncated')}</span>}
          </div>
        </details>
      )}
    </li>
  );
}

// HistoryTab lists the commands of the server, newest first (Design 6.3).
// Which authors a role sees the backend decides (ROLE-009); the switch
// narrows that to the caller's own commands.
export function HistoryTab() {
  const { t } = useTranslation();
  const server = useServer();
  const [own, setOwn] = useState(false);
  const history = useHistory(server?.id ?? '', own);
  const entries = history.data?.pages.flatMap((p) => p.items) ?? [];
  return (
    <section aria-label={t('history.title')} className="flex flex-col gap-stack">
      <label className="flex min-h-11 items-center gap-2 self-start text-body">
        <input
          type="checkbox"
          className="max-md:size-11"
          checked={own}
          onChange={(e) => setOwn(e.target.checked)}
        />
        {t('history.ownOnly')}
      </label>
      {history.isPending && <p className="text-body text-muted">{t('app.loading')}</p>}
      {history.isError && <p className="text-body text-danger">{t('app.error')}</p>}
      {history.isSuccess && entries.length === 0 && (
        <p className="text-body text-muted">{t('history.empty')}</p>
      )}
      {entries.length > 0 && (
        <ol className="rounded-lg border border-border bg-surface">
          {entries.map((e) => (
            <Entry key={e.request_id} e={e} />
          ))}
        </ol>
      )}
      {history.hasNextPage && (
        <Button
          variant="secondary"
          className="self-start"
          disabled={history.isFetchingNextPage}
          onClick={() => void history.fetchNextPage()}
        >
          {t('history.more')}
        </Button>
      )}
    </section>
  );
}
