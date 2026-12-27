// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { Server } from '@/api/servers';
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

async function page(Page: () => React.JSX.Element | null, role: string, s: Server) {
  shown = s;
  await setLanguage('en');
  await renderPage(Page, [
    [
      sessionKey,
      { user: { id: 'u', pseudonym: 'me', role }, ui: {}, expires_at: since, panel_version: '1.5' },
    ],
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
