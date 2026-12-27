// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Cpu, MemoryStick, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useHidden } from '@/api/session';
import { useMemoryText, useStatusText } from '@/lib/facttext';
import type { Load, LoadValue, ServerFacts, Tone } from '@/lib/status';
import { cn } from '@/lib/utils';

// toneText is the text colour of a tone.
const toneText: Record<Tone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
  muted: 'text-muted',
};

// StatusLine is the status of a server in its tone (FB-15, D-249), on the
// card with since when it holds.
export function StatusLine({ facts }: { facts: ServerFacts }) {
  const text = useStatusText(facts);
  return <p className={cn('text-body', toneText[facts.tone])}>{text}</p>;
}

const line: Record<Tone, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  danger: 'bg-danger',
  muted: 'bg-control',
};

// StatusEdge is the short line in the status colour on the left edge of a
// card or a topology node (UI-029); it covers the frame there.
export function StatusEdge({ tone, node = false }: { tone: Tone; node?: boolean }) {
  return (
    <span
      aria-hidden
      data-edge
      className={cn(
        'pointer-events-none absolute -left-px w-1 rounded-r',
        node ? 'top-1/2 h-9 -translate-y-1/2' : 'top-[17px] h-11',
        line[tone],
      )}
    />
  );
}

// LoadFact is one load value with its icon and, where it has a share, its
// bar; bar and value take the warning colour in a lasting overload (UI-029,
// UI-030). In a card the parts are cells of the grid of LoadLine, so both
// bars are as long; in a node they stand in one line.
function LoadFact({
  icon: Icon,
  label,
  shown,
  load,
  node,
}: {
  icon: LucideIcon;
  label: string;
  shown: string;
  load: LoadValue;
  node: boolean;
}) {
  return (
    <span className={node ? 'flex flex-auto items-center gap-1.5' : 'contents'}>
      <Icon className="size-4 shrink-0 text-muted" aria-hidden />
      <span className="sr-only">{label}</span>
      {load.share !== undefined && (
        <span
          aria-hidden
          data-bar
          className="block h-1.5 min-w-0 flex-1 overflow-hidden rounded-[3px] bg-surface-raised"
        >
          <span
            className={cn('block h-full rounded-[3px]', load.warn ? 'bg-warn' : 'bg-accent')}
            style={{ width: `${load.share}%` }}
          />
        </span>
      )}
      <span
        data-value
        className={cn(
          'text-right font-mono whitespace-nowrap',
          load.warn ? 'text-warn' : 'text-text',
          node ? 'text-hint' : 'col-start-3 text-body',
        )}
      >
        {shown}
      </span>
    </span>
  );
}

// LoadLine is CPU and RAM of a server, a dash where there is no value; no
// line without container data (UI-006). Card and topology node share it
// (FB-22): the card has a row for each, the node one line for both. A value
// the panel hides is left out (UI-032), with both there is no line.
export function LoadLine({ load, node = false }: { load?: Load; node?: boolean }) {
  const { t } = useTranslation();
  const memory = useMemoryText();
  const hidden = useHidden();
  if (!load || (hidden.cpu && hidden.mem)) return null;
  return (
    <div
      className={
        node
          ? 'flex h-5 items-center gap-3'
          : 'grid grid-cols-[1rem_1fr_auto] items-center gap-x-2.5 gap-y-1.5'
      }
    >
      {!hidden.cpu && (
        <LoadFact
          icon={Cpu}
          label={t('card.cpu')}
          load={load.cpu}
          node={node}
          shown={
            load.cpu.value === undefined
              ? t('card.none')
              : t('card.percent', { value: Math.round(load.cpu.value) })
          }
        />
      )}
      {!hidden.mem && (
        <LoadFact
          icon={MemoryStick}
          label={t('card.ram')}
          load={load.ram}
          node={node}
          shown={
            load.ram.value === undefined ? t('card.none') : memory(load.ram.value, load.ram.limit)
          }
        />
      )}
    </div>
  );
}
