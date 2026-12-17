// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

const base =
  'border-b-2 border-transparent px-4 py-2.5 whitespace-nowrap text-muted hover:text-text';
const open = 'border-accent! text-text! font-semibold';
const bar =
  'flex shrink-0 gap-1 overflow-x-auto overflow-y-hidden shadow-[inset_0_-1px_0_var(--color-border)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden';

// tabLook is the look of the tab bar for tabs that are buttons, not links
// (FB-26): bar for the row, tab for each tab, open for the open one.
export const tabLook = { bar, tab: base, open };
