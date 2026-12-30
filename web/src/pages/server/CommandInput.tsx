// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { ForeignText } from '@/components/ForeignText';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import type { Command } from '@/lib/commandform';
import { missing, suggest, take, type Suggestion } from '@/lib/commandinput';
import { missingSlash } from '@/lib/console';
import { usePhone } from '@/lib/phone';
import type { Player } from '@/lib/players';
import { cn } from '@/lib/utils';

// SlashHint warns before sending when every command of the server starts
// with "/" and the input does not (CAT-005); it never changes the input.
export function SlashHint({ paths, input }: { paths: string[]; input: string }) {
  const { t } = useTranslation();
  if (!missingSlash(paths, input)) return null;
  return (
    <p role="status" className="mt-1 text-hint text-warn">
      {t('console.slashHint')}
    </p>
  );
}

const MAX_SUGGESTIONS = 8;

// CommandInput is the input line of the consoles (CMD-002, CMD-015): free
// input with suggestions for command, player and fixed values, a grey hint
// for what is missing and the own commands on the arrow keys. All of it is
// a help only; the backend decides on every command.
export function CommandInput({
  value,
  onChange,
  walk,
  onWalk,
  commands,
  players,
  own,
  busy,
  onSend,
  offline = false,
  tools,
}: {
  value: string;
  onChange: (text: string) => void;
  walk: number;
  onWalk: (i: number) => void;
  commands: Command[];
  players: Player[];
  own: string[];
  busy: boolean;
  onSend: (command: string) => void;
  // offline says above the input on a phone that RCON is not connected
  // (FB-26).
  offline?: boolean;
  tools?: ReactNode;
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  const hintId = useId();
  const field = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  // Chosen with the arrow keys; only then Enter takes it instead of sending.
  const [chosen, setChosen] = useState(-1);
  // Where the caret stands; undefined is the end of a text set from outside.
  const [caret, setCaret] = useState<number>();
  const moveTo = useRef<number>(undefined);
  useLayoutEffect(() => {
    if (moveTo.current === undefined) return;
    field.current?.setSelectionRange(moveTo.current, moveTo.current);
    moveTo.current = undefined;
  });

  const at = Math.min(caret ?? value.length, value.length);
  const before = value.slice(0, at);
  const list = open ? suggest(before, commands, players).slice(0, MAX_SUGGESTIONS) : [];
  const marked = Math.max(chosen, 0);
  const hint = missing(value, commands, players);

  const set = (text: string, to?: number) => {
    onChange(text);
    setCaret(to);
    setChosen(-1);
  };
  const accept = (s: Suggestion) => {
    const next = take(s, before, value.slice(at), commands, players);
    set(next.text, next.caret);
    moveTo.current = next.caret;
    onWalk(-1);
  };
  const recall = (i: number) => {
    setOpen(false);
    onWalk(i);
    set(i >= 0 ? (own[i] ?? '') : '');
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const up = e.key === 'ArrowUp';
    const s = list[marked];
    if (s && ((e.key === 'Tab' && !e.shiftKey) || (e.key === 'Enter' && chosen >= 0))) {
      e.preventDefault();
      accept(s);
    } else if (s && (up || e.key === 'ArrowDown')) {
      e.preventDefault();
      setChosen((chosen + (up ? (chosen < 0 ? 0 : -1) : 1) + list.length) % list.length);
    } else if (s && e.key === 'Escape') {
      setOpen(false);
    } else if (up && own.length > 0) {
      e.preventDefault();
      recall(Math.min(walk + 1, own.length - 1));
    } else if (e.key === 'ArrowDown' && walk >= 0) {
      e.preventDefault();
      recall(walk - 1);
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const command = value.trim();
    if (!command || busy) return;
    set('');
    onWalk(-1);
    onSend(command);
  };
  return (
    <form
      onSubmit={submit}
      className="border-t border-border bg-surface p-3 max-md:sticky max-md:p-2 max-md:bottom-0 max-md:z-10"
    >
      {phone && offline && (
        <p role="status" className="mb-2 text-body text-danger">
          {t('console.notConnected')}
        </p>
      )}
      <div className="flex items-center gap-2 max-md:gap-1.5">
        <div className="relative min-w-0 flex-1">
          {list.length > 0 && <Suggestions list={list} marked={marked} onTake={accept} />}
          <Input
            ref={field}
            className={cn(
              'bg-background font-mono text-console-input max-md:px-2 md:h-10 md:text-[15px]',
              // The placeholder needs the narrower font beside the palette.
              !value && 'max-md:font-sans',
            )}
            aria-label={t('console.input')}
            aria-describedby={hint ? hintId : undefined}
            placeholder={t('console.placeholder')}
            autoComplete="off"
            spellCheck={false}
            value={value}
            onChange={(e) => {
              setOpen(true);
              set(e.target.value, e.target.selectionStart ?? undefined);
              onWalk(-1);
            }}
            onSelect={(e) => setCaret(e.currentTarget.selectionStart ?? undefined)}
            onKeyDown={onKey}
            onFocus={() => setOpen(true)}
            onBlur={() => setOpen(false)}
          />
          {/* The hint stands behind the text and is no part of it. Without
              room it wraps below the line, where it is cut off. */}
          <span
            aria-hidden
            className="pointer-events-none absolute inset-y-px right-2 left-[9px] flex md:left-[13px] flex-wrap overflow-hidden font-mono whitespace-pre text-muted max-md:text-base max-md:leading-[42px] md:text-[15px] md:leading-[38px]"
          >
            <span className="invisible flex-none">{value}</span>
            <span id={hintId} className="flex-none">
              {hint}
            </span>
          </span>
        </div>
        {tools}
        <Button
          type="submit"
          className="max-md:px-2.5 md:h-10 md:min-h-10"
          disabled={!value.trim() || busy}
        >
          {t('console.send')}
        </Button>
      </div>
      <SlashHint paths={commands.map((c) => c.path)} input={value} />
    </form>
  );
}

function Suggestions({
  list,
  marked,
  onTake,
}: {
  list: Suggestion[];
  marked: number;
  onTake: (s: Suggestion) => void;
}) {
  const { t } = useTranslation();
  return (
    <ul
      aria-label={t('console.suggestions')}
      data-scrolls
      className="absolute bottom-full left-0 z-10 mb-2 w-75 max-w-full overflow-hidden rounded-lg border border-control bg-surface py-1 shadow-lg max-md:static max-md:flex max-md:w-full max-md:gap-2 max-md:overflow-x-auto max-md:border-0 max-md:py-0 max-md:shadow-none"
    >
      {list.map((s, i) => (
        <li key={`${s.kind}:${s.value}:${s.label}`} className="max-md:shrink-0">
          <button
            type="button"
            aria-current={i === marked || undefined}
            className={cn(
              'flex min-h-8 w-full items-center gap-3 px-3 text-left text-[13px] max-md:min-h-11 max-md:rounded-md max-md:border max-md:border-border max-md:whitespace-nowrap',
              i === marked && 'bg-surface-raised',
            )}
            // The input keeps the focus.
            onMouseDown={(e) => {
              e.preventDefault();
              onTake(s);
            }}
          >
            <span className="min-w-0 flex-1 font-mono wrap-anywhere">
              <ForeignText text={s.label} />
              {s.id && (
                <span className="ml-2 text-hint text-muted">
                  <ForeignText text={s.id} />
                </span>
              )}
            </span>
            {i === marked && (
              <span className="text-hint text-muted max-md:hidden">{t('console.tab')}</span>
            )}
          </button>
        </li>
      ))}
    </ul>
  );
}
