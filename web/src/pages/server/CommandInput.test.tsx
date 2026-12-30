// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { cleanup, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { resetBuffers } from '@/lib/console';
import { renderPage, setLanguage } from '@/test/render';
import { ConsoleTab } from './ConsoleTab';

// The text input of the consoles (CMD-015), for an admin and with the list
// of a moderator (CMD-003): the same input for both (D-411).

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
  { path: 'kill', description: 'Kill', params: [] },
];
const entries = [
  { name: 'Jonas', id: '7', ping: 64, value: '7' },
  { name: 'Joker', id: '23', value: '23' },
];

let sent: unknown[];
async function open() {
  await renderPage(
    () => <ConsoleTab />,
    [
      [['allowed-commands', 's1'], { commands, player_pattern: '' }],
      [
        ['players', 's1'],
        { available: true, stale: false, players: entries.map((e) => e.name), entries },
      ],
      [['templates', 's1'], []],
      [['favorites'], []],
      [['servers'], []],
    ],
  );
  const field = await screen.findByRole<HTMLInputElement>('textbox', { name: 'Command' });
  fireEvent.focus(field);
  return field;
}
const type = (field: HTMLInputElement, value: string) =>
  fireEvent.change(field, { target: { value } });
const shown = () =>
  within(screen.getByRole('list', { name: 'Suggestions' }))
    .getAllByRole('listitem')
    .map((x) => x.textContent);
const closed = () => expect(screen.queryByRole('list', { name: 'Suggestions' })).toBeNull();

beforeEach(() => {
  setLanguage('en');
  sent = [];
  // jsdom has no layout: without a size the list shows no lines.
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(600);
  Element.prototype.scrollIntoView = () => undefined;
  vi.spyOn(api, 'GET').mockResolvedValue({
    data: {
      items: [
        {
          request_id: 'r1',
          ts: '2026-12-15T10:00:00Z',
          user_id: 'me',
          command: 'save all',
          result: 'ok',
        },
      ],
      next_cursor: '',
    },
    response: new Response(),
  } as never);
  vi.spyOn(api, 'POST').mockImplementation(((_: string, o: { body: { command: string } }) => {
    sent.push(o.body.command);
    return Promise.resolve({
      data: { request_id: 'r2', ts: '2026-12-15T10:01:00Z', result: 'ok', ...o.body },
      response: new Response(),
    });
  }) as never);
});
afterEach(() => {
  vi.restoreAllMocks();
  resetBuffers();
  session.user.role = 'rcon_admin';
});

describe.each(['rcon_admin', 'member'])('text input of %s (CMD-015)', (role) => {
  beforeEach(() => {
    session.user.role = role;
  });

  it('takes command and player with Tab, shows the name and puts the value in', async () => {
    const field = await open();
    type(field, 'kic');
    expect(shown()).toEqual(['kickTab']);
    fireEvent.keyDown(field, { key: 'Tab' });
    expect(field.value).toBe('kick ');
    expect(shown()).toEqual(['Jonas7Tab', 'Joker23']);
    type(field, 'kick jok');
    fireEvent.keyDown(field, { key: 'Tab' });
    expect(field.value).toBe('kick 23 ');
    closed();
  });

  it('sends with Enter, unless the arrow keys chose a suggestion', async () => {
    const field = await open();
    type(field, 'ki');
    fireEvent.keyDown(field, { key: 'ArrowDown' });
    fireEvent.keyDown(field, { key: 'ArrowDown' });
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(field.value).toBe('kill');
    expect(sent).toEqual([]);
    type(field, 'ki');
    // Not prevented: the browser submits the form.
    expect(fireEvent.keyDown(field, { key: 'Enter' })).toBe(true);
    fireEvent.submit(field);
    await vi.waitFor(() => expect(sent).toEqual(['ki']));
  });

  it('closes the list on Escape; then arrow up gets the last own command', async () => {
    const field = await open();
    await screen.findByText('save all');
    type(field, 'ki');
    fireEvent.keyDown(field, { key: 'Escape' });
    closed();
    fireEvent.keyDown(field, { key: 'ArrowUp' });
    expect(field.value).toBe('save all');
  });

  it('names what is missing beside the text, never in it', async () => {
    const field = await open();
    type(field, 'kick');
    expect(document.getElementById(field.getAttribute('aria-describedby') ?? '')?.textContent).toBe(
      ' player [reason]',
    );
    expect(field.value).toBe('kick');
    fireEvent.submit(field);
    await vi.waitFor(() => expect(sent).toEqual(['kick']));
  });
});

describe.each(['rcon_admin', 'member'])('blocks of %s (CMD-015)', (role) => {
  beforeEach(() => {
    session.user.role = role;
    localStorage.clear();
  });
  afterEach(() => {
    session.user.id = 'me';
  });
  const pressed = (name: string) =>
    screen.getByRole('button', { name }).getAttribute('aria-pressed');
  const block = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });

  it('goes from block to block and sends the value of the player', async () => {
    await open();
    expect(pressed('Text')).toBe('true');
    fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
    fireEvent.focus(block('Command'));
    type(block('Command'), 'kick');
    fireEvent.keyDown(block('Command'), { key: ' ' });
    expect(document.activeElement).toBe(block('player'));
    expect(shown()).toEqual(['Jonas7Tab', 'Joker23']);
    // A required value is missing: neither key nor button sends.
    fireEvent.keyDown(block('player'), { key: 'Enter' });
    expect(screen.getByRole('button', { name: 'Send' })).toHaveProperty('disabled', true);
    fireEvent.keyDown(block('player'), { key: 'ArrowDown' });
    fireEvent.keyDown(block('player'), { key: 'Enter' });
    expect(sent).toEqual([]);
    expect(screen.getByRole('button', { name: /^player\s*Jonas\s*7$/ })).toBeTruthy();
    fireEvent.keyDown(block('reason'), { key: 'Enter' });
    await vi.waitFor(() => expect(sent).toEqual(['kick 7']));
    expect(block('Command').value).toBe('');
  });

  it('keeps the last kind for this user only', async () => {
    await open();
    fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
    cleanup();
    await open();
    expect(pressed('Blocks')).toBe('true');
    cleanup();
    session.user.id = 'other';
    await open();
    expect(pressed('Blocks')).toBe('false');
  });
});
