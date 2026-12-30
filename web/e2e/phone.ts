// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, type StackState } from './fixtures';

// What every test of the phone view needs (UI-012, Design 6.6).

export async function enter(page: Page, state: StackState, user: string) {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
}

// measure looks at the whole page: sideways scrolling, controls below
// 44 px, controls outside the window and text that is cut off. Rows of
// tabs and chips that scroll on purpose say so with data-scrolls.
export const measure = (page: Page) =>
  page.evaluate(() => {
    const small: string[] = [];
    const outside: string[] = [];
    const controls = 'a,button,input,select,textarea,summary,[role=menuitem]';
    for (const e of Array.from(document.querySelectorAll(controls))) {
      const box = e.getBoundingClientRect();
      const hidden = box.width === 0 || box.height === 0;
      const off = e.matches(':disabled') || e.getAttribute('aria-disabled') === 'true';
      if (hidden || off || e.matches('input[type=hidden]')) continue;
      if (!e.closest('[data-scrolls]') && (box.left < 0 || box.right > window.innerWidth)) {
        const name = e.getAttribute('aria-label') ?? e.textContent ?? '';
        outside.push(`${e.tagName} ${Math.round(box.left)}..${Math.round(box.right)} ${name}`);
      }
      if (box.width < 44 || box.height < 44) {
        const name = e.getAttribute('aria-label') ?? e.textContent ?? '';
        small.push(
          `${e.tagName} ${Math.round(box.width)}x${Math.round(box.height)} ${name.slice(0, 30)}`,
        );
      }
    }
    const cut: string[] = [];
    for (const e of Array.from(document.querySelectorAll('body *'))) {
      // Screen reader text is 1 px wide; form controls scroll by themselves.
      if (e.clientWidth <= 1 || e.matches('input,select,textarea,option')) continue;
      if (e.closest('[data-scrolls]')) continue;
      // A line cut on purpose keeps its full text in the title (FB-13).
      if (e.hasAttribute('title')) continue;
      const css = getComputedStyle(e);
      const clips = css.textOverflow === 'ellipsis' || css.overflowX !== 'visible';
      if (clips && e.scrollWidth > e.clientWidth + 1) {
        cut.push(`${e.tagName} ${e.scrollWidth}>${e.clientWidth} ${e.textContent?.slice(0, 40)}`);
      }
    }
    const d = document.documentElement;
    return { scroll: d.scrollWidth, width: d.clientWidth, small, outside, cut };
  });

export async function fits(page: Page) {
  await page.waitForLoadState('networkidle');
  const r = await measure(page);
  expect(r.scroll, 'sideways scrolling').toBeLessThanOrEqual(r.width);
  expect(r.small, 'tap targets below 44 px').toEqual([]);
  expect(r.outside, 'controls outside the window').toEqual([]);
  expect(r.cut, 'text cut off').toEqual([]);
}
