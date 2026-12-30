// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, rcd, secret, test } from './fixtures';
import { pagesOf } from './pages';

// Every page of the screenshot overview at 390 px (FB-26): nothing is cut
// off or stands out of the window, the page does not scroll sideways,
// and the buttons of a group line up row by row. Only a row of tabs
// (FB-14) and the picture of the topology (UI-012) may scroll sideways.

type Report = {
  scroll: number;
  width: number;
  outside: string[];
  cut: string[];
  small: string[];
  groups: string[];
  narrow: string[];
  broken: string[];
  empty: string[];
};

// inspect measures the page in the browser.
const inspect = (page: Page): Promise<Report> =>
  page.evaluate(() => {
    const tabs = '[role=tablist][data-scrolls], [data-scrolls]:has(> [data-testid=picture])';
    const label = (e: Element) =>
      `${e.tagName} "${(e.getAttribute('aria-label') ?? e.textContent ?? '').trim().slice(0, 40)}"`;
    const shown = (e: Element) => {
      const r = e.getBoundingClientRect();
      if (r.width <= 1 || r.height <= 1) return false;
      const css = getComputedStyle(e);
      return css.visibility !== 'hidden' && css.opacity !== '0';
    };
    const outside: string[] = [];
    const cut: string[] = [];
    for (const e of Array.from(document.querySelectorAll('body *'))) {
      if (!shown(e) || e.closest(tabs) || e.matches('option')) continue;
      // What a parent clips is not shown; the parent is checked itself.
      let left = e.getBoundingClientRect().left;
      let right = e.getBoundingClientRect().right;
      for (let p = e.parentElement; p; p = p.parentElement) {
        if (getComputedStyle(p).overflowX === 'visible') continue;
        const r = p.getBoundingClientRect();
        left = Math.max(left, r.left);
        right = Math.min(right, r.right);
      }
      if (right > left && (left < -1 || right > window.innerWidth + 1))
        outside.push(`${label(e)} ${Math.round(left)}..${Math.round(right)}`);
      if (e.matches('input,select,textarea')) continue;
      const css = getComputedStyle(e);
      const clips = css.textOverflow === 'ellipsis' || css.overflowX !== 'visible';
      if (clips && e.scrollWidth > e.clientWidth + 1)
        cut.push(`${label(e)} ${e.scrollWidth}>${e.clientWidth}`);
    }
    const controls = 'a,button,input,select,textarea,summary,[role=menuitem]';
    const small: string[] = [];
    for (const e of Array.from(document.querySelectorAll(controls))) {
      if (!shown(e) || e.matches(':disabled,[aria-disabled=true],input[type=hidden]')) continue;
      // A box in a label is tapped by its label.
      const r = (e.matches('input') ? (e.closest('label') ?? e) : e).getBoundingClientRect();
      if (r.width < 44 || r.height < 44)
        small.push(`${label(e)} ${Math.round(r.width)}x${Math.round(r.height)}`);
    }
    // A group is a wrapping row or a grid of two or more children that are
    // all buttons, fields or wrappers of buttons only; a row that mixes
    // text and buttons, as the head of a console block, is none.
    const button = 'button:not([role=tab]):not([role=switch]), a.inline-flex.justify-center';
    const groups: string[] = [];
    for (const p of Array.from(document.querySelectorAll('body *'))) {
      const css = getComputedStyle(p);
      const wraps = css.display.endsWith('flex') && css.flexWrap === 'wrap';
      if (!(wraps || css.display.endsWith('grid')) || !shown(p)) continue;
      const items = Array.from(p.children).filter(shown);
      const wrapper = (c: Element) => {
        const inner = Array.from(c.children).filter(shown);
        return inner.length > 0 && inner.every((x) => x.matches(button));
      };
      const item = (c: Element) =>
        c.matches(button) || c.matches('input,select,textarea') || wrapper(c);
      if (
        items.length < 2 ||
        !items.every(item) ||
        !items.some((c) => !c.matches('input,select,textarea'))
      )
        continue;
      const boxes = items.map((c) => c.getBoundingClientRect());
      const rows: DOMRect[][] = [];
      for (const b of [...boxes].sort((x, y) => x.top - y.top || x.left - y.left)) {
        const row = rows.find((r) => r[0] && b.top < r[0].bottom && r[0].top < b.bottom);
        if (row) row.push(b);
        else rows.push([b]);
      }
      const name = label(p);
      for (const row of rows)
        if (row.some((b) => Math.abs(b.top - (row[0]?.top ?? 0)) > 1))
          groups.push(`${name}: buttons of a row at different heights`);
      if (rows.length < 2) continue;
      const lefts = rows.map((r) => Math.min(...r.map((b) => b.left)));
      const rights = rows.map((r) => Math.max(...r.map((b) => b.right)));
      const same = (xs: number[]) => Math.max(...xs) - Math.min(...xs) <= 1;
      if (!same(lefts) && !same(rights)) groups.push(`${name}: rows aligned differently`);
    }
    // Fields take the full width: a select narrower than the main column
    // stands beside others instead.
    const narrow: string[] = [];
    const main = document.querySelector('main');
    const css = main ? getComputedStyle(main) : null;
    const inner =
      main && css
        ? main.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight)
        : 0;
    for (const e of Array.from(document.querySelectorAll('main select')))
      if (shown(e) && e.getBoundingClientRect().width < 0.85 * inner)
        narrow.push(`${label(e)} ${Math.round(e.getBoundingClientRect().width)}`);
    // A short word, as a name, is never split over two lines.
    const broken: string[] = [];
    for (const e of Array.from(document.querySelectorAll('main *'))) {
      const text = e.childElementCount === 0 ? (e.textContent ?? '').trim() : '';
      if (!text || /\s/.test(text) || text.length > 24 || !shown(e)) continue;
      const range = document.createRange();
      range.selectNodeContents(e);
      const lines = new Set(Array.from(range.getClientRects()).map((r) => Math.round(r.top)));
      if (lines.size > 1) broken.push(label(e));
    }
    // A value that is missing reads "–", not an empty space.
    const empty = Array.from(document.querySelectorAll('main dd'))
      .filter((e) => shown(e.closest('dl') ?? e) && (e.textContent ?? '').trim() === '')
      .map((e) => label(e.previousElementSibling ?? e));
    const d = document.documentElement;
    return {
      scroll: d.scrollWidth,
      width: d.clientWidth,
      outside,
      cut,
      small,
      groups,
      narrow,
      broken,
      empty,
    };
  });

async function check(page: Page, path: string) {
  await page.waitForLoadState('networkidle');
  const r = await inspect(page);
  expect.soft(r.scroll, `${path}: sideways scrolling`).toBeLessThanOrEqual(r.width);
  expect.soft(r.outside, `${path}: outside the window`).toEqual([]);
  expect.soft(r.cut, `${path}: cut off`).toEqual([]);
  expect.soft(r.small, `${path}: tap targets below 44 px`).toEqual([]);
  expect.soft(r.groups, `${path}: button groups`).toEqual([]);
  expect.soft(r.narrow, `${path}: fields narrower than the page`).toEqual([]);
  expect.soft(r.broken, `${path}: words split over lines`).toEqual([]);
  expect.soft(r.empty, `${path}: empty values`).toEqual([]);
}

test('the check finds groups whose buttons do not line up', async ({ page }) => {
  await page.goto('login');
  await page.evaluate(() => {
    const group = document.createElement('div');
    group.style.cssText = 'display:flex;flex-wrap:wrap;justify-content:center;width:300px';
    for (const w of [200, 200, 80]) {
      const b = document.createElement('button');
      b.style.cssText = `width:${w}px;height:44px`;
      b.textContent = 'b';
      group.append(b);
    }
    document.body.append(group);
  });
  expect((await inspect(page)).groups).toHaveLength(1);
});

for (const user of ['admin', 'sadmin', 'mod', 'sup']) {
  test(`every page of ${user} fits a phone (FB-26)`, async ({ page, state }) => {
    test.setTimeout(240_000);
    const base = new URL(state.base_url).pathname.replace(/\/$/, '') || '/';
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    const paths = await pagesOf(page, base);
    await page.setViewportSize({ width: 390, height: 844 });
    for (const path of paths) {
      await page.goto(path || './');
      await check(page, path || 'overview');
    }
  });
}

test('a message with long names shows its whole title on a phone (FB-26)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
  // The names of a user and of a zone may each have up to 64 characters.
  const text = `${'moderator '.repeat(4)}left the zone ${'survival '.repeat(4)}as moderator.`;
  const headers = { ...rcd, Origin: new URL(state.base_url).origin };
  const users = await page.request.get('api/v1/users?q=mod2', { headers });
  const { items } = (await users.json()) as { items: { id: string; pseudonym: string }[] };
  const to = items.find((u) => u.pseudonym === 'mod2')?.id;
  const made = await page.request.post('api/v1/messages', {
    headers,
    data: { text, audience: 'users', user_ids: [to] },
  });
  expect(made.status(), await made.text()).toBe(201);
  const { id } = (await made.json()) as { id: string };
  try {
    await page.goto('messages');
    await expect(page.getByTestId('message').filter({ hasText: 'as moderator.' })).toBeVisible();
    await check(page, 'messages');
  } finally {
    await page.request.delete(`api/v1/messages/${id}`, { headers });
  }
});

test('the topology moves and zooms on a phone, the page does not (UI-012)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await page.goto('consoles');
  await page.getByRole('tab', { name: 'Topology' }).tap();
  await expect(page).toHaveURL(/\/consoles\/topology$/);
  const picture = page.getByTestId('picture');
  await expect(picture).toBeVisible();
  const width = async () => (await picture.boundingBox())?.width ?? 0;
  const before = await width();
  await page.getByRole('button', { name: 'Zoom in' }).tap();
  await expect.poll(width).toBeGreaterThan(before);
  await page.getByRole('button', { name: 'Zoom in' }).tap();
  // Larger than the window: it moves inside its frame, the page stands.
  const moved = await picture.evaluate((e) => {
    const frame = e.parentElement as HTMLElement;
    frame.scrollLeft = 50;
    const d = document.documentElement;
    return { frame: frame.scrollLeft, page: d.scrollWidth - d.clientWidth };
  });
  expect(moved).toEqual({ frame: 50, page: 0 });
  await page.getByRole('link', { name: 'survival' }).tap();
  await expect(page).toHaveURL(new RegExp(`/consoles/${state.servers.survival}`));
});

test('the tracks of the console stand in two columns behind the filter button on a phone (FB-26)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await page.goto(`consoles/${state.servers.survival}/console`);
  await page.getByRole('button', { name: 'Filter', exact: true }).tap();
  const tracks = page.getByRole('group', { name: 'Tracks' }).getByRole('button');
  // The protocol of this server has no server messages.
  await expect(tracks).toHaveText(['Own commands', "Others' commands", 'Logs']);
  const boxes = await tracks.evaluateAll((bs) =>
    bs.map((b) => {
      const { left, right, top } = b.getBoundingClientRect();
      return { left: Math.round(left), right: Math.round(right), top: Math.round(top) };
    }),
  );
  const [own, others, logs] = boxes;
  if (!own || !others || !logs) throw new Error('three tracks');
  // Row by row: two on the first line, the third below the first one.
  expect(new Set(boxes.map((b) => b.left)).size).toBe(2);
  expect(others.top).toBe(own.top);
  expect(others.left).toBeGreaterThanOrEqual(own.right);
  expect(logs.left).toBe(own.left);
  expect(logs.top).toBeGreaterThan(own.top);
  const width = await page.evaluate(() => window.innerWidth);
  for (const b of boxes) {
    expect(b.left).toBeGreaterThanOrEqual(0);
    expect(b.right).toBeLessThanOrEqual(width);
  }
});
