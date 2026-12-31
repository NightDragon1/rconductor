// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  useState,
  type FormEvent,
  type KeyboardEvent,
  type ReactNode,
} from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { blocksText, close, readBlocks, ready, type Blocks } from '@/lib/blocks';
import type { Command } from '@/lib/commandform';
import {
  MAX_SUGGESTIONS,
  missing,
  readCommand,
  suggest,
  take,
  type Suggestion,
} from '@/lib/commandinput';
import { missingSlash } from '@/lib/console';
import { usePhone } from '@/lib/phone';
import type { Player } from '@/lib/players';
import { cn } from '@/lib/utils';
import { BlocksInput } from './BlocksInput';
import { Suggestions } from './Suggestions';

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

type Mode = 'text' | 'blocks';

// useMode keeps the last kind of input per user in this browser (CMD-015).
function useMode(user?: string): [Mode, (m: Mode) => void] {
  const key = `console-input:${user ?? ''}`;
  const [mode, setMode] = useState<Mode>(() => {
    try {
      return localStorage.getItem(key) === 'blocks' ? 'blocks' : 'text';
    } catch {
      return 'text';
    }
  });
  return [
    mode,
    (m) => {
      setMode(m);
      try {
        localStorage.setItem(key, m);
      } catch {
        // Without storage it holds until the page is left.
      }
    },
  ];
}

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
  palette,
  tools,
  user,
  stale = false,
  onAskPlayer,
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
  // palette stands left of the input on a phone, else right of it.
  palette: ReactNode;
  tools?: ReactNode;
  user?: string; // whose choice between text and blocks counts
  stale?: boolean; // the player list is out of date: nobody is offered
  onAskPlayer?: () => void; // a value of type player is asked for
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  const hintId = useId();
  const field = useRef<HTMLInputElement>(null);
  const [mode, setMode] = useMode(user);
  const asBlocks = mode === 'blocks' && !phone;
  // The text is the draft; the blocks are read from it again whenever it
  // changes from outside (palette, templates, another server).
  const read = () => ({ text: value, commands, blocks: readBlocks(value, commands, players) });
  const [chain, setChain] = useState(read);
  if (asBlocks && (chain.text !== value || chain.commands !== commands)) setChain(read());
  const setBlocks = (blocks: Blocks) => {
    const text = blocksText(blocks);
    setChain({ text, commands, blocks });
    onChange(text);
    onWalk(-1);
  };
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
  const list = open
    ? suggest(before, commands, players)
        .filter((s) => !stale || s.kind !== 'player')
        .slice(0, phone ? 4 : MAX_SUGGESTIONS)
    : [];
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
  // A command typed in the first block counts as chosen: its required
  // values have to be there too.
  const done = close(chain.blocks, chain.blocks.draft, commands);
  const canSend = asBlocks ? ready(done) : !!value.trim();
  // Only what is shown is sent: another command may bring back values of the
  // one before, then the whole chain is shown first.
  const shown = !asBlocks || blocksText(done).trim() === value.trim();
  // A player asked for needs the list of now.
  const place = asBlocks ? chain.blocks : readCommand(before, commands, players);
  const asking =
    place.command?.params[place.at ?? -1]?.type === 'player'
      ? `${place.command.path}:${place.at}`
      : '';
  const asked = useRef('');
  useEffect(() => {
    if (asked.current === asking) return;
    asked.current = asking;
    if (asking) onAskPlayer?.();
  });
  const submit = (e?: FormEvent) => {
    e?.preventDefault();
    if (!canSend || busy) return;
    if (!shown) return setBlocks(done);
    const command = value.trim();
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
      {phone && list.length > 0 && <Suggestions list={list} marked={-1} onTake={accept} />}
      <div className="flex items-center gap-2 max-md:gap-1.5">
        {phone && palette}
        {!phone && (
          <div
            role="group"
            aria-label={t('console.inputMode')}
            className="flex h-10 shrink-0 rounded-md border border-control p-0.5"
          >
            {(['text', 'blocks'] as const).map((m) => (
              <button
                key={m}
                type="button"
                aria-pressed={mode === m}
                onClick={() => setMode(m)}
                className={cn(
                  'rounded px-3 text-body',
                  mode === m ? 'bg-surface-raised font-semibold text-text' : 'text-muted',
                )}
              >
                {t(`console.${m}`)}
              </button>
            ))}
          </div>
        )}
        {asBlocks ? (
          <BlocksInput
            blocks={chain.blocks}
            onChange={setBlocks}
            onSend={() => (canSend ? submit() : setBlocks(done))}
            commands={commands}
            players={players}
            stale={stale}
          />
        ) : (
          <div className="relative min-w-0 flex-1">
            {!phone && list.length > 0 && (
              <Suggestions list={list} marked={marked} onTake={accept} />
            )}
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
        )}
        {!phone && palette}
        {tools}
        <Button
          type="submit"
          className="max-md:px-2.5 md:h-10 md:min-h-10"
          disabled={!canSend || busy}
        >
          {t('console.send')}
        </Button>
      </div>
      <SlashHint paths={commands.map((c) => c.path)} input={value} />
    </form>
  );
}
