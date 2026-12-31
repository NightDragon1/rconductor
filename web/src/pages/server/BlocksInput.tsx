// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { X } from 'lucide-react';
import { useLayoutEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { ForeignText } from '@/components/ForeignText';
import {
  back,
  checkPlayers,
  close,
  COMMAND,
  emptyBlocks,
  open,
  spaceCloses,
  typed,
  suggestBlock,
  type Blocks,
} from '@/lib/blocks';
import type { Command } from '@/lib/commandform';
import { MAX_SUGGESTIONS } from '@/lib/commandinput';
import { plainText } from '@/lib/foreign';
import type { Player } from '@/lib/players';
import { cn } from '@/lib/utils';
import { PlayerName } from './PlayerName';
import { Suggestions } from './Suggestions';

// The arrow of a block: the first one starts straight, the last one ends
// straight. The outer shape is the frame, the inner one the ground.
const arrow = (first: boolean, last: boolean) =>
  `polygon(0 0, ${last ? '100% 0, 100% 100%' : 'calc(100% - 12px) 0, 100% 50%, calc(100% - 12px) 100%'}, 0 100%${first ? '' : ', 12px 50%'})`;

function Shape({
  first,
  last,
  tone,
  children,
}: {
  first: boolean;
  last: boolean;
  tone: 'open' | 'set' | 'empty';
  children: ReactNode;
}) {
  const clipPath = arrow(first, last);
  return (
    <span
      className={cn(
        'relative isolate inline-flex min-h-8 items-center gap-[7px] text-body whitespace-nowrap',
        first ? 'pl-[13px]' : 'pl-[23px]',
        last ? 'mr-1 pr-[13px]' : '-mr-[7px] pr-[21px]',
        tone === 'empty' && 'text-muted',
      )}
    >
      <span
        aria-hidden
        className={cn('absolute inset-0 -z-10', tone === 'open' ? 'bg-accent' : 'bg-control')}
        style={{ clipPath }}
      />
      <span
        aria-hidden
        className={cn(
          'absolute inset-[1.5px] -z-10',
          tone === 'set' ? 'bg-surface-raised' : 'bg-background',
        )}
        style={{ clipPath }}
      />
      {children}
    </span>
  );
}

// BlocksInput is the command as a chain of blocks (CMD-015, Design 11.2).
// One field moves with the open block; with all blocks closed it stands
// behind the chain and takes Enter and Backspace.
export function BlocksInput({
  blocks: b,
  onChange,
  onSend,
  commands,
  players,
  stale,
}: {
  blocks: Blocks;
  onChange: (b: Blocks) => void;
  onSend: () => void;
  commands: Command[];
  players: Player[];
  stale: boolean; // the player list is out of date
}) {
  const { t } = useTranslation();
  const field = useRef<HTMLInputElement>(null);
  const [listOpen, setListOpen] = useState(false);
  const [chosen, setChosen] = useState(-1);
  // The field is another one in every block; it takes the focus along. Not
  // in a passive effect: one left from an earlier draw would run after the
  // key, find the old field and use up the request.
  const follow = useRef(false);
  useLayoutEffect(() => {
    if (!follow.current) return;
    follow.current = false;
    const el = field.current;
    el?.focus();
    // What was typed so far may have come along.
    el?.setSelectionRange(el.value.length, el.value.length);
  });

  const list = listOpen
    ? suggestBlock(b, commands, stale ? [] : players).slice(0, MAX_SUGGESTIONS)
    : [];
  const marked = Math.max(chosen, 0);
  const go = (next: Blocks) => {
    follow.current = true;
    setChosen(-1);
    setListOpen(true);
    onChange(next);
  };
  // Whose number a chosen player was: the game may give it to another one.
  const known = useRef<ReadonlyMap<string, string>>(new Map());
  useLayoutEffect(() => {
    const now = checkPlayers(b, known.current, stale ? [] : players);
    known.current = now.known;
    if (now.blocks === b) return;
    follow.current = document.activeElement === field.current;
    onChange(now.blocks);
  });
  const take = (value: string) => {
    const c = b.at === COMMAND ? commands.find((c) => c.path === value) : undefined;
    // A command without catalog entry has no blocks: free text.
    go(c?.description === '' ? { ...emptyBlocks, draft: `${value} ` } : close(b, value, commands));
  };
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const up = e.key === 'ArrowUp';
    const s = list[marked];
    if (s && ((e.key === 'Tab' && !e.shiftKey) || (e.key === 'Enter' && chosen >= 0))) {
      e.preventDefault();
      take(s.value);
    } else if (s && (up || e.key === 'ArrowDown')) {
      e.preventDefault();
      setChosen((chosen + (up ? (chosen < 0 ? 0 : -1) : 1) + list.length) % list.length);
    } else if (s && e.key === 'Escape') {
      setListOpen(false);
    } else if (e.key === 'Backspace' && !b.draft && b.command) {
      e.preventDefault();
      go(back(b));
    } else if (e.key === ' ' && b.at !== null && spaceCloses(b, commands, players)) {
      const next = close(b, b.draft, commands);
      if (next === b && b.draft) return; // no command of the catalog: free text
      e.preventDefault();
      go(next);
    } else if (e.key === 'Tab' && !e.shiftKey && b.draft.trim()) {
      const next = close(b, b.draft, commands);
      if (next === b) return;
      e.preventDefault();
      go(next);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      follow.current = true;
      onSend();
    }
  };

  const params = b.command?.params ?? [];
  // While another command is typed only the first block is there.
  const typing = !b.command || (b.at === COMMAND && b.draft !== '');
  const set = (i: number) => !!b.values[i];
  const inChain = (i: number) => !params[i]?.optional || b.at === i || set(i);
  const last = typing ? COMMAND : params.findLastIndex((_, i) => inChain(i));
  const name = b.at === null || b.at === COMMAND ? t('console.command') : params[b.at]?.name;
  const old = b.at === COMMAND ? b.command?.path : b.at === null ? '' : b.values[b.at];
  const input = (
    <input
      ref={field}
      className={cn(
        'min-w-0 bg-transparent font-mono text-console-input outline-none! placeholder:text-muted',
        b.at === null && 'w-4',
      )}
      style={
        b.at === null
          ? undefined
          : {
              width: `${b.at === COMMAND ? 28 : Math.max(8, b.draft.length + 1, (old ?? '').length + 1)}ch`,
            }
      }
      aria-label={name}
      placeholder={
        b.at === null
          ? undefined
          : old || (b.at === COMMAND ? t('console.typeOrChoose') : undefined)
      }
      autoComplete="off"
      spellCheck={false}
      value={b.draft}
      onChange={(e) => {
        const next = typed(b, e.target.value, commands, players);
        if (next.at !== b.at || next.command !== b.command) return go(next);
        setListOpen(true);
        setChosen(-1);
        onChange(next);
      }}
      onKeyDown={onKey}
      onFocus={() => setListOpen(true)}
      onBlur={() => setListOpen(false)}
    />
  );
  const active = (label: string, i: number) => (
    <span className="relative inline-flex min-w-0">
      {list.length > 0 && (
        <Suggestions
          list={list}
          marked={marked}
          onTake={(s) => take(s.value)}
          wide={b.at === COMMAND}
        />
      )}
      <Shape first={i === COMMAND} last={i === last} tone="open">
        <small className="text-hint text-muted">{label}</small>
        {input}
      </Shape>
    </span>
  );
  const shown = (i: number) => {
    const v = b.values[i] ?? '';
    const p = params[i]?.type === 'player' ? players.find((x) => x.value === v) : undefined;
    return p ? <PlayerName p={p} /> : <ForeignText text={v} />;
  };
  return (
    <div
      role="group"
      aria-label={t('console.input')}
      className="flex min-h-10 min-w-0 flex-1 flex-wrap items-center gap-y-1.5 rounded-md border border-control bg-background px-1.5 py-0.5 focus-within:border-accent"
    >
      {b.at === COMMAND ? (
        active(t('console.command'), COMMAND)
      ) : (
        <button
          type="button"
          title={plainText(b.command?.description ?? '')}
          onClick={() => go(open(b, COMMAND))}
          className="font-mono font-semibold"
        >
          <Shape first last={last === COMMAND} tone="set">
            <ForeignText text={b.command?.path ?? ''} />
          </Shape>
        </button>
      )}
      {!typing &&
        params.map((p, i) => {
          if (b.at === i)
            return (
              <span key={p.name} className="contents">
                {active(p.name, i)}
              </span>
            );
          if (!inChain(i)) return null;
          return (
            <button key={p.name} type="button" onClick={() => go(open(b, i))}>
              <Shape first={false} last={i === last} tone={set(i) ? 'set' : 'empty'}>
                {set(i) ? (
                  <>
                    <small className="text-hint text-muted">{p.name}</small>
                    <span className="font-mono">{shown(i)}</span>
                  </>
                ) : (
                  p.name
                )}
              </Shape>
            </button>
          );
        })}
      {b.at === null && input}
      {!typing &&
        params.map(
          (p, i) =>
            !inChain(i) && (
              <button
                key={p.name}
                type="button"
                // Only in the order of the parameters.
                disabled={i > 0 && !set(i - 1)}
                onClick={() => go(open(b, i))}
                className="min-h-8 rounded-md px-2 text-body text-muted hover:text-text disabled:opacity-60"
              >
                + {p.name}
              </button>
            ),
        )}
      {(b.command || b.draft) && (
        <button
          type="button"
          aria-label={t('console.clearInput')}
          title={t('console.clearInput')}
          onClick={() => go(emptyBlocks)}
          className="ml-auto flex size-7 items-center justify-center rounded-md text-muted hover:bg-surface-raised hover:text-text"
        >
          <X aria-hidden size={16} />
        </button>
      )}
    </div>
  );
}
