// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { profilesKey, serversKey, type Server } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { areasKey, zonesKey } from '@/api/zones';
import { renderPage, setLanguage } from '@/test/render';
import { ServersPage } from './Servers';

const now = new Date().toISOString();

function session() {
  return {
    user: { id: 'u0', pseudonym: 'me', role: 'moderator' },
    expires_at: now,
    must_change_password: false,
    ui: { shortcuts_enabled: false, supporters_enabled: true },
  };
}

const server = (id: string, status: Server['status'], host?: Server['host_group']): Server =>
  ({
    number: 1,
    version: 'v',
    id,
    name: id,
    groups: [],
    status,
    status_since: now,
    host_group: host,
  }) as Server;

const servers = [
  server('alpha', 'connected', { key: '1', display_name: 'Rack 1' }),
  server('beta', 'offline', { key: '1', display_name: 'Rack 1' }),
  server('gamma', 'connected', { key: '2' }),
  server('delta', 'connected'),
];

const bold = 'Core <b>1</b>\u202e';
const zone = (id: string, name: string, server_ids: string[], area_key = 'k1') => ({
  id,
  name,
  server_ids,
  area_key,
  is_unassigned: name === 'Unassigned',
  say_prefix: '',
  version: 'v',
});
const zones = [
  zone('z0', 'Unassigned', []),
  zone('z1', bold, ['alpha', 'beta']),
  zone('z2', 'Events', ['gamma']),
  zone('z3', 'Events', ['delta'], 'k2'),
];
const areas = [
  { key: 'k1', admins: [{ id: 'u1', pseudonym: 'anna' }], server_ids: [] },
  { key: 'k2', admins: [{ id: 'u2', pseudonym: 'ben' }], server_ids: [] },
];

async function cards(role: string, admin: boolean, zoneData: unknown = zones) {
  await setLanguage('en');
  const ui = { ...session().ui, server_admin: admin };
  return renderPage(ServersPage, [
    [sessionKey, { ...session(), user: { id: 'u0', pseudonym: 'me', role }, ui }],
    [serversKey, servers],
    [profilesKey, []],
    [zonesKey, zoneData],
    [areasKey, areas],
  ]);
}

// The server cards by zone (UI-021, D-338): a frame per zone with its name
// as text, the count, the status summary and, for admins, the server admins.
describe('server cards by zone', () => {
  it('frames the cards per zone, zones of one name apart, no empty Unassigned', async () => {
    await cards('member', true);
    const core = screen.getByRole('region', { name: bold });
    expect(core.querySelector('b')).toBeNull();
    expect(core.textContent).toContain('2 servers · running 1 · stopped 0 · error 1 · anna');
    expect(within(core).getByText('alpha')).toBeTruthy();
    expect(within(core).getByText('beta')).toBeTruthy();
    const events = screen.getAllByRole('region', { name: 'Events' });
    expect(events.map((e) => e.querySelector('article')?.getAttribute('aria-label'))).toEqual([
      'gamma',
      'delta',
    ]);
    expect(events[1]?.textContent).toContain('1 server · running 1 · stopped 0 · error 0 · ben');
    expect(screen.queryByRole('region', { name: 'Unassigned' })).toBeNull();
    expect(screen.queryByRole('button', { name: /collapse|expand/i })).toBeNull();
    // Neither the host nor its load on the cards (D-331).
    expect(document.body.textContent).not.toContain('Rack 1');
  });

  it('puts Unassigned last once it holds a server', async () => {
    await cards('rcon_admin', false, [
      zone('z0', 'Unassigned', ['alpha', 'beta']),
      ...zones.slice(2),
    ]);
    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual([
      'Events',
      'Events',
      'Unassigned',
    ]);
  });

  it('shows no admin names to a moderator, even if the cache held them', async () => {
    await cards('member', false);
    expect(screen.getByRole('region', { name: bold }).textContent).toContain('error 1');
    expect(document.body.textContent).not.toMatch(/anna|ben|No admin/);
  });
});
