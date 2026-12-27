// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { cleanup, screen, within } from '@testing-library/react';
import { useEffect, useRef } from 'react';
import { describe, expect, it, vi } from 'vitest';
import type { LiveMessage } from '@/lib/live';
import { allowedCommandsQuery, type Server } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { formatDateTime } from '@/lib/datetime';
import { renderPage, setLanguage } from '@/test/render';
import { OverviewTab } from './OverviewTab';
import { ServerLayout } from './ServerLayout';

type Runtime = NonNullable<Server['runtime']>;

const since = '2026-12-14T07:00:00Z';
const gb = 2 ** 30;
let shown: Server;

// The route has no server in its path here, so the page gets it directly.
vi.mock('@/api/live-servers', () => ({ useServer: () => shown }));
// The live metrics of the overview, as the panel sends them.
let metrics: object | undefined;
vi.mock('@/lib/live-context', () => ({
  useTopic: (topic: string | undefined, listener: (m: LiveMessage) => void) => {
    const ref = useRef(listener);
    useEffect(() => {
      if (topic?.endsWith('.metrics') && metrics) ref.current({ type: 'event', data: metrics });
    }, [topic]);
  },
}));

function server(rt: Partial<Runtime>): Server {
  return {
    number: 1,
    id: 's1',
    name: 'survival',
    groups: [],
    status: 'connected',
    status_since: '2026-12-10T17:30:00Z',
    version: 'v',
    agent_id: 'a1',
    runtime: { kind: 'runtime', server_id: 's1', state_since: since, ...rt },
  };
}

const container = (c: Partial<NonNullable<Runtime['container']>>) => ({
  name: 'mc',
  state: 'running',
  restart_count: 0,
  restart_loop: false,
  stale: false,
  agent_connected: true,
  ...c,
});

async function page(
  Page: () => React.JSX.Element | null,
  role: string,
  s: Server,
  ui: object = {},
) {
  shown = s;
  await setLanguage('en');
  await renderPage(Page, [
    [
      sessionKey,
      { user: { id: 'u', pseudonym: 'me', role }, ui, expires_at: since, panel_version: '1.5' },
    ],
    [allowedCommandsQuery('s1').queryKey, { commands: [], free_input: true }],
  ]);
}

const head = () => screen.getByRole('region', { name: 'survival' });

// SRV-009, UI-006: the server page tells every role the state of the
// server and since when it holds.
describe('state on the server page', () => {
  const stopped = `stopped · since ${formatDateTime(since, 'en')}`;

  it('shows a moderator since when the server is stopped', async () => {
    await page(ServerLayout, 'moderator', server({ state: 'stopped' }));
    expect(within(head()).getByText(stopped)).toBeTruthy();
  });

  it('shows it on the overview too', async () => {
    await page(OverviewTab, 'moderator', server({ state: 'stopped' }));
    expect(within(screen.getByRole('region', { name: 'Status' })).getByText(stopped)).toBeTruthy();
  });
});

// D-354: the head shows CPU of what the container may use, RAM without a
// limit as the plain value.
describe('load in the head of the server page', () => {
  it('shows CPU load and RAM without a limit', async () => {
    const c = container({ cpu_percent: 456, cpu_load: 38, mem_bytes: 5 * gb, mem_limit: 0 });
    await page(ServerLayout, 'rcon_admin', server({ state: 'running', container: c }));
    expect(head().textContent).toContain('CPU 38 %');
    expect(head().textContent).toContain('RAM 5.0 GB');
  });
});

// UI-032: the overview leaves out what the panel hides from server admins;
// the panel sends neither the value nor the ports then.
describe('hidden values on the overview', () => {
  const at = new Date().toISOString();
  const net = { net_rx: 1, net_tx: 1, blk_read: 1, blk_write: 1, at, stale: false };
  // The live metrics have CPU in percent of one core only; the share of
  // what the container may use comes with the server (D-354).
  const cpu = { cpu_percent: 456 };
  const mem = { mem_bytes: 5 * gb, mem_limit: 8 * gb };
  const load = async (values: object, ui: object, cpu_load?: number) => {
    metrics = { ...net, ...values };
    await page(
      OverviewTab,
      'server_admin',
      server({ state: 'running', container: container({ cpu_load }) }),
      ui,
    );
    await screen.findByText('Network');
    return screen.getByRole('region', { name: 'Load' }).textContent;
  };

  it('shows both while nothing is hidden', async () => {
    const text = await load({ ...cpu, ...mem }, { display_cpu: true, display_mem: true }, 38);
    expect(text).toContain('CPU38 %');
    expect(text).toContain('RAM5.0 / 8.0 GB');
  });

  it('leaves out CPU, or RAM, and keeps the rest', async () => {
    const noCPU = await load(mem, { display_cpu: false, display_mem: true });
    expect(noCPU).not.toContain('CPU');
    expect(noCPU).toContain('RAM5.0 / 8.0 GB');
    expect(noCPU).toContain('Network');
    cleanup();
    const noRAM = await load(cpu, { display_cpu: true, display_mem: false }, 38);
    expect(noRAM).toContain('CPU38 %');
    expect(noRAM).not.toContain('RAM');
  });

  it('shows the plain CPU value of an agent before 1.5', async () => {
    const text = await load({ cpu_percent: 12, ...mem }, {});
    expect(text).toContain('CPU12 %');
  });

  it('takes the values away at once, before the next measurement', async () => {
    const text = await load({ ...cpu, ...mem }, { display_cpu: false, display_mem: false }, 38);
    expect(text).not.toMatch(/CPU|RAM|NaN/);
  });
});
