// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useLayoutEffect, useRef } from 'react';

// useFillHeight gives an element the height from its place on the page to
// the lower edge of the window, less the padding of the page, at least min
// (Design 11.1). What stands above it may grow or go at any time, so it
// follows the sizes of everything around it, and the part of the window
// the keyboard of a phone leaves.
export function useFillHeight<T extends HTMLElement>(min: number) {
  const ref = useRef<T>(null);
  useLayoutEffect(() => {
    const el = ref.current;
    const main = el?.closest('main');
    if (!el || !main || typeof ResizeObserver === 'undefined') return;
    const view = window.visualViewport;
    const fit = () => {
      const top = el.getBoundingClientRect().top + window.scrollY;
      const below = parseFloat(getComputedStyle(main).paddingBottom) || 0;
      el.style.height = `${Math.max(min, Math.floor((view?.height ?? window.innerHeight) - top - below))}px`;
    };
    fit();
    const seen = new ResizeObserver(fit);
    seen.observe(main);
    for (let e: HTMLElement | null = el; e && e !== main; e = e.parentElement) {
      for (const near of e.parentElement?.children ?? []) if (near !== el) seen.observe(near);
    }
    window.addEventListener('resize', fit);
    view?.addEventListener('resize', fit);
    return () => {
      seen.disconnect();
      window.removeEventListener('resize', fit);
      view?.removeEventListener('resize', fit);
      el.style.height = '';
    };
  }, [min]);
  return ref;
}
