// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { agentsKey, profilesKey, serversKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { renderPage, setLanguage } from '@/test/render';
import { ServersAdminPage } from './ServersAdmin';

const now = new Date().toISOString();
const warning =
  'This connection is not encrypted. The password can be read on the network, so use it only inside your own network or a VPN.';

const server = (id: string, name: string, profile: string) => ({
  id,
  name,
  groups: [],
  status: 'connected',
  status_since: now,
  version: 'v',
  profile_ids: [profile],
  host: 'game.lan',
  port: 1,
  credentials: 'ok',
});

const data: [readonly unknown[], unknown][] = [
  [
    sessionKey,
    {
      user: { id: 'a', pseudonym: 'boss', role: 'rcon_admin' },
      expires_at: now,
      must_change_password: false,
      ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: false },
    },
  ],
  [
    serversKey,
    [server('s1', 'palworld', 'pw'), server('s2', 'rust', 'ru'), server('s3', 'factory', 'sf')],
  ],
  [
    profilesKey,
    [
      { id: 'pw', name: 'Palworld', protocol: 'http-api', unencrypted: true },
      { id: 'ru', name: 'Rust', protocol: 'webrcon', unencrypted: true },
      { id: 'sf', name: 'Satisfactory', protocol: 'http-api', unencrypted: false },
    ],
  ],
  [agentsKey, []],
  [['settings'], { values: { 'agents.fingerprint_pairing': false }, etag: '"e"' }],
];

const open = async (name: RegExp) => {
  setLanguage('en');
  await renderPage(ServersAdminPage, data);
  fireEvent.click(within(screen.getByRole('row', { name })).getByRole('button', { name: 'Edit' }));
};

afterEach(() => vi.restoreAllMocks());

describe('the server form of an unencrypted connection (PROT-004, PROT-006)', () => {
  it('asks a REST API without TLS for the admin password, without a certificate', async () => {
    await open(/palworld/);
    expect(screen.getByLabelText('New admin password')).toBeTruthy();
    expect(screen.getByLabelText('API port')).toBeTruthy();
    expect(screen.getByTestId('unencrypted').textContent).toBe(warning);
    expect(screen.queryByText('Trusted certificate')).toBeNull();
    const save = screen.getByRole<HTMLButtonElement>('button', { name: 'Save' });
    expect(save.disabled).toBe(false);
  });

  it('warns for WebRCON under the RCON password', async () => {
    await open(/rust/);
    expect(screen.getByLabelText('New RCON password')).toBeTruthy();
    expect(screen.getByLabelText('RCON port')).toBeTruthy();
    expect(screen.getByTestId('unencrypted').textContent).toBe(warning);
  });

  it('keeps token and certificate and gives no warning with TLS', async () => {
    await open(/factory/);
    expect(screen.getByLabelText('New API token')).toBeTruthy();
    expect(screen.getByText('Trusted certificate')).toBeTruthy();
    expect(screen.queryByTestId('unencrypted')).toBeNull();
  });
});
