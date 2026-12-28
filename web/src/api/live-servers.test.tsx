// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { waitFor } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import type { LiveMessage } from '@/lib/live';
import { renderPage, setLanguage } from '@/test/render';
import { useLiveServers } from './live-servers';
import { profilesKey, serversKey } from './servers';
import { sessionKey } from './session';
import { areasKey, zonesKey } from './zones';

const listeners = new Map<string, (m: LiveMessage) => void>();
vi.mock('@/lib/live-context', () => ({
  useTopic: (topic: string | undefined, listener: (m: LiveMessage) => void) => {
    if (topic) listeners.set(topic, listener);
  },
}));

function Page() {
  useLiveServers();
  return null;
}

// UI-021: the cards stand by zone, so a change of the rights of the user
// asks for the zones and areas again, not only for the servers.
describe('user.rights', () => {
  it('renews servers, session, zones, areas and profiles', async () => {
    await setLanguage('en');
    const user = { id: 'u', pseudonym: 'me', role: 'member' };
    const { qc } = await renderPage(Page, [
      [sessionKey, { user, ui: {} }],
      [serversKey, []],
      [zonesKey, []],
      [areasKey, []],
      [profilesKey, []],
      [['server-profile', 's1'], {}],
      [['other'], []],
    ]);
    // The page itself fetches nothing here: only the marks count.
    vi.stubGlobal('fetch', () => new Promise(() => undefined));
    listeners.get('user.rights')?.({ type: 'event', topic: 'user.rights' } as LiveMessage);
    const stale = (key: readonly unknown[]) => qc.getQueryState(key)?.isInvalidated;
    await waitFor(() => expect(stale(zonesKey)).toBe(true));
    for (const key of [serversKey, sessionKey, areasKey]) expect(stale(key), key[0]).toBe(true);
    // The game ports of the profiles follow the switch (UI-032).
    expect(stale(profilesKey)).toBe(true);
    expect(stale(['server-profile', 's1'])).toBe(true);
    expect(stale(['other'])).toBe(false);
    vi.unstubAllGlobals();
  });
});
