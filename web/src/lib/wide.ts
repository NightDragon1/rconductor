// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSyncExternalStore } from 'react';

// From Tailwind's lg: the width where lists become dense tables and pages
// with a list show the details beside it.
export const wideQuery = '(min-width: 64rem)';

const media = () => (typeof window.matchMedia === 'function' ? window.matchMedia(wideQuery) : null);

function subscribe(onChange: () => void) {
  const m = media();
  m?.addEventListener('change', onChange);
  return () => m?.removeEventListener('change', onChange);
}

// useWide tells whether the page has room for the dense layout. It only
// decides what is shown.
export function useWide(): boolean {
  return useSyncExternalStore(subscribe, () => media()?.matches ?? false);
}
