// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import type { components } from '../src/api/schema';
import { expect, login, secret, test } from './fixtures';

// UI-029, UI-030: every row of the table of colors and sizes, as the browser
// computes it, in both designs. The expected values stand here as the design
// names them, not as index.css has them. The table goes to the console and,
// as JSON, to the report.

type Server = components['schemas']['Server'];

interface Row {
  element: string;
  property: string;
  want: string;
  got: string;
}

const colors = {
  dark: {
    background: '#14181f',
    surface: '#1c212a',
    border: '#333a48',
    ok: '#4ade80',
    warn: '#fb923c',
    danger: '#f87171',
    control: '#767e8c',
    muted: '#9aa1ae',
    raised: '#252b36',
    accent: '#7fa89c',
    text: '#e8eaef',
    frame: '#7fa89c',
  },
  light: {
    background: '#f6f7f9',
    surface: '#ffffff',
    border: '#d5d9e0',
    ok: '#147a3a',
    warn: '#a94d08',
    danger: '#b91c1c',
    control: '#7b8494',
    muted: '#4d5563',
    raised: '#eef0f4',
    accent: '#365f55',
    text: '#15181e',
    frame: '#365f55',
  },
};
const gradient = 'linear-gradient(90deg, #8b5cf6, #22d3ee)';

const gb = 2 ** 30;
type Container = NonNullable<NonNullable<Server['runtime']>['container']>;
type State = NonNullable<NonNullable<Server['runtime']>['state']>;

// Each server of the stack on host-1 shows one state of the table; the rest
// of its data stays as the panel sent it.
const states: Record<string, { state?: State; container: Partial<Container> }> = {
  arena: {
    state: 'running',
    container: { cpu_load: 95, cpu_overloaded: true, mem_bytes: 5 * gb, mem_limit: 8 * gb },
  },
  creative: { state: 'running', container: { health: 'starting', cpu_load: 20 } },
  hostile: { state: 'rcon_error', container: { cpu_load: 3 } },
  lobby: { state: 'stopped', container: { state: 'exited' } },
  // Without a state from the panel and without its agent: unknown.
  survival: { container: { state: 'unknown', stale: true } },
};

async function fixed(page: Page) {
  // No live event replaces the states.
  await page.routeWebSocket(/\/api\/v1\/ws$/, () => undefined);
  await page.route('**/api/v1/servers', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as { items: Server[] };
    for (const s of body.items) {
      const want = states[s.name];
      const c = s.runtime?.container;
      if (!want || !s.runtime || !c) continue;
      s.runtime.state = want.state;
      s.runtime.state_since = '2026-12-14T07:00:00Z';
      s.runtime.container = {
        name: c.name,
        state: 'running',
        restart_count: 0,
        restart_loop: false,
        stale: false,
        agent_connected: true,
        ...want.container,
      };
    }
    await route.fulfill({ response, json: body });
  });
}

// css reads a computed property; colors come as hex values.
async function css(page: Page, selector: string, property: string) {
  const value = await page
    .locator(selector)
    .first()
    .evaluate((e, p) => getComputedStyle(e).getPropertyValue(p), property);
  return value.replace(
    /rgb\((\d+), (\d+), (\d+)\)/g,
    (_, ...c: string[]) =>
      `#${c
        .slice(0, 3)
        .map((x) => Number(x).toString(16).padStart(2, '0'))
        .join('')}`,
  );
}

const card = (name: string) => `article[aria-label="${name}"]`;
const node = (name: string) => `li[data-status]:has(bdi[title="${name}"])`;
const fact = (parent: string, name: string) => `${parent} span:has(> .sr-only:text-is("${name}"))`;

for (const theme of ['dark', 'light'] as const) {
  test(`colors and sizes of the design table, ${theme} (UI-029)`, async ({
    page,
    state,
  }, testInfo) => {
    const c = colors[theme];
    const rows: Row[] = [];
    const check = async (element: string, selector: string, property: string, want: string) => {
      rows.push({ element, property, want, got: await css(page, selector, property) });
    };
    const frame = async (element: string, selector: string) => {
      await check(element, selector, 'background-color', c.surface);
      for (const side of ['top', 'right', 'bottom', 'left']) {
        await check(element, selector, `border-${side}-color`, c.border);
        await check(element, selector, `border-${side}-width`, '1px');
      }
    };
    // place compares positions: the line covers the frame on the left.
    const place = async (element: string, selector: string, kind: 'card' | 'node') => {
      const got = await page
        .locator(selector)
        .first()
        .evaluate((e) => {
          const line = (e.querySelector(':scope > [data-edge]') as Element).getBoundingClientRect();
          const box = e.getBoundingClientRect();
          return {
            left: line.x - box.x,
            top: line.y - box.y,
            middle: line.y + line.height / 2 - (box.y + box.height / 2),
          };
        });
      const row = (property: string, want: number, value: number) =>
        rows.push({ element, property, want: `${want}px`, got: `${Math.round(value)}px` });
      row('distance from the left edge', 0, got.left);
      if (kind === 'card') row('distance from the top edge', 18, got.top);
      else row('distance from the middle', 0, got.middle);
    };

    await page.setViewportSize({ width: 1440, height: 1000 });
    await page.addInitScript((t) => localStorage.setItem('rcd.design', t), theme);
    await fixed(page);
    await login(page, 'admin', secret(state, 'admin'));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();

    await page.goto('consoles');
    await expect(page.locator(card('lobby'))).toContainText('stopped · since 14 Dec 2026');
    await check('page', 'body', 'background-color', c.background);
    await frame('card', card('arena'));
    const tones = [
      ['ok', 'arena', c.ok, c.ok],
      ['warning', 'creative', c.warn, c.warn],
      ['error', 'hostile', c.danger, c.danger],
      ['stopped', 'lobby', c.control, c.muted],
      ['unknown', 'survival', c.control, c.muted],
    ] as const;
    for (const [tone, name, line, text] of tones) {
      const edge = `${card(name)} > [data-edge]`;
      await check(`status line of the card, ${tone}`, edge, 'background-color', line);
      await check(`status text of the card, ${tone}`, `${card(name)} h3 + p`, 'color', text);
    }
    const edge = `${card('arena')} > [data-edge]`;
    await check('status line of the card', edge, 'width', '4px');
    await check('status line of the card', edge, 'height', '44px');
    await check('status line of the card', edge, 'border-radius', '0px 4px 4px 0px');
    await place('status line of the card', card('arena'), 'card');
    await check('status text of the card', `${card('arena')} h3 + p`, 'font-size', '14px');

    const [cpu, ram] = [fact(card('arena'), 'CPU'), fact(card('arena'), 'RAM')];
    await check('load bar, track', `${ram} [data-bar]`, 'background-color', c.raised);
    await check('load bar, normal', `${ram} [data-bar] > *`, 'background-color', c.accent);
    await check('load bar, overload', `${cpu} [data-bar] > *`, 'background-color', c.warn);
    await check('load bar', `${cpu} [data-bar]`, 'height', '6px');
    await check('load bar', `${cpu} [data-bar]`, 'border-radius', '3px');
    await check('load value, normal', `${ram} [data-value]`, 'color', c.text);
    await check('load value, overload', `${cpu} [data-value]`, 'color', c.warn);
    await check('load value', `${cpu} [data-value]`, 'text-align', 'right');
    for (const [name, of] of [
      ['CPU', cpu],
      ['RAM', ram],
    ] as const) {
      await check(`${name} icon`, `${of} svg`, 'color', c.muted);
      await check(`${name} icon`, `${of} svg`, 'width', '16px');
    }

    const zone = 'section[aria-label="core"]';
    await check('zone name', `${zone} h2`, 'color', c.frame);
    await check('corner bracket', `${zone} > span:nth-of-type(1)`, 'border-top-color', c.frame);
    await check('corner bracket', `${zone} > span:nth-of-type(2)`, 'border-left-color', c.frame);

    const mark = 'aside [role="img"][aria-label="ShadowGhost.NET RCONductor"]';
    await check('word mark, symbol', `${mark} img:visible`, 'width', '44px');
    const org = `${mark} > span > span:nth-child(1)`;
    const name = `${mark} > span > span:nth-child(2)`;
    await check('word mark, ShadowGhost.NET', org, 'color', c.muted);
    await check('word mark, ShadowGhost.NET', org, 'font-size', '14px');
    await check('word mark, RCON', `${name} > span`, 'background-image', gradient);
    await check('word mark, ductor', name, 'color', c.text);
    await check('word mark, RCONductor', name, 'font-size', '23px');

    await page.goto('consoles/topology');
    await expect(page.locator(node('lobby'))).toContainText('since 14 Dec 2026');
    await frame('topology node, server', node('arena'));
    const host = 'ul[aria-label="Hosts"] > li > a[href*="admin/agents"]';
    await frame('topology node, host', host);
    for (const [tone, name, line, text] of tones) {
      const of = `${node(name)} > [data-edge]`;
      await check(`status line of the node, ${tone}`, of, 'background-color', line);
      await check(
        `status text of the node, ${tone}`,
        `${node(name)} [id$="-status"]`,
        'color',
        text,
      );
    }
    const nodeEdge = `${node('arena')} > [data-edge]`;
    await check('status line of the node', nodeEdge, 'width', '4px');
    await check('status line of the node', nodeEdge, 'height', '36px');
    await check('status line of the node', nodeEdge, 'border-radius', '0px 4px 4px 0px');
    await place('status line of the node', node('arena'), 'node');
    await place('status line of the host', host, 'node');
    const nodeCPU = fact(node('arena'), 'CPU');
    await check('load bar of the node', `${nodeCPU} [data-bar]`, 'height', '6px');
    await check('load bar of the node', `${nodeCPU} [data-bar] > *`, 'background-color', c.warn);

    console.log(`design table, ${theme}`);
    console.table(rows);
    await testInfo.attach(`design-table-${theme}.json`, {
      body: JSON.stringify(rows, null, 2),
      contentType: 'application/json',
    });
    expect(rows.filter((r) => r.got !== r.want)).toEqual([]);
  });
}
