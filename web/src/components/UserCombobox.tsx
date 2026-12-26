// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { useEffect, useId, useState, type KeyboardEvent } from 'react';
import { useTranslation } from 'react-i18next';
import { api, must } from '@/api/client';
import type { FieldControl } from '@/components/layout/Field';
import { useApiImage } from '@/lib/apiImage';
import { cn } from '@/lib/utils';

export interface Candidate {
  id: string;
  pseudonym: string;
  has_avatar: boolean;
  // The caller could not see the account before: he invites it (F-RC4-1).
  invite?: boolean;
}

// The search starts at this many characters (the contract's minLength)
// and waits this long after the last key.
const minChars = 2;
export const searchDelay = 250;

// UserPicture is the avatar of an account, or its first letter.
export function UserPicture({ c }: { c: Candidate }) {
  const url = useApiImage(c.has_avatar ? `/users/${c.id}/avatar` : null);
  return url ? (
    <img src={url} alt="" className="size-8 shrink-0 rounded-full object-cover" />
  ) : (
    <span
      aria-hidden
      className="flex size-8 shrink-0 items-center justify-center rounded-full bg-surface-raised text-hint font-semibold uppercase"
    >
      {c.pseudonym.slice(0, 1)}
    </span>
  );
}

// UserCombobox is the field "Existing user" (ROLE-016 Rev 3): a combobox
// after ARIA 1.2 over GET /assignment-candidates. Typing filters, the
// arrow keys move, Enter and a click choose, Escape closes. What it lists
// the backend decides.
export function UserCombobox({
  control,
  value,
  onChange,
  zoneIDs,
}: {
  control: FieldControl;
  value: Candidate | null;
  onChange: (c: Candidate | null) => void;
  zoneIDs: string[];
}) {
  const { t } = useTranslation();
  const listId = useId();
  const [text, setText] = useState(value?.pseudonym ?? '');
  const [query, setQuery] = useState('');
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(-1);

  useEffect(() => {
    const q = text.trim();
    const timer = setTimeout(() => setQuery(q.length >= minChars ? q : ''), searchDelay);
    return () => clearTimeout(timer);
  }, [text]);

  const found = useQuery({
    queryKey: ['assignment-candidates', query, zoneIDs],
    queryFn: async () =>
      must(
        await api.GET('/assignment-candidates', {
          params: { query: { q: query, zone_id: zoneIDs.length ? zoneIDs : undefined } },
        }),
      ).items,
    enabled: query !== '',
  });
  const items = query ? (found.data ?? []) : [];
  const expanded = open && query !== '';

  const choose = (c: Candidate) => {
    onChange(c);
    setText(c.pseudonym);
    setOpen(false);
    setActive(-1);
  };

  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        setOpen(true);
        if (items.length) setActive((i) => (i + 1) % items.length);
        break;
      case 'ArrowUp':
        e.preventDefault();
        setOpen(true);
        if (items.length) setActive((i) => (i <= 0 ? items.length - 1 : i - 1));
        break;
      case 'Enter':
        if (expanded && active >= 0 && items[active]) {
          e.preventDefault();
          choose(items[active]);
        }
        break;
      case 'Escape':
        if (expanded) {
          // Closes the list, not the dialog around it.
          e.preventDefault();
          e.stopPropagation();
          setOpen(false);
          setActive(-1);
        }
        break;
    }
  };

  const status = found.isFetching
    ? t('userCombobox.searching')
    : found.isError
      ? t('userCombobox.failed')
      : t('userCombobox.none');

  return (
    // A fragment, so that input and list sit in the Field like any control;
    // the list takes its own room below the input.
    <>
      <input
        {...control}
        type="text"
        role="combobox"
        autoComplete="off"
        aria-autocomplete="list"
        aria-expanded={expanded}
        aria-controls={listId}
        aria-activedescendant={expanded && active >= 0 ? `${listId}-${active}` : undefined}
        placeholder={t('userCombobox.placeholder')}
        className="h-11 w-full rounded-md border border-control bg-surface px-3"
        value={text}
        onChange={(e) => {
          setText(e.target.value);
          setOpen(true);
          setActive(-1);
          if (value) onChange(null);
        }}
        onKeyDown={onKey}
        onBlur={() => setOpen(false)}
      />
      <ul
        id={listId}
        role="listbox"
        aria-label={t('userCombobox.results')}
        hidden={!expanded}
        className="max-h-72 w-full overflow-y-auto rounded-md border border-border bg-surface shadow"
      >
        {items.map((c, i) => (
          <li
            key={c.id}
            id={`${listId}-${i}`}
            role="option"
            aria-selected={i === active}
            className={cn(
              'flex min-h-11 cursor-pointer items-center gap-2 px-3 text-body',
              i === active && 'bg-surface-raised',
            )}
            // mousedown, so that the input keeps the focus until the choice.
            onMouseDown={(e) => {
              e.preventDefault();
              choose(c);
            }}
          >
            <UserPicture c={c} />
            {c.pseudonym}
          </li>
        ))}
        {items.length === 0 && (
          <li role="presentation" className="px-3 py-2 text-body text-muted">
            {status}
          </li>
        )}
      </ul>
    </>
  );
}
