// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { RouterProvider } from '@tanstack/react-router';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { agentsKey, serversKey, usersKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { invitesKey } from '@/api/users';
import { areasKey, zoneAssignmentsKey, zonesKey } from '@/api/zones';
import { makeRouter } from '@/router';
import { setLanguage } from '@/test/render';

vi.mock('@/lib/live', () => ({
  LiveSocket: class {
    close() {}
    subscribe() {
      return () => undefined;
    }
  },
}));

const at = '2026-12-28T22:10:00Z';

const session = (role: string, server_admin = false) => ({
  user: { id: 'me', pseudonym: 'nd', role },
  expires_at: at,
  must_change_password: false,
  totp_setup_required: false,
  panel_version: '1.6',
  ui: { supporters_enabled: false, supporters_allowed: false, server_admin },
});

const container = {
  name: 'c',
  image: 'i',
  state: 'running',
  restart_count: 0,
  restart_loop: false,
  stale: false,
  agent_connected: true,
  started_at: at,
  cpu_load: 97.2,
  cpu_overloaded: true,
  mem_bytes: 72,
  mem_limit: 100,
};
const server = (number: number, name: string, state: string, players?: number, load = true) => ({
  id: `s${number}`,
  number,
  name,
  profile_ids: [],
  status: state === 'rcon_error' ? 'auth_failed' : 'connected',
  status_since: at,
  version: 'v',
  runtime: {
    kind: 'runtime',
    server_id: `s${number}`,
    state,
    state_since: at,
    players,
    ...(load ? { container } : {}),
  },
});
const long = 'dayz-chernarus-hardcore-weekend';
const servers = [
  server(5, 'valheim-midgard', 'stopped'),
  server(2, long, 'running', 41),
  server(1, 'rust-main', 'rcon_error'),
  server(9, 'lonely', 'running', 1),
];
const zones = [
  { id: 'z0', name: 'Unassigned', is_unassigned: true, area_key: '', server_ids: ['s9'] },
  { id: 'z2', name: 'Survival', is_unassigned: false, area_key: 'k', server_ids: ['s5'] },
  { id: 'z1', name: 'Action', is_unassigned: false, area_key: 'k', server_ids: ['s1', 's2'] },
];
const areas = [{ key: 'k', admins: [{ id: 'j', pseudonym: 'Jonas' }] }];
const assignment = {
  id: 'as',
  user_id: 'u7',
  zone_id: 'z2',
  zone_name: 'Survival',
  area_key: 'k',
  role: 'supporter',
  status: 'pending_approval',
  assigned_by: 'other',
};

async function open(path: string, data: [readonly unknown[], unknown][] = []) {
  document.head.append(Object.assign(document.createElement('base'), { href: '/' }));
  window.history.replaceState(null, '', path);
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const all: [readonly unknown[], unknown][] = [
    [sessionKey, session('rcon_admin')],
    [['messages', 'unread'], 2],
    [serversKey, servers],
    [zonesKey, zones],
    [areasKey, areas],
    [
      agentsKey,
      [{ id: 'a', name: 'node-2', status: 'active', connected: false, last_seen_at: at }],
    ],
    [usersKey, []],
    [zoneAssignmentsKey, [assignment]],
    [invitesKey, []],
    ...data,
  ];
  for (const [key, value] of all) qc.setQueryData(key, value);
  const router = makeRouter(qc);
  render(
    <QueryClientProvider client={qc}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  await act(() => router.load());
  return router;
}

const region = (name: string) => screen.getByRole('region', { name });
const rows = (name: string) => within(region(name)).getAllByRole('listitem');

beforeEach(() => {
  setLanguage('en');
  vi.stubGlobal('matchMedia', (query: string) => ({
    matches: query === '(max-width: 47.99rem)',
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
});
afterEach(() => {
  vi.unstubAllGlobals();
  document.querySelector('base')?.remove();
  window.history.replaceState(null, '', '/');
});

describe('start page of a phone (UI-031)', () => {
  it('shows what needs the user first, then his servers, and no tiles', async () => {
    await open('/');
    expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual([
      'Administration',
      'Needs attention3',
      'Your servers',
    ]);
    expect(screen.queryByRole('region', { name: 'Unread messages' })).toBeNull();
    const [failing, agent, approval] = rows('Needs attention');
    expect(failing?.textContent).toMatch(/^rust-main.*since /);
    expect(failing?.querySelector('a')?.getAttribute('href')).toContain('/consoles/s1');
    // The page of the agents is on the desktop: text, no link.
    expect(agent?.textContent).toMatch(/^node-2agent disconnectedsince /);
    expect(agent?.querySelector('a')).toBeNull();
    expect(approval?.textContent).toBe('SurvivalSupporter assignment waits for approval');
    expect(approval?.querySelector('a')?.getAttribute('href')).toBe('/admin/users#u7');
  });

  it('lists every server by zone, Unassigned last, and opens the console', async () => {
    await open('/');
    const yours = region('Your servers');
    expect(within(yours).getByText('4 servers · 2 running · 1 stopped · 1 error')).toBeTruthy();
    const names = within(yours).getAllByRole('region');
    expect(names.map((r) => r.getAttribute('aria-label'))).toEqual([
      'Action',
      'Survival',
      'Unassigned',
    ]);
    expect(names[0]?.textContent).toContain('2 servers · running 1 · stopped 0 · error 1 · Jonas');
    const links = within(yours).getAllByRole('link');
    expect(links.map((a) => a.getAttribute('href'))).toEqual(
      ['s2', 's1', 's5', 's9'].map((id) => `/consoles/${id}/console`),
    );
    // The name is whole and bold in a line of its own; the line below has
    // no leading separator (FB-27).
    const name = within(yours).getByText(long);
    expect(name.closest('.font-semibold')?.className).toContain('wrap-anywhere');
    expect(links[0]?.textContent).toContain('running · 41 players');
    expect(links[3]?.textContent).toContain('running · 1 player');
    expect(links[2]?.textContent).toMatch(/stopped · since /);
  });

  it('shows admins the load in percent, an overload in the warning colour', async () => {
    await open('/');
    const [load] = within(region('Action')).getAllByTestId('load');
    expect(load?.textContent).toBe('CPU97 %RAM72 %');
    expect(within(load as HTMLElement).getByText('97 %').className).toContain('text-warn');
    expect(within(load as HTMLElement).getByText('72 %').className).not.toContain('text-warn');
    expect(within(region('Survival')).queryByTestId('load')).toBeNull();
  });

  it('hides the values the panel hides from server admins (UI-032)', async () => {
    const s = session('member', true);
    await open('/', [[sessionKey, { ...s, ui: { ...s.ui, display_cpu: false } }]]);
    expect(within(region('Action')).getAllByTestId('load')[0]?.textContent).toBe('RAM72 %');
  });

  it('shows a moderator his servers without load, and no empty block', async () => {
    await open('/', [
      [sessionKey, session('member')],
      [serversKey, [server(3, 'survival-1', 'running', 12, false)]],
      [zonesKey, [{ ...zones[1], server_ids: ['s3'] }]],
    ]);
    expect(
      within(region('Needs attention')).getByText('Nothing needs you right now.'),
    ).toBeTruthy();
    expect(within(region('Needs attention')).queryByRole('list')).toBeNull();
    expect(screen.queryByTestId('load')).toBeNull();
    expect(region('Survival').textContent).toContain('1 server · running 1 · stopped 0 · error 0');
  });
});

describe('menu and head of a phone (UI-012, UI-031)', () => {
  const menu = async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Menu' }));
    return screen.findByRole('dialog');
  };

  it.each([
    [
      'rcon_admin',
      ['Overview', 'Consoles', 'Audit', 'Messages', 'Users', 'Zones', 'System log'],
      'Settings, agents, manage servers, game profiles, command lists and backups are on the desktop.',
    ],
    [
      'server_admin',
      ['Overview', 'Consoles', 'Audit', 'Messages', 'Users', 'Zones'],
      'Manage servers, game profiles and command lists are on the desktop.',
    ],
    ['member', ['Overview', 'Consoles', 'Messages'], 'Game profiles are on the desktop.'],
  ])('leaves out the pages for the desktop: %s', async (role, entries, note) => {
    const s = role === 'server_admin' ? session('member', true) : session(role);
    await open('/', [[sessionKey, s]]);
    const dialog = await menu();
    const links = within(within(dialog).getByRole('navigation')).getAllByRole('link');
    expect(links.map((a) => a.textContent?.replace(/2.*$/, ''))).toEqual(entries);
    expect(within(dialog).getByText(note)).toBeTruthy();
  });

  it('has the menu, the word mark, the messages with their number and the account', async () => {
    await open('/');
    const banner = screen.getByRole('banner');
    expect(within(banner).getByText('RCON').parentElement?.textContent).toBe('RCONductor');
    expect(
      Array.from(banner.querySelectorAll('button,a')).map((e) => e.getAttribute('aria-label')),
    ).toEqual(['Menu', 'Messages, 2 unread', 'Your profile']);
  });

  it.each([
    ['/profiles', 'Game profiles'],
    ['/admin/servers', 'Manage servers'],
    ['/admin/command-lists', 'Command lists'],
    ['/admin/agents', 'Agents'],
    ['/admin/settings', 'Settings'],
    ['/admin/backups', 'Backups'],
  ])('%s says that it is made for the desktop', async (path, title) => {
    const router = await open(path);
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(title);
    expect(screen.getByText('This page is made for the desktop')).toBeTruthy();
    fireEvent.click(screen.getByRole('link', { name: 'Back to Overview' }));
    await waitFor(() => expect(router.state.location.pathname).toBe('/'));
  });

  it('does not tell a role about a page it may not see', async () => {
    await open('/admin/settings', [[sessionKey, session('member')]]);
    expect(screen.queryByText('This page is made for the desktop')).toBeNull();
  });
});
