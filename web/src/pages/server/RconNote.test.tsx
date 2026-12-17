// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { resetBuffers } from '@/lib/console';
import { renderPage, setLanguage } from '@/test/render';
import { ConsoleTab } from './ConsoleTab';

// On a phone the console says above the input that RCON is not connected
// whenever it is not (FB-26): whatever the card status, for every role.

const session = vi.hoisted(() => ({
  user: { id: 'me', role: 'member', pseudonym: 'Mo' },
  ui: { server_admin: false, supporters_enabled: true, supporters_allowed: true },
}));
vi.mock('@/api/session', () => ({ useSession: () => ({ data: session }) }));
const server = vi.hoisted(() => ({ current: {} as Record<string, unknown> }));
vi.mock('@/api/live-servers', () => ({ useServer: () => server.current }));
vi.mock('@/lib/live-context', () => ({ useTopic: () => undefined }));

const seed: [readonly unknown[], unknown][] = [
  [
    ['allowed-commands', 's1'],
    { commands: [{ path: 'say', description: 'Say', params: [] }], player_pattern: '' },
  ],
  [['players', 's1'], { available: true, players: [] }],
  [['templates', 's1'], []],
];

const note = 'RCON is not connected – commands will not be sent';

describe('the note that RCON is not connected, on a phone (FB-26)', () => {
  beforeEach(() => {
    setLanguage('en');
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() })),
    );
    vi.spyOn(api, 'GET').mockResolvedValue({
      data: { items: [], next_cursor: '' },
      response: new Response(),
    } as never);
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    resetBuffers();
  });

  const stopped = { container: { state: 'exited', agent_connected: true } };
  it.each([
    ['offline without an agent', { status: 'offline' }],
    ['a wrong password without an agent', { status: 'auth_failed' }],
    ['a stopped container', { status: 'offline', runtime: stopped }],
  ])('shows for a moderator with %s', async (_, s) => {
    server.current = { id: 's1', name: 'main', ...s };
    await renderPage(() => <ConsoleTab />, seed);
    expect(await screen.findByText(note)).toBeTruthy();
  });

  it('shows for an RCON admin with a server offline without an agent', async () => {
    session.user.role = 'rcon_admin';
    try {
      server.current = { id: 's1', name: 'main', status: 'offline' };
      await renderPage(() => <ConsoleTab />, seed);
      expect(await screen.findByText(note)).toBeTruthy();
    } finally {
      session.user.role = 'member';
    }
  });

  it('stays away while RCON is connected', async () => {
    server.current = { id: 's1', name: 'main', status: 'connected' };
    await renderPage(() => <ConsoleTab />, seed);
    await screen.findByRole('textbox', { name: 'Command' });
    expect(screen.queryByText(note)).toBeNull();
  });
});
