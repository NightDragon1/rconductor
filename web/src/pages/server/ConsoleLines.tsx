// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  AlignLeft,
  Check,
  Copy,
  MessageSquare,
  Terminal,
  Users,
  type LucideIcon,
} from 'lucide-react';
import { useRef, useState, type KeyboardEvent, type MouseEvent, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import type { TFunction } from 'i18next';
import { CopyButton } from '@/components/CopyButton';
import { ForeignText } from '@/components/ForeignText';
import { copyText } from '@/lib/clipboard';
import { isRunning, type CmdBlock, type LogBlock, type MsgBlock } from '@/lib/console';
import { formatClock, formatDateTime, formatIso } from '@/lib/datetime';
import type { Formatting } from '@/lib/formatting';
import { usePhone } from '@/lib/phone';
import { detailText } from '@/lib/problem';
import { stripCodes } from '@/lib/serverpage';
import { cn } from '@/lib/utils';

// The lines of the console (CMD-012, Design 11.1), shared by the console
// of the admins and that of moderator and supporter: time, symbol, text,
// 13 px on 16 px without a gap, as in a log. The time takes the width of its
// characters: browsers may round each of them to a full pixel.
const grid =
  'relative grid grid-cols-[8ch_16px_minmax(0,1fr)] gap-x-2.5 pr-6 pl-3 font-mono text-[13px] leading-4 max-md:grid-cols-[5ch_16px_minmax(0,1fr)] max-md:gap-x-2 max-md:pl-2.5';

// Reason codes with their own text (Design 3.5).
const reasons = [
  'not_found',
  'not_in_list',
  'wrapper_blocked',
  'rate_limited',
  'invalid',
  'server_unavailable',
  'timeout',
  'busy',
  'command_failed',
  'message_too_long',
];

function reasonText(t: TFunction, b: CmdBlock): string {
  if (b.reason === 'rate_limited' && b.retryAfter) {
    return t('commands.reason.rate_limited_wait', { s: b.retryAfter });
  }
  return t(
    reasons.includes(b.reason ?? '') ? `commands.reason.${b.reason}` : 'commands.reason.other',
  );
}

// On a phone a long answer shows its first lines and a button for the rest.
const FOLD_FROM = 5;
const FOLD_TO = 3;

function Clock({ ts }: { ts: string }) {
  const phone = usePhone();
  return (
    <time dateTime={ts} className="text-muted">
      {phone ? formatClock(ts) : formatIso(ts).slice(11)}
    </time>
  );
}

function LineIcon({ icon: Icon, className }: { icon: LucideIcon; className: string }) {
  return <Icon aria-hidden size={15} className={cn('mt-px', className)} />;
}

// CopyIcon copies a command with its answer. It lies over the end of the
// line, so that the line keeps its height.
function CopyIcon({ text, target }: { text: string; target: RefObject<HTMLElement | null> }) {
  const { t } = useTranslation();
  const [state, setState] = useState<'idle' | 'copied' | 'selected'>('idle');
  const label = t('console.copy');
  return (
    <span className="absolute -top-1 right-3 z-10 flex items-center rounded bg-surface-raised opacity-0 group-focus-within:opacity-100 group-hover:opacity-100">
      <span role="status" className="px-1.5 font-sans text-hint text-muted empty:hidden">
        {state === 'copied' ? t('copy.copied') : state === 'selected' ? t('copy.pressCtrlC') : ''}
      </span>
      <button
        type="button"
        aria-label={label}
        title={label}
        className="flex size-6 items-center justify-center rounded text-muted hover:text-text"
        onClick={() => void copyText(text, target.current).then(setState)}
      >
        {state === 'copied' ? <Check aria-hidden size={15} /> : <Copy aria-hidden size={15} />}
      </button>
    </span>
  );
}

// CommandLine is one command with its answer: a one-line answer behind the
// command, a longer one below it. Whose it is and when stands at the
// symbol, on a phone also below the command after a tap.
export function CommandLine({
  b,
  own,
  now,
  formatting,
}: {
  b: CmdBlock;
  own: boolean;
  now: number;
  formatting?: Formatting;
}) {
  const { t, i18n } = useTranslation();
  const phone = usePhone();
  const [open, setOpen] = useState(false);
  const [full, setFull] = useState(false);
  const answerRef = useRef<HTMLElement>(null);
  const running = isRunning(b, now);
  const failed = b.result !== 'ok' && !running;
  // Answers are foreign data: text only, color codes dropped (SEC-006), or
  // shown as styles of the fixed list with formatting (CMD-017).
  const raw = (b.response ?? '').replace(/\n+$/, '');
  const answer = stripCodes(raw);
  // Without an answer of the game the panel says what went wrong.
  const why = failed && !answer ? reasonText(t, b) : '';
  const detail = why ? detailText(t, b) : '';
  const copy = [b.command, answer || [why, detail && `(${detail})`].filter(Boolean).join(' ')]
    .filter(Boolean)
    .join('\n');
  const lines = (formatting ? raw : answer).split('\n');
  const folds = phone && lines.length >= FOLD_FROM;
  const shown = folds && !full ? lines.slice(0, FOLD_TO) : lines;
  const below = lines.length > 1;
  const who = [
    formatDateTime(b.ts, i18n.language),
    own && b.pseudonym,
    b.role && t(`role.${b.role}`),
  ].filter(Boolean);
  const label = [
    own
      ? t('console.ownCommand')
      : b.pseudonym
        ? t('console.commandOf', { name: b.pseudonym })
        : t('console.others'),
    ...who,
  ].join(' · ');
  const toggle = (e: MouseEvent | KeyboardEvent) => {
    e.stopPropagation();
    if (e.type === 'keydown') e.preventDefault();
    setOpen((o) => !o);
  };
  const symbol = own ? (
    <LineIcon icon={Terminal} className="text-console-own" />
  ) : (
    <LineIcon icon={Users} className="text-console-others" />
  );
  const details = phone && open && (
    <span className="flex flex-wrap items-center justify-between gap-x-2 font-sans text-hint text-muted">
      {who.join(' · ')}
      <CopyButton text={copy} target={answerRef} label={t('console.copy')} />
    </span>
  );
  return (
    <article
      aria-label={b.command}
      data-tone={failed ? 'error' : own ? 'own' : 'others'}
      className={cn(grid, 'group', phone && 'cursor-pointer')}
      onClick={phone ? toggle : undefined}
    >
      <Clock ts={b.ts} />
      {phone ? (
        // The whole line takes the tap; the symbol takes the keyboard.
        <span
          role="button"
          tabIndex={0}
          aria-expanded={open}
          aria-label={label}
          onClick={toggle}
          onKeyDown={(e) => (e.key === 'Enter' || e.key === ' ') && toggle(e)}
        >
          {symbol}
        </span>
      ) : (
        <span role="img" aria-label={label} title={label}>
          {symbol}
        </span>
      )}
      <div className="wrap-anywhere text-console-text">
        {!own && b.pseudonym && (
          <>
            <bdi className="text-muted">{b.pseudonym}</bdi>{' '}
          </>
        )}
        <code className={own ? 'text-console-own' : 'text-console-others'}>
          <ForeignText text={b.command} />
        </code>
        {running && <span className="text-muted"> {t('console.running')}</span>}
        {(why || (answer && !below)) && (
          <span className={failed ? 'text-danger' : 'text-muted'}>{' → '}</span>
        )}
        {below && details}
        {answer && (
          <pre
            ref={answerRef as RefObject<HTMLPreElement | null>}
            className={cn('whitespace-pre-wrap', !below && 'inline', failed && 'text-danger')}
          >
            <ForeignText text={shown.join('\n')} formatting={formatting} />
          </pre>
        )}
        {why && (
          <span ref={answerRef} className="text-danger">
            <span>{why}</span>
            {detail && (
              <>
                {' '}
                <span>({detail})</span>
              </>
            )}
          </span>
        )}
        {!below && details}
        {folds && (
          // 32 px to see, 44 px to tap (Design 11.1).
          <button
            type="button"
            className="-my-1.5 block min-h-11 min-w-11 text-left text-text"
            onClick={(e) => {
              e.stopPropagation();
              setFull((f) => !f);
            }}
          >
            {full
              ? t('console.showLess')
              : t('console.moreLines', { count: lines.length - FOLD_TO })}
          </button>
        )}
        {b.truncated && <p className="text-hint text-warn">{t('history.truncated')}</p>}
      </div>
      {!phone && <CopyIcon text={copy} target={answerRef} />}
    </article>
  );
}

// ServerLines are the log lines or messages of one delivery, each on its
// own line.
export function ServerLines({ b }: { b: LogBlock | MsgBlock }) {
  const { t } = useTranslation();
  // The mark of the panel, apart from the foreign lines (UI-022).
  const log = b.kind === 'log';
  if (b.gap !== undefined) return <GapMark omitted={b.gap} messages={!log} />;
  return (
    <section
      aria-label={t(log ? 'console.logLines' : 'console.messages')}
      data-tone={log ? 'log' : 'message'}
      className={log ? 'text-muted' : 'text-console-text'}
    >
      {b.lines.map((line, i) => (
        <div key={i} className={grid}>
          <Clock ts={b.ts} />
          {log ? (
            <LineIcon icon={AlignLeft} className="text-muted" />
          ) : (
            <LineIcon icon={MessageSquare} className="text-console-message" />
          )}
          <span className={cn('wrap-anywhere whitespace-pre-wrap', log && 'text-hint')}>
            <ForeignText text={stripCodes(line)} />
          </span>
        </div>
      ))}
    </section>
  );
}

// GapMark tells how many log lines or messages passed meanwhile. It is set apart from
// the lines (own element, no monospace, an icon-free note role), so that a
// container line with the same text cannot pass for it.
export function GapMark({ omitted, messages = false }: { omitted: number; messages?: boolean }) {
  const { t } = useTranslation();
  return (
    <span
      role="note"
      data-gap=""
      className="my-1 block rounded bg-surface px-2 py-0.5 font-sans text-hint text-warn italic"
    >
      {t(messages ? 'console.messagesOmitted' : 'console.omitted', { count: omitted })}
    </span>
  );
}
