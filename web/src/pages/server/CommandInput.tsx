// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useState, type FormEvent, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { missingSlash, suggest } from '@/lib/console';
import { usePhone } from '@/lib/phone';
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

// CommandInput is the input line of the consoles (CMD-002, CMD-015): free
// input, completion of the commands the backend returned for the caller
// and the own commands on the arrow keys. The completion is a help only;
// the backend decides on every command.
export function CommandInput({
  value,
  onChange,
  walk,
  onWalk,
  paths,
  own,
  busy,
  onSend,
  offline = false,
}: {
  value: string;
  onChange: (text: string) => void;
  walk: number;
  onWalk: (i: number) => void;
  paths: string[];
  own: string[];
  busy: boolean;
  onSend: (command: string) => void;
  // offline says above the input on a phone that RCON is not connected
  // (FB-26).
  offline?: boolean;
}) {
  const { t } = useTranslation();
  const phone = usePhone();
  const [focus, setFocus] = useState(false);
  const suggestions = focus ? suggest(paths, value) : [];
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Tab' && suggestions[0]) {
      e.preventDefault();
      onChange(`${suggestions[0]} `);
    } else if (e.key === 'ArrowUp' && own.length > 0) {
      e.preventDefault();
      const i = Math.min(walk + 1, own.length - 1);
      onWalk(i);
      onChange(own[i] ?? '');
    } else if (e.key === 'ArrowDown' && walk >= 0) {
      e.preventDefault();
      const i = walk - 1;
      onWalk(i);
      onChange(i >= 0 ? (own[i] ?? '') : '');
    }
  };
  const submit = (e: FormEvent) => {
    e.preventDefault();
    const command = value.trim();
    if (!command || busy) return;
    onChange('');
    onWalk(-1);
    onSend(command);
  };
  return (
    <form
      onSubmit={submit}
      className="relative border-t border-border bg-surface p-3 max-md:sticky max-md:bottom-0 max-md:z-10"
    >
      {suggestions.length > 0 && (
        <ul
          aria-label={t('console.suggestions')}
          data-scrolls
          className="absolute bottom-full left-3 mb-1 w-72 max-w-[calc(100%-1.5rem)] rounded-md border border-border bg-surface-raised py-1 max-md:static max-md:mb-2 max-md:flex max-md:w-full max-md:max-w-full max-md:gap-2 max-md:overflow-x-auto max-md:border-0 max-md:bg-transparent max-md:py-0"
        >
          {suggestions.map((s, i) => (
            <li key={s} className="max-md:shrink-0">
              <button
                type="button"
                className={cn(
                  'flex w-full justify-between px-3 py-1.5 text-left font-mono text-body max-md:min-h-11 max-md:items-center max-md:rounded-md max-md:border max-md:border-border max-md:whitespace-nowrap',
                  i === 0 && 'bg-surface',
                )}
                onMouseDown={(e) => {
                  e.preventDefault();
                  onChange(`${s} `);
                }}
              >
                {s}
                {i === 0 && (
                  <span className="text-hint text-muted max-md:hidden">{t('console.tab')}</span>
                )}
              </button>
            </li>
          ))}
        </ul>
      )}
      {phone && offline && (
        <p role="status" className="mb-2 text-body text-danger">
          {t('console.notConnected')}
        </p>
      )}
      <div className="flex gap-2">
        <Input
          className="flex-1 font-mono"
          aria-label={t('console.input')}
          placeholder={phone ? t('console.placeholder') : undefined}
          autoComplete="off"
          spellCheck={false}
          value={value}
          onChange={(e) => {
            onChange(e.target.value);
            onWalk(-1);
          }}
          onKeyDown={onKey}
          onFocus={() => setFocus(true)}
          onBlur={() => setFocus(false)}
        />
        <Button type="submit" disabled={!value.trim() || busy}>
          {t('console.send')}
        </Button>
      </div>
      <SlashHint paths={paths} input={value} />
      <p className="mt-1 text-hint text-muted max-md:hidden">{t('console.hint')}</p>
    </form>
  );
}
