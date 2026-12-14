// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { Link } from '@tanstack/react-router';
import { cn } from '@/lib/utils';

export interface Tab {
  to: string;
  label: string;
  params?: Record<string, string>;
}

const base =
  'border-b-2 border-transparent px-4 py-2.5 whitespace-nowrap text-muted hover:text-text';
const open = 'border-accent! text-text! font-semibold';

// TabBar is the one tab bar of every page with tabs (D-216): its own row
// below the page title with a line underneath, the open tab underlined in
// the accent colour, the others muted. Each tab is a link; current names
// the open tab, else the router tells it. The bar never scrolls up and
// down; with too many tabs it scrolls sideways without a visible
// scrollbar.
export function TabBar({
  label,
  tabs,
  current,
  exact = true,
}: {
  label: string;
  tabs: Tab[];
  current?: string;
  exact?: boolean;
}) {
  return (
    <div
      role="tablist"
      aria-label={label}
      data-scrolls
      className="flex shrink-0 gap-1 overflow-x-auto overflow-y-hidden shadow-[inset_0_-1px_0_var(--color-border)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      {tabs.map((tab) => {
        const selected = current === undefined ? undefined : tab.to === current;
        return (
          <Link
            key={tab.to}
            to={tab.to}
            params={tab.params}
            role="tab"
            activeOptions={{ exact }}
            className={cn(base, selected && open)}
            aria-selected={selected}
            activeProps={
              selected === undefined ? { className: open, 'aria-selected': true } : undefined
            }
            inactiveProps={selected === undefined ? { 'aria-selected': false } : undefined}
          >
            {tab.label}
          </Link>
        );
      })}
    </div>
  );
}
