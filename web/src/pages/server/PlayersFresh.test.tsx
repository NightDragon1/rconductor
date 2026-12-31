// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { resetBuffers } from '@/lib/console';
import { renderPage, setLanguage } from '@/test/render';
import { ConsoleTab } from './ConsoleTab';

// The number a game gives a player may belong to somebody else a moment
// later: players are offered from a list of now only (CMD-015, SRV-010).

const session = vi.hoisted(() => ({
  user: { id: 'me', role: 'rcon_admin', pseudonym: 'Ada' },
  ui: { server_admin: false, supporters_enabled: true, supporters_allowed: true },
}));
vi.mock('@/api/session', () => ({ useSession: () => ({ data: session }) }));
vi.mock('@/api/live-servers', () => ({
  useServer: () => ({ id: 's1', name: 'main', status: 'connected' }),
}));
vi.mock('@/lib/live-context', () => ({ useTopic: () => undefined }));

const commands = [
  {
    path: 'kick',
    description: 'Kick a player',
    params: [
      { name: 'player', type: 'player' },
      { name: 'reason', type: 'text', optional: true },
    ],
  },
];
const listOf = (stale: boolean, ...names: string[]) => ({
  available: true,
  stale,
  players: names,
  entries: names.map((name, i) => ({ name, id: `${i + 1}`, value: `${i + 1}` })),
});

let now: ReturnType<typeof listOf>; // what the panel answers from now on
let asked: number;
let clock: number;

const open = async (first: ReturnType<typeof listOf>) => {
  await renderPage(
    () => <ConsoleTab />,
    [
      [['allowed-commands', 's1'], { commands, player_pattern: '' }],
      [['players', 's1'], first],
      [['templates', 's1'], []],
      [['favorites'], []],
      [['servers'], []],
    ],
  );
  await screen.findByRole('textbox', { name: 'Command' });
};
const field = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });
const type = (el: HTMLElement, value: string) => {
  act(() => el.focus());
  fireEvent.change(el, { target: { value } });
};
const offered = () =>
  within(screen.getByRole('list', { name: 'Suggestions' }))
    .getAllByRole('button')
    .map((b) => b.textContent);
const none = () => expect(screen.queryByRole('list', { name: 'Suggestions' })).toBeNull();
const blocks = () => fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));

beforeEach(() => {
  setLanguage('en');
  localStorage.clear();
  asked = 0;
  clock = Date.parse('2026-12-31T10:00:00Z');
  vi.spyOn(Date, 'now').mockImplementation(() => clock);
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(600);
  Element.prototype.scrollIntoView = () => undefined;
  vi.spyOn(api, 'GET').mockImplementation(((path: string) => {
    if (path === '/servers/{id}/players') {
      asked++;
      return Promise.resolve({ data: now, response: new Response() });
    }
    return Promise.resolve({ data: { items: [] }, response: new Response() });
  }) as never);
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  resetBuffers();
});

describe('the player list to pick from (F-189)', () => {
  it('offers nobody from a list that is out of date', async () => {
    now = listOf(true, 'Jonas', 'Mira');
    await open(listOf(true, 'Jonas', 'Mira'));
    type(field('Command'), 'kick ');
    none();
    type(field('Command'), '');
    blocks();
    type(field('Command'), 'kick');
    fireEvent.keyDown(field('Command'), { key: ' ' });
    expect(document.activeElement).toBe(field('player'));
    none();
  });

  it('is loaded again when a player is asked for and it is some seconds old', async () => {
    now = listOf(false, 'Eve', 'Mira');
    await open(listOf(false, 'Jonas', 'Mira'));
    clock += 10_000;
    type(field('Command'), 'kick ');
    await waitFor(() => expect(offered()).toEqual(['Eve1Tab', 'Mira2']));
    expect(asked).toBe(1);
    // Fresh now: the next player asked for takes this one.
    type(field('Command'), '');
    type(field('Command'), 'kick ');
    expect(offered()).toEqual(['Eve1Tab', 'Mira2']);
    expect(asked).toBe(1);
  });

  it('is loaded again when the tab is seen again', async () => {
    now = listOf(false, 'Eve');
    await open(listOf(false, 'Jonas'));
    clock += 10_000;
    act(() => void window.dispatchEvent(new Event('visibilitychange')));
    await waitFor(() => expect(asked).toBe(1));
    type(field('Command'), 'kick ');
    await waitFor(() => expect(offered()).toEqual(['Eve1Tab']));
  });

  const pickFirst = () => {
    blocks();
    type(field('Command'), 'kick');
    fireEvent.keyDown(field('Command'), { key: ' ' });
    fireEvent.keyDown(field('player'), { key: 'Tab' });
    expect(screen.getByRole('button', { name: /^player\s*Jonas\s*1$/ })).toBeTruthy();
  };
  const reload = () => {
    clock += 10_000;
    act(() => void window.dispatchEvent(new Event('visibilitychange')));
  };

  it('opens a chosen block whose number now belongs to somebody else', async () => {
    now = listOf(false, 'Eve', 'Mira');
    await open(listOf(false, 'Jonas', 'Mira'));
    pickFirst();
    reload();
    await waitFor(() => expect(field('player').value).toBe(''));
    expect(document.activeElement).toBe(field('player'));
    expect(screen.getByRole('button', { name: 'Send' })).toHaveProperty('disabled', true);
  });

  it('empties it only, while something is typed in another block', async () => {
    now = listOf(false, 'Eve', 'Mira');
    await open(listOf(false, 'Jonas', 'Mira'));
    pickFirst();
    type(field('reason'), 'spam');
    reload();
    await screen.findByRole('button', { name: 'player' });
    expect(document.activeElement).toBe(field('reason'));
    expect(screen.getByRole('button', { name: 'Send' })).toHaveProperty('disabled', true);
    fireEvent.keyDown(field('reason'), { key: 'Enter' });
    expect(document.activeElement).toBe(field('player'));
    expect(screen.getByRole('button', { name: /^reason\s*spam$/ })).toBeTruthy();
  });

  it('leaves a chosen block alone whose player is still the same', async () => {
    now = listOf(false, 'Jonas', 'Eve');
    await open(listOf(false, 'Jonas', 'Mira'));
    pickFirst();
    reload();
    await waitFor(() => expect(asked).toBe(1));
    expect(await screen.findByRole('button', { name: /^player\s*Jonas\s*1$/ })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Send' })).toHaveProperty('disabled', false);
  });
});
