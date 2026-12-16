// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link, type LinkProps } from '@tanstack/react-router';
import { ChevronRight } from 'lucide-react';
import type { ReactNode } from 'react';

export interface LinkListItem {
  key: string;
  to: LinkProps['to'];
  params?: LinkProps['params'];
  hash?: string;
  children: ReactNode;
}

// LinkList is a list of targets (FB-24): the whole row is the link, a
// chevron on the right; reached by the keyboard with a visible focus, and
// lit on hover. It replaces "Open …" links beside an entry.
export function LinkList({ label, items }: { label: string; items: LinkListItem[] }) {
  return (
    <ul aria-label={label} className="divide-y divide-border border-t border-border">
      {items.map((i) => (
        <li key={i.key}>
          <Link
            to={i.to}
            params={i.params}
            hash={i.hash}
            className="-mx-2 flex min-h-11 items-center gap-3 rounded-md px-2 py-2.5 text-body hover:bg-surface-raised focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
          >
            <span className="min-w-0 flex-1">{i.children}</span>
            <ChevronRight data-chevron aria-hidden className="size-4 shrink-0 text-muted" />
          </Link>
        </li>
      ))}
    </ul>
  );
}
