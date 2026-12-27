// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Cpu, MemoryStick, type LucideIcon } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useMemoryText, useStatusText } from '@/lib/facttext';
import type { ServerFacts, Tone } from '@/lib/status';
import { cn } from '@/lib/utils';

const text: Record<Tone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  danger: 'text-danger',
  muted: 'text-muted',
};

// StatusLine is the status of a server in its tone, with since when it
// holds where known (FB-15, D-249); card and topology node share it (FB-22).
// With title the full line stays readable where it is cut (FB-13).
export function StatusLine({
  facts,
  className,
  id,
  title,
}: {
  facts: ServerFacts;
  className?: string;
  id?: string;
  title?: boolean;
}) {
  const line = useStatusText(facts);
  return (
    <p
      id={id}
      title={title ? line : undefined}
      className={cn('text-body', text[facts.tone], className)}
    >
      {line}
    </p>
  );
}

// LoadFact is one load value with its icon (FB-15); value and icon take
// the warning colour in a lasting overload (UI-030).
function LoadFact({
  icon: Icon,
  label,
  shown,
  warn,
}: {
  icon: LucideIcon;
  label: string;
  shown: string;
  warn: boolean;
}) {
  return (
    <span className={cn('flex items-center gap-1.5', warn && 'text-warn')}>
      <Icon className={cn('size-4 shrink-0', !warn && 'text-muted')} aria-hidden />
      <span className="sr-only">{label}</span>
      <span className="font-mono">{shown}</span>
    </span>
  );
}

// LoadLine is CPU and RAM of a server, a dash where there is no value; no
// line without container data (UI-006). Card and topology node share it
// (FB-22).
export function LoadLine({ facts, className }: { facts: ServerFacts; className?: string }) {
  const { t } = useTranslation();
  const memory = useMemoryText();
  const load = facts.load;
  if (!load) return null;
  return (
    <div className={cn('flex flex-wrap gap-x-4 gap-y-1 text-body', className)}>
      <LoadFact
        icon={Cpu}
        label={t('card.cpu')}
        warn={load.cpu.warn}
        shown={
          load.cpu.value === undefined
            ? t('card.none')
            : t('card.percent', { value: Math.round(load.cpu.value) })
        }
      />
      <LoadFact
        icon={MemoryStick}
        label={t('card.ram')}
        warn={load.ram.warn}
        shown={
          load.ram.value === undefined ? t('card.none') : memory(load.ram.value, load.ram.limit)
        }
      />
    </div>
  );
}
