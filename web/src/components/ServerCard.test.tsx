// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { cleanup, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Session } from '@/api/client';
import type { Server } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { formatDateTime } from '@/lib/datetime';
import { renderPage, setLanguage } from '@/test/render';
import { ServerCard } from './ServerCard';

type Container = NonNullable<NonNullable<Server['runtime']>['container']>;

const gb = 2 ** 30;
const started = '2026-12-01T08:00:00Z';
const changed = '2026-12-10T17:30:00Z';

const base: Server = {
  number: 1,
  id: 's1',
  name: 'survival',
  groups: [],
  status: 'connected',
  status_since: changed,
  version: 'v',
};

function server(c?: Partial<Container>, status: Server['status'] = 'connected'): Server {
  if (!c) return { ...base, status };
  return {
    ...base,
    status,
    runtime: {
      kind: 'runtime',
      server_id: 's1',
      container: {
        name: 'mc',
        state: 'running',
        restart_count: 0,
        restart_loop: false,
        stale: false,
        agent_connected: true,
        started_at: started,
        cpu_percent: 456,
        cpu_load: 38,
        mem_bytes: 5 * gb,
        mem_limit: 8 * gb,
        ...c,
      },
    },
  };
}

async function card(s: Server, ui: Partial<Session['ui']> = {}) {
  setLanguage('en');
  await renderPage(
    () => <ServerCard server={s} now={Date.parse('2026-12-15T12:00:00Z')} />,
    [[sessionKey, { user: { id: 'u', pseudonym: 'me', role: 'member' }, ui }]],
  );
  return screen.getByRole('article', { name: s.name });
}

// load is one load fact of a card: its icon, its bar and its value.
const load = (el: HTMLElement, name: 'CPU' | 'RAM') => {
  const fact = within(el).getByText(name).parentElement;
  return {
    text: fact?.textContent,
    icon: fact?.querySelector('svg'),
    bar: fact?.querySelector<HTMLElement>('[data-bar]') ?? null,
    fill: fact?.querySelector<HTMLElement>('[data-bar] > *') ?? null,
    value: fact?.querySelector('[data-value]'),
  };
};

describe('server card head (FB-15, UI-004)', () => {
  it('shows the name in monospace and the status without a dot', async () => {
    const el = await card(server({}));
    expect(within(el).getByRole('heading').className).toContain('font-mono');
    // A line of its own on the left, the frame is the same all round (UI-029).
    expect(el.querySelector('[data-edge]')?.className).toContain('bg-ok');
    expect(el.className).not.toMatch(/border-l-/);
    expect(el.querySelector('.rounded-full')).toBeNull();
  });

  it.each([
    ['running', server({}), `running · since ${formatDateTime(started, 'en')}`],
    [
      'starting',
      server({ health: 'starting' }),
      `starting · since ${formatDateTime(started, 'en')}`,
    ],
    ['a fault', server({}, 'offline'), `RCON error · since ${formatDateTime(changed, 'en')}`],
  ])('says since when for %s', async (_, s, want) => {
    const el = await card(s);
    expect(within(el).getByText(want)).toBeTruthy();
  });

  it.each([
    ['a stopped server', server({ state: 'exited' }), 'stopped'],
    ['a card without container data', base, 'online'],
    [
      'a card without container data and a fault',
      { ...base, status: 'offline' as const },
      'offline',
    ],
  ])('has no since for %s', async (_, s, want) => {
    const el = await card(s);
    expect(within(el).getByText(want)).toBeTruthy();
    expect(el.textContent).not.toContain('since');
  });
});

// SRV-009, UI-006: a role without container data sees state and instant.
describe('server card state for every role', () => {
  it('says since when a server is stopped', async () => {
    const since = '2026-12-14T07:00:00Z';
    const el = await card({
      ...base,
      status: 'offline',
      runtime: { kind: 'runtime', server_id: 's1', state: 'stopped', state_since: since },
    });
    const line = within(el).getByText(`stopped · since ${formatDateTime(since, 'en')}`);
    expect(line.className).toContain('text-muted');
    expect(within(el).queryByText('CPU')).toBeNull();
  });
});

describe('server card load (FB-15, UI-030, UI-006)', () => {
  it('shows CPU and RAM with an icon, a bar and the value (UI-029)', async () => {
    const el = await card(server({}));
    const [cpu, ram] = [load(el, 'CPU'), load(el, 'RAM')];
    expect(cpu.text).toBe('CPU38 %');
    expect(ram.text).toBe('RAM5.0 / 8.0 GB');
    // 5 of 8 GB are 62.5 %.
    expect(cpu.fill?.style.width).toBe('38%');
    expect(ram.fill?.style.width).toBe('62.5%');
    for (const f of [cpu, ram]) {
      expect(f.icon?.getAttribute('class')).toContain('text-muted');
      expect(f.fill?.className).toContain('bg-accent');
      expect(f.value?.className).not.toContain('text-warn');
    }
  });

  it('shows RAM without a limit as the plain value, without a bar', async () => {
    const ram = load(await card(server({ mem_limit: 0 })), 'RAM');
    expect(ram.text).toBe('RAM5.0 GB');
    expect(ram.bar).toBeNull();
  });

  it('shows the CPU of an agent before 1.5 as the plain value, without a bar', async () => {
    const cpu = load(await card(server({ cpu_load: undefined })), 'CPU');
    expect(cpu.text).toBe('CPU456 %');
    expect(cpu.bar).toBeNull();
    expect(cpu.value?.className).not.toContain('text-warn');
  });

  it('turns bar and value to the warning colour only for a lasting overload (UI-030)', async () => {
    const high = { cpu_load: 99, mem_bytes: 7.9 * gb };
    const calm = await card(server(high));
    for (const name of ['CPU', 'RAM'] as const) {
      expect(load(calm, name).value?.className).not.toContain('text-warn');
      expect(load(calm, name).fill?.className).toContain('bg-accent');
    }
    cleanup();
    const el = await card(server({ ...high, cpu_overloaded: true, mem_overloaded: true }));
    for (const name of ['CPU', 'RAM'] as const) {
      expect(load(el, name).value?.className).toContain('text-warn');
      expect(load(el, name).fill?.className).toContain('bg-warn');
      expect(load(el, name).icon?.getAttribute('class')).toContain('text-muted');
    }
  });

  it('shows a dash for a stopped server and for stale values', async () => {
    for (const s of [server({ state: 'exited' }), server({ stale: true, metrics_at: started })]) {
      const el = await card(s);
      expect(load(el, 'CPU').text).toBe('CPU–');
      expect(load(el, 'RAM').text).toBe('RAM–');
      expect(load(el, 'CPU').icon).toBeTruthy();
      expect(load(el, 'CPU').bar).toBeNull();
      cleanup();
    }
  });

  it('shows no load without a container part', async () => {
    const el = await card(base);
    expect(within(el).queryByText('CPU')).toBeNull();
    expect(within(el).queryByText('RAM')).toBeNull();
    expect(el.textContent).not.toContain('GB');
  });
});

// UI-032: a value the panel hides from server admins is gone with its icon
// and bar; a missing value alone stays a dash.
describe('hidden values on the card', () => {
  it.each([
    ['CPU', 'RAM', { display_cpu: false, display_mem: true }],
    ['RAM', 'CPU', { display_cpu: true, display_mem: false }],
  ] as const)('leaves out %s and keeps %s', async (hidden, kept, ui) => {
    const none = { cpu_load: undefined, cpu_percent: undefined, mem_bytes: undefined };
    const el = await card(server(none), ui);
    expect(within(el).queryByText(hidden)).toBeNull();
    expect(load(el, kept).text).toBe(`${kept}–`);
  });

  it('has no load line with both hidden', async () => {
    const el = await card(server({}), { display_cpu: false, display_mem: false });
    expect(within(el).queryByText('CPU')).toBeNull();
    expect(within(el).queryByText('RAM')).toBeNull();
    expect(el.textContent).not.toContain('GB');
  });
});
