// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { meKey } from '@/api/me';
import { messagesKey } from '@/api/messages';
import { agentsKey, profilesKey, serversKey, usersKey, type Server } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { zonesKey } from '@/api/zones';
import { invitesKey } from '@/api/users';
import { zoneAssignmentsKey } from '@/api/zones';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { HomePage } from './Home';
import { ServersPage } from './Servers';

const now = new Date().toISOString();

function session(role: string) {
  return {
    user: { id: 'u0', pseudonym: 'me', role },
    expires_at: now,
    must_change_password: false,
    ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: true },
  };
}

const container = {
  name: 'mc-a',
  image: 'sha256:abc',
  state: 'running',
  restart_count: 0,
  restart_loop: false,
  stale: true,
  agent_connected: true,
  cpu_percent: 40,
  mem_bytes: 2 ** 31,
  mem_limit: 2 ** 32,
  metrics_at: now,
  started_at: now,
};

const full: Server[] = [
  {
    number: 1,
    id: 's1',
    name: 'alpha',
    profile_ids: ['p1'],
    groups: [],
    status: 'connected',
    status_since: now,
    version: 'v',
    runtime: { kind: 'runtime', server_id: 's1', players: 3, container },
  },
  {
    number: 2,
    id: 's2',
    name: 'beta',
    profile_ids: ['p1'],
    groups: [],
    status: 'auth_failed',
    status_since: now,
    version: 'v',
    runtime: {
      kind: 'runtime',
      server_id: 's2',
      container: { ...container, name: 'mc-b', image: 'itzg/mc', restart_loop: true, stale: false },
    },
  },
];

// What the API gives a moderator: no agent data, but the game version as a
// server datum (UI-006, AGT-006).
const reduced: Server[] = full.map(
  ({ id, number, name, profile_ids, groups, status, status_since, version }) => ({
    id,
    number,
    version,
    name,
    profile_ids,
    groups,
    status,
    status_since,
    runtime: {
      kind: 'runtime',
      server_id: id,
      players: 2,
      ...(id === 's1' ? { game_version: '§a1.21.4' } : {}),
    },
  }),
);

const profiles = [{ id: 'p1', name: 'Minecraft Java' }];
const agents = [
  { id: 'a1', name: 'host-1', status: 'active', connected: true },
  { id: 'a2', name: 'host-2', status: 'active', connected: false, last_seen_at: now },
];
const users = [
  { id: 'u1', pseudonym: 'kiwi', role: 'supporter', disabled: true },
  { id: 'u2', pseudonym: 'lime', role: 'moderator', disabled: false },
];

const pending = (id: string, by: string) => ({
  id,
  user_id: `user-${id}`,
  zone_id: 'z1',
  zone_name: 'Survival',
  area_key: 'k',
  role: 'supporter',
  command_list_id: 'l1',
  may_manage_supporters: false,
  status: 'pending_approval',
  assigned_by: by,
  created_at: now,
  version: '1',
});
const assignments = [
  pending('as1', 'mod1'),
  // Nobody approves his own (R2).
  pending('as2', 'u0'),
  { ...pending('as3', 'mod1'), status: 'active' },
];
const invites = [
  {
    id: 'i1',
    created_by: 'mod1',
    role: 'supporter',
    status: 'pending_approval',
    created_at: now,
    expires_at: now,
  },
  {
    id: 'i2',
    created_by: 'mod1',
    role: 'supporter',
    status: 'open',
    created_at: now,
    expires_at: now,
  },
];
const message = (id: string, text: string, read: boolean) => ({
  id,
  sender: { id: 'u9', pseudonym: 'anna' },
  text,
  audience: { kind: 'all' },
  created_at: now,
  comment_count: 0,
  read,
});
const messages = {
  items: [
    message('m1', 'Restart at 8', false),
    message('m2', 'Hello', true),
    message('m3', 'Maps', true),
  ],
  unread: 4,
};
const me = { id: 'u0', pseudonym: 'me', pending_email: 'me@example.org' };

function adminData(role = 'rcon_admin') {
  return [
    [sessionKey, session(role)],
    [serversKey, full],
    [zonesKey, []],
    [profilesKey, profiles],
    [agentsKey, agents],
    [usersKey, users],
    [zoneAssignmentsKey, assignments],
    [invitesKey, invites],
    [[...messagesKey, 'latest'], messages],
    [meKey, me],
  ] as [readonly unknown[], unknown][];
}

const tiles = () =>
  ['Servers', 'Agents online', 'Waiting for you', 'Unread messages'].filter(
    (name) => screen.queryByRole('region', { name }) !== null,
  );
const tile = (name: string) => screen.getByRole('region', { name });
const attention = () => screen.getByRole('region', { name: 'Needs attention' });

// Data, not texts: names, numbers, the address and the message texts.
const data =
  /^(aria-label=)?(alpha|beta|host-2|kiwi|anna|Survival|me@example\.org|Restart at 8|Hello|Maps|[\d\s/·]+)+$/;

// The overview of every role (UI-002, UI-003, D-222): what needs the user
// now, the latest messages and his servers; the full list is under Servers.
describe('overview', () => {
  afterEach(() => vi.restoreAllMocks());

  it('shows the RCON admin servers, agents, approvals and messages (UI-003)', async () => {
    setLanguage('en');
    await renderPage(HomePage, adminData());
    expect(tiles()).toEqual(['Servers', 'Agents online', 'Waiting for you', 'Unread messages']);
    expect(tile('Servers').textContent).toBe('Servers21 running · 0 stopped · 1 error');
    expect(within(tile('Agents online')).getByText('1 / 2')).toBeTruthy();
    // The other one's assignment and invitation; not his own, not an open one.
    expect(within(tile('Waiting for you')).getByText('2')).toBeTruthy();
    expect(within(tile('Unread messages')).getByText('4')).toBeTruthy();
    // FB-24: every row is the link to its object, no "Open …" beside it.
    const rows = within(attention()).getAllByRole('listitem');
    expect(rows.map((r) => within(r).getByRole('link').getAttribute('href'))).toEqual([
      '/consoles/s2',
      '/admin/agents#a2',
      '/admin/users#u1',
      '/admin/users#user-as1',
      '/admin/users',
      '/profile',
    ]);
    for (const r of rows) {
      expect(within(r).getAllByRole('link')).toHaveLength(1);
      expect(within(r).getByRole('link').textContent).toBe(r.textContent);
    }
    for (const name of [/^Open /, /^Review$/, /^My profile$/]) {
      expect(within(attention()).queryByText(name)).toBeNull();
    }
    expect(rows[0]?.textContent).toContain('restarts again and again');
    // The restart loop says since when like every other line (FB-24).
    expect(rows[0]?.textContent).toMatch(/since \d{1,2} [A-Z][a-z]{2} \d{4}, \d\d:\d\d$/);
    expect(rows[2]?.textContent).toContain('kiwiaccount locked');
    expect(rows[3]?.textContent).toContain('SurvivalSupporter assignment waits for approval');
    expect(rows[5]?.textContent).toContain('me@example.orgwaits for confirmation');
    // "All messages" only once, in the latest messages (FB-24).
    expect(within(tile('Unread messages')).queryByRole('link')).toBeNull();
    expect(screen.getAllByRole('link', { name: 'All messages' })).toHaveLength(1);
  });

  it('shows the latest messages and the servers as links', async () => {
    setLanguage('en');
    await renderPage(HomePage, adminData());
    const latest = screen.getByRole('region', { name: 'Latest messages' });
    expect(
      within(latest)
        .getAllByRole('listitem')
        .map((li) => li.textContent),
    ).toEqual([
      expect.stringMatching(/^Restart at 8anna · /),
      expect.stringMatching(/^Helloanna · /),
      expect.stringMatching(/^Mapsanna · /),
    ]);
    expect(within(latest).getByRole('link', { name: 'All messages' }).getAttribute('href')).toBe(
      '/messages',
    );
    const yours = screen.getByRole('region', { name: 'Your servers' });
    expect(
      within(yours)
        .getAllByRole('link')
        .map((a) => [a.textContent, a.getAttribute('href')]),
    ).toEqual([
      ['All consoles', '/consoles'],
      ['alpha', '/consoles/s1'],
      ['beta', '/consoles/s2'],
    ]);
    // No cards any more: they are under Servers.
    expect(screen.queryByRole('article')).toBeNull();
  });

  // FB-14: the lists stand in the cards of every page, with their headings.
  it('puts the lists in the cards of every page', async () => {
    setLanguage('en');
    await renderPage(HomePage, adminData());
    for (const name of ['Needs attention', 'Latest messages', 'Your servers']) {
      const region = screen.getByRole('region', { name });
      expect(region.className).toContain('p-card');
      expect(within(region).getByRole('heading', { level: 2, name }).className).toContain(
        'text-section-title',
      );
    }
    expect(tile('Servers').className).toContain('p-card');
  });

  it('shows at most 8 servers', async () => {
    setLanguage('en');
    const many = Array.from({ length: 10 }, (_, i) => ({
      ...(full[0] as Server),
      id: `s${i}`,
      name: `srv${i}`,
    }));
    await renderPage(HomePage, [
      [sessionKey, session('moderator')],
      [serversKey, many],
    ]);
    const yours = screen.getByRole('region', { name: 'Your servers' });
    expect(within(yours).getAllByRole('link')).toHaveLength(9);
    expect(within(yours).queryByText('srv8')).toBeNull();
  });

  it('gives the server admin approvals but no agents', async () => {
    setLanguage('en');
    await renderPage(HomePage, adminData('server_admin'));
    expect(tiles()).toEqual(['Servers', 'Waiting for you', 'Unread messages']);
    expect(within(attention()).queryByText('agent disconnected')).toBeNull();
    expect(within(attention()).queryByText('account locked')).toBeNull();
    expect(
      within(attention())
        .getAllByRole('link')
        .filter((a) => a.getAttribute('href')?.startsWith('/admin/users')),
    ).toHaveLength(2);
  });

  for (const role of ['moderator', 'supporter', 'member']) {
    it(`asks nothing about agents or approvals for a ${role}`, async () => {
      setLanguage('en');
      const get = vi.spyOn(api, 'GET');
      await renderPage(HomePage, [
        [sessionKey, session(role)],
        [serversKey, reduced],
        [zonesKey, []],
        [[...messagesKey, 'latest'], messages],
        [meKey, { id: 'u0', pseudonym: 'me' }],
      ]);
      expect(tiles()).toEqual(['Servers', 'Unread messages']);
      expect(
        within(attention())
          .queryAllByRole('link')
          .filter((a) => a.getAttribute('href')?.startsWith('/admin/users')),
      ).toHaveLength(0);
      const asked = get.mock.calls.map((c) => c[0]);
      for (const path of ['/agents', '/users', '/assignments', '/invites']) {
        expect(asked).not.toContain(path);
      }
    });
  }

  it('says when nothing needs the user, no message came and no server is there', async () => {
    setLanguage('en');
    await renderPage(HomePage, [
      [sessionKey, session('supporter')],
      [serversKey, []],
      [[...messagesKey, 'latest'], { items: [], unread: 0 }],
      [meKey, { id: 'u0', pseudonym: 'me' }],
    ]);
    expect(within(attention()).getByText('Nothing needs you right now.')).toBeTruthy();
    expect(screen.getByText('No messages.')).toBeTruthy();
    expect(screen.getByText('No servers yet.')).toBeTruthy();
    expect(tile('Servers').textContent).toBe('Servers00 running · 0 stopped · 0 error');
  });

  it('counts RCON offline as an error while the container state is unknown (UI-003)', async () => {
    setLanguage('en');
    const offline = (id: string, name: string, state?: string): Server => ({
      number: 3,
      id,
      name,
      groups: [],
      status: 'offline',
      status_since: now,
      version: 'v',
      runtime: state
        ? {
            kind: 'runtime',
            server_id: id,
            container: {
              ...container,
              name,
              state,
              stale: true,
              agent_connected: state !== 'unknown',
            },
          }
        : { kind: 'runtime', server_id: id },
    });
    await renderPage(HomePage, [
      [sessionKey, session('rcon_admin')],
      [
        serversKey,
        [
          offline('n1', 'noagent'),
          offline('n2', 'agentgone', 'unknown'),
          offline('n3', 'halted', 'exited'),
        ],
      ],
      [agentsKey, []],
      [usersKey, []],
      [zoneAssignmentsKey, []],
      [invitesKey, []],
    ]);
    const rows = within(attention()).getAllByRole('listitem');
    expect(rows.map((r) => r.querySelector('bdi')?.textContent)).toEqual(['noagent', 'agentgone']);
    expect(rows[0]?.textContent).toContain('RCON not reachable');
    expect(rows[0]?.textContent).not.toContain('container running');
  });

  it('shows the cards on the page Servers without server groups (UI-004, UI-028)', async () => {
    setLanguage('en');
    await renderPage(ServersPage, adminData('server_admin'));
    const alpha = screen.getByRole('article', { name: 'alpha' });
    // A bare digest shows the profile instead.
    expect(within(alpha).getByText('Profile: Minecraft Java')).toBeTruthy();
    // Stale load values show a dash (FB-15).
    expect(within(alpha).getByText('CPU').parentElement?.textContent).toBe('CPU–');
    expect(within(alpha).getByText('RAM').parentElement?.textContent).toBe('RAM–');
    expect(within(alpha).getByText(/Values stale/)).toBeTruthy();
    const beta = screen.getByRole('article', { name: 'beta' });
    expect(beta.dataset.status).toBe('restartLoop');
    expect(within(beta).getByText('itzg/mc')).toBeTruthy();
    expect(screen.queryByRole('region', { name: 'Other servers' })).toBeNull();
  });

  it('gives moderators reduced cards without agent data (UI-006)', async () => {
    setLanguage('en');
    await renderPage(ServersPage, [
      [sessionKey, session('moderator')],
      [serversKey, reduced],
      [zonesKey, []],
      [profilesKey, profiles],
    ]);
    expect(screen.queryByText('CPU')).toBeNull();
    const beta = screen.getByRole('article', { name: 'beta' });
    expect(beta.dataset.status).toBe('authFailed');
    expect(within(beta).getByText('Profile: Minecraft Java')).toBeTruthy();
    expect(within(beta).getByText('2')).toBeTruthy();
    // The game version shows without its color code; without one no field.
    const alpha = screen.getByRole('article', { name: 'alpha' });
    expect(within(alpha).getByText('Version')).toBeTruthy();
    expect(within(alpha).getByText('1.21.4')).toBeTruthy();
    expect(within(beta).queryByText('Version')).toBeNull();
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container: el } = await renderPage(HomePage, adminData());
    expect(unmarked(el).filter((s) => !data.test(s))).toEqual([]);
  });
});
