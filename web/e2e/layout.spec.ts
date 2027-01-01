// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { mkdirSync, writeFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { expect, secret, test, type StackState } from './fixtures';
import { compare, measure, PSEUDO, speak, spoken, texts } from './layout';
import { pages, serverTabs } from './pages';

// NFR-023: every page and dialog in every language there is and in the
// pseudo language, on a desktop and a phone, against English. A new
// language file is in the check without a change. Level 3 turns the run
// red; level 2 is a list, printed and written to test-results/layout.

type Case = { lng: string; view: string; page: string; level: 2 | 3; what: string };
const others = Object.keys(texts).filter((l) => l !== 'en');
const dir = 'test-results/layout';

class Run {
  cases: Case[] = [];
  ms: Record<string, number> = {};
  constructor(readonly view: string) {}

  // look checks what is open now in all languages and ends in English.
  async look(page: Page, name: string) {
    await page.waitForLoadState('networkidle').catch(() => undefined);
    // Without its session every page would be the sign-in, and pass.
    expect(page.url().endsWith('/login'), `${name}: signed in`).toBe(name === 'login');
    const one = async (lng: string) => {
      const start = Date.now();
      // The session tells the page its language when it is read again; the
      // measure counts only if the page still speaks the one asked for.
      for (let i = 0; ; i++) {
        await speak(page, lng);
        const m = await measure(page);
        if ((await spoken(page)) === lng) {
          this.ms[lng] = (this.ms[lng] ?? 0) + Date.now() - start;
          return m;
        }
        if (i === 4) throw new Error(`${name}: the page does not stay in ${lng}`);
      }
    };
    const add = (lng: string, level: 2 | 3, list: string[]) => {
      for (const what of list) this.cases.push({ lng, view: this.view, page: name, level, what });
    };
    const en = await one('en');
    add('en', 3, en.faults);
    for (const lng of others) {
      const m = await one(lng);
      add(lng, 3, m.faults);
      add(lng, 2, compare(en.items, m.items));
    }
    await speak(page, 'en');
  }

  end(user: string) {
    mkdirSync(dir, { recursive: true });
    const { cases, ms } = this;
    writeFileSync(`${dir}/${this.view}-${user}.json`, JSON.stringify({ cases, ms }, null, 1));
    for (const lng of Object.keys(texts)) {
      const n = (level: number) => cases.filter((c) => c.lng === lng && c.level === level).length;
      console.log(
        `layout ${this.view} ${user} ${lng}: level 2 ${n(2)}, level 3 ${n(3)}, ${ms[lng] ?? 0} ms`,
      );
    }
    // The list of level 2 stands in the log of a green run too (D-353).
    for (const c of cases.filter((c) => c.level === 2))
      console.log(`level 2: ${c.lng} ${c.view} ${user} ${c.page}: ${c.what}`);
    const faults = cases.filter((c) => c.level === 3);
    expect(faults.map((c) => `${c.lng} ${c.view} ${c.page}: ${c.what}`)).toEqual([]);
  }
}

async function signIn(page: Page, state: StackState, user: string) {
  await page.goto('login');
  await speak(page, 'en');
  await page.getByLabel('Username').fill(user);
  await page.getByLabel(/^Password\*?$/).fill(secret(state, user));
  await page.getByRole('button', { name: 'Sign in' }).click();
  // A page.goto before the answer would lose the session.
  await expect(
    page
      .getByRole('navigation')
      .or(page.getByRole('button', { name: /Menu⟧?$/ }))
      .first(),
  ).toBeVisible();
}

async function open(page: Page, path: string) {
  await page.goto(path || './');
  await page.waitForLoadState('networkidle').catch(() => undefined);
  await speak(page, 'en');
}

const views = { desktop: { width: 1280, height: 800 }, phone: { width: 390, height: 844 } };

for (const [view, size] of Object.entries(views)) {
  test.describe(view, () => {
    test.use({ viewport: size, actionTimeout: 10_000 });

    test(`pages without a session (NFR-023, ${view})`, async ({ page, state }) => {
      const run = new Run(view);
      for (const path of ['login', 'recover', 'confirm-email', `invite#${state.expired_invite}`]) {
        await open(page, path);
        await run.look(page, path.split('#')[0] ?? path);
      }
      run.end('nobody');
    });

    for (const [user, paths] of Object.entries(pages))
      test(`the pages of ${user} (NFR-023, ${view})`, async ({ page, state }) => {
        test.setTimeout(300_000);
        const run = new Run(view);
        await signIn(page, state, user);
        const server = state.servers.survival ?? state.server_id;
        const more = ['profile', 'profile/assignments', 'messages', 'profiles'];
        if (user === 'admin') more.push('admin/system-log');
        const all = [...new Set([...paths, ...more])];
        for (const path of [
          ...all,
          ...serverTabs.map((t) => `consoles/${server}${t || '/overview'}`),
        ]) {
          await open(page, path);
          await run.look(page, path.replace(server, '<server>') || 'overview');
        }
        run.end(user);
      });

    test(`settings, dialogs and menus (NFR-023, ${view})`, async ({ page, state }) => {
      test.setTimeout(300_000);
      const run = new Run(view);
      await signIn(page, state, 'admin');
      const button = (name: string | RegExp) => page.getByRole('button', { name }).first();
      const dialog = () => expect(page.getByRole('dialog').last()).toBeVisible();

      // The settings are on the desktop only (UI-012).
      if (view === 'desktop') await open(page, 'admin/settings');
      const details = () =>
        page.evaluate(() => {
          for (const d of Array.from(document.querySelectorAll('details'))) d.open = true;
        });
      const groups = page.getByRole('navigation', { name: 'Settings groups' }).getByRole('button');
      const count = await groups.count();
      expect(count > 0).toBe(view === 'desktop');
      for (let i = 0; i < count; i++) {
        await groups.nth(i).click();
        await details();
        await run.look(page, `settings group ${i}`);
      }

      const server = `consoles/${state.servers.survival ?? state.server_id}/overview`;
      await open(page, server);
      if (view === 'phone') {
        await button('Server actions').click();
        await expect(page.getByRole('menu')).toBeVisible();
        await run.look(page, 'server actions');
        await page.keyboard.press('Escape');
        await button('Menu').click();
        await dialog();
        await run.look(page, 'menu');
        const lines = server.replace('overview', 'console');
        await open(page, lines);
        await button('Filter').click();
        await expect(page.getByRole('group', { name: 'Tracks' })).toBeVisible();
        await run.look(page, 'console filter');
        for (const name of ['Several servers', 'Templates']) {
          await open(page, lines);
          await button(/^More: /).click();
          await page.getByRole('menuitem', { name }).click();
          await dialog();
          await run.look(page, `console: ${name}`);
        }
      } else {
        const outpost = `consoles/${state.servers.outpost}/overview`; // without agent
        for (const [path, name] of [
          [server, 'Stop'],
          [server, 'Restart'],
          [outpost, 'Restart over RCON'],
        ] as const) {
          await open(page, path);
          await page
            .getByRole('group', { name: 'Server actions' })
            .getByRole('button', { name, exact: true })
            .click();
          await dialog();
          await run.look(page, `dialog ${name}`);
        }
        await open(page, server.replace('overview', 'console'));
        await button('Command palette').click();
        await dialog();
        await run.look(page, 'command palette');
        const more: [string, string | RegExp][] = [
          ['admin/agents', 'Pair an agent'],
          ['admin/servers', 'New server'],
          [server.replace('overview', 'console'), 'Several servers'],
          [server.replace('overview', 'console'), 'Templates'],
          ['messages', 'New message'],
        ];
        for (const [path, name] of more) {
          await open(page, path);
          await button(name).click();
          await run.look(page, `${path}: ${String(name)}`);
        }
        // Backups with a row, a selection and its question (NFR-022).
        await open(page, 'admin/backups');
        await button('Back up now').click();
        await page.getByRole('checkbox', { name: 'Select all' }).check();
        await run.look(page, 'backups: selection');
        await page
          .getByRole('toolbar', { name: 'Mass actions' })
          .getByRole('button', { name: 'Delete' })
          .click();
        await dialog();
        await run.look(page, 'backups: delete several');
      }
      await open(page, 'admin/users');
      await button(/^Invite/).click();
      await dialog();
      await run.look(page, 'invite dialog');
      await open(page, 'admin/zones');
      await page.getByRole('tab', { name: 'Zones by area' }).click();
      await run.look(page, 'zones by area');
      await button('New zone').click();
      await dialog();
      await run.look(page, 'new zone');
      await page.goto('no-such-page');
      await run.look(page, 'not found');
      run.end('dialogs');
    });
  });
}

// Each kind of fault is found, so that a green run says something.
test('the check finds a fault of every kind (NFR-023)', async ({ page }) => {
  await open(page, 'login');
  const clean = await measure(page);
  expect(clean.faults).toEqual([]);
  await page.evaluate(() => {
    document.body.insertAdjacentHTML(
      'beforeend',
      `<div id="bad">
        <p id="cut">A long own text that is cut</p>
        <div id="narrow"><button class="inline-flex" id="out">Runs out of it</button></div>
        <p id="one">First text</p><p id="two">Second text</p>
        <select id="sel"><option>A long option that is cut</option></select>
        <p id="data"><bdi>A long name of a server that is cut</bdi></p>
        <div data-page-description>One <a id="shifted">line</a></div>
        <div data-page-description>Two<br>lines</div>
      </div>`,
    );
    const set = (id: string, css: string) => {
      const e = document.getElementById(id);
      if (e) e.style.cssText = css;
    };
    const line = 'white-space:nowrap;width:60px;';
    set('cut', `${line}overflow:hidden;text-overflow:ellipsis`);
    set('data', `${line}overflow:hidden;text-overflow:ellipsis`);
    set('out', `${line}padding:0;justify-content:flex-start`);
    set('two', 'margin-top:-20px');
    set('sel', 'width:60px');
    set('shifted', 'position:relative;top:1px');
  });
  const found = (await measure(page)).faults.join('\n');
  expect(found).toContain('cut: A long own text');
  expect(found).toContain('outside its element: Runs out of it');
  expect(found).toContain('overlap: First text | Second text');
  expect(found).toContain('cut in its field: A long option');
  expect(found).not.toContain('A long name of a server');
  // Parts of one line that stand a pixel apart are no second line.
  expect(found).toContain('description on 2 lines: Twolines');
  expect(found).not.toContain('One line');
});

test('level 2 is a list and no fault (D-353)', () => {
  const item = { kind: 'button', label: 'Save', lines: 1, height: 36, row: 1 };
  expect(compare([item], [item])).toEqual([]);
  expect(compare([item], [{ ...item, label: 'Speichern', lines: 2, height: 56, row: 0 }])).toEqual([
    'button "Save" / "Speichern": 1 to 2 lines, 36 to 56 px high, in another row',
  ]);
  const card = { ...item, kind: 'card' };
  expect(compare([card], [{ ...card, height: 900 }])).toEqual([]);
  expect(compare([card], [{ ...card, row: 0 }])).toHaveLength(1);
  expect(others).toContain(PSEUDO);
});
