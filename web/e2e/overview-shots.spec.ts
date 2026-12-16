// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { mkdirSync, writeFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { expect, login, rcd, secret, test } from './fixtures';

// The screenshot overview for the review before a release candidate: every
// page each role reaches, in dark and bright, on a desktop and a phone.
// The pages come from the navigation of the role, so a new page is in
// without a change here. Run with OVERVIEW=1 (workflow screenshots.yml);
// the pictures and an index.html land in web/overview-shots.
const dir = 'overview-shots';
const roles = [
  ['admin', 'RCON admin'],
  ['sadmin', 'Server admin'],
  ['mod', 'Moderator'],
  ['sup', 'Supporter'],
] as const;
const devices = [
  ['desktop', 1440, 900],
  ['phone', 390, 844],
] as const;
const themes = [
  ['dark', 'Dark'],
  ['light', 'Bright'],
] as const;

test.skip(!process.env.OVERVIEW, 'only with OVERVIEW=1');
test.describe.configure({ timeout: 600_000 });

const shots: { role: string; page: string; device: string; theme: string; file: string }[] = [];

// pagesOf reads the links of the navigation and of the tabs of Servers,
// My profile and the first server page.
async function pagesOf(page: Page, base: string): Promise<string[]> {
  const hrefs = async () =>
    page.evaluate(() =>
      Array.from(document.querySelectorAll('nav a[href], [role="tablist"] a[href]')).map(
        (a) => new URL((a as HTMLAnchorElement).href).pathname,
      ),
    );
  const found = new Set<string>(await hrefs());
  for (const extra of ['consoles', 'profile']) {
    await page.goto(extra);
    await page.waitForLoadState('networkidle');
    for (const h of await hrefs()) found.add(h);
  }
  await page.goto('consoles');
  await page.waitForLoadState('networkidle');
  const server = page.locator('main a[href*="/consoles/"]').filter({ hasNotText: /^$/ });
  const ids = (
    await server.evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))
  ).filter((h) => /\/consoles\/[0-9a-f-]{36}/.test(h));
  if (ids.length) {
    await page.goto(new URL(ids[0]).pathname);
    await page.waitForLoadState('networkidle');
    for (const h of await hrefs()) found.add(h);
  }
  const prefix = base === '/' ? '/' : `${base}/`;
  return [...found]
    .filter((p) => p.startsWith(prefix))
    .map((p) => p.slice(prefix.length))
    .sort();
}

const slug = (p: string) =>
  p === '' ? 'overview' : p.replace(/[0-9a-f-]{36}/g, 'server').replace(/\//g, '-');

for (const [user, label] of roles) {
  test(`overview ${label}`, async ({ page, state }) => {
    const base = new URL(state.base_url).pathname.replace(/\/$/, '') || '/';
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
    const paths = await pagesOf(page, base);
    expect(paths.length).toBeGreaterThan(1);
    for (const [device, width, height] of devices) {
      for (const path of paths) {
        await page.setViewportSize({ width, height });
        await page.goto(path || './');
        await page.waitForLoadState('networkidle');
        const full = await page.evaluate(() => document.documentElement.scrollHeight);
        await page.setViewportSize({ width, height: Math.max(height, Math.min(full, 6000)) });
        for (const [theme, name] of themes) {
          await page.evaluate((t) => {
            document.documentElement.dataset.theme = t;
            localStorage.setItem('rcd.design', t);
          }, theme);
          // Colours fade over 150 ms after a switch.
          await page.waitForTimeout(300);
          const file = `${user}/${slug(path)}-${device}-${theme}.png`;
          mkdirSync(`${dir}/${user}`, { recursive: true });
          await page.screenshot({ path: `${dir}/${file}` });
          shots.push({ role: label, page: slug(path), device, theme: name, file });
        }
      }
    }
  });
}

// The topology with more than one host (FB-22): a server on the second
// agent of the stack for the time of the pictures, as RCON admin.
test('overview topology with several hosts', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible();
  const headers = { ...rcd, Origin: new URL(state.base_url).origin };
  const outpost = await (
    await page.request.get(`api/v1/servers/${state.servers.outpost}`, { headers: rcd })
  ).json();
  const created = await page.request.post('api/v1/servers', {
    data: {
      name: 'second-host',
      profile_ids: outpost.profile_ids,
      host: outpost.host,
      port: outpost.port,
      password: 'e2e-rcon',
      agent_id: state.legacy_agent_id,
      container_name: 'mc-legacy',
    },
    headers,
  });
  expect(created.status()).toBe(201);
  const id = (await created.json()).id as string;
  try {
    for (const [device, width, height] of devices) {
      await page.setViewportSize({ width, height });
      await page.goto('consoles/topology');
      await expect(page.locator('li[data-status]').first()).toBeVisible();
      await page.waitForLoadState('networkidle');
      for (const [theme, name] of themes) {
        await page.evaluate((t) => {
          document.documentElement.dataset.theme = t;
          localStorage.setItem('rcd.design', t);
        }, theme);
        await page.waitForTimeout(300);
        const file = `admin/consoles-topology-hosts-${device}-${theme}.png`;
        mkdirSync(`${dir}/admin`, { recursive: true });
        await page.screenshot({ path: `${dir}/${file}`, fullPage: true });
        shots.push({
          role: 'RCON admin',
          page: 'consoles-topology-hosts',
          device,
          theme: name,
          file,
        });
      }
    }
  } finally {
    await page.request.delete(`api/v1/servers/${id}`, { headers });
  }
});

test.afterAll(() => {
  if (!shots.length) return;
  const rows = shots
    .map(
      (s) =>
        `<figure><a href="${s.file}"><img loading="lazy" src="${s.file}" alt=""></a>` +
        `<figcaption>${s.role} · ${s.page} · ${s.device} · ${s.theme}</figcaption></figure>`,
    )
    .join('\n');
  writeFileSync(
    `${dir}/index.html`,
    `<!doctype html><meta charset="utf-8"><title>Screenshot overview</title>
<style>body{font:14px sans-serif;margin:16px}main{display:grid;grid-template-columns:repeat(auto-fill,minmax(280px,1fr));gap:16px}
img{width:100%;height:220px;object-fit:cover;object-position:top;border:1px solid #888}figure{margin:0}</style>
<h1>Screenshot overview (${shots.length})</h1><main>${rows}</main>`,
  );
});
