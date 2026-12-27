// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { cleanup, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { Server } from '@/api/servers';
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
        cpu_percent: 38,
        mem_bytes: 5 * gb,
        mem_limit: 8 * gb,
        ...c,
      },
    },
  };
}

async function card(s: Server) {
  setLanguage('en');
  await renderPage(() => <ServerCard server={s} now={Date.parse('2026-12-15T12:00:00Z')} />);
  return screen.getByRole('article', { name: s.name });
}

const load = (el: HTMLElement, name: 'CPU' | 'RAM') => within(el).getByText(name).parentElement;

describe('server card head (FB-15, UI-004)', () => {
  it('shows the name in monospace and the status without a dot', async () => {
    const el = await card(server({}));
    expect(within(el).getByRole('heading').className).toContain('font-mono');
    expect(el.className).toContain('border-l-ok');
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

describe('server card load (FB-15, D-238, UI-006)', () => {
  it('shows CPU in percent and RAM in GB with an icon', async () => {
    const el = await card(server({}));
    const cpu = load(el, 'CPU');
    const ram = load(el, 'RAM');
    expect(cpu?.textContent).toBe('CPU38 %');
    expect(ram?.textContent).toBe('RAM5.0 / 8.0 GB');
    expect(cpu?.querySelector('svg')).not.toBeNull();
    expect(ram?.querySelector('svg')).not.toBeNull();
    expect(cpu?.className).not.toContain('text-warn');
    expect(ram?.className).not.toContain('text-warn');
  });

  it('turns value and icon to the warning colour from 90 %', async () => {
    const el = await card(server({ cpu_percent: 90, mem_bytes: 7.5 * gb }));
    expect(load(el, 'CPU')?.className).toContain('text-warn');
    expect(load(el, 'RAM')?.className).toContain('text-warn');
  });

  it('shows a dash for a stopped server and for stale values', async () => {
    for (const s of [server({ state: 'exited' }), server({ stale: true, metrics_at: started })]) {
      const el = await card(s);
      expect(load(el, 'CPU')?.textContent).toBe('CPU–');
      expect(load(el, 'RAM')?.textContent).toBe('RAM–');
      expect(load(el, 'CPU')?.querySelector('svg')).not.toBeNull();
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
