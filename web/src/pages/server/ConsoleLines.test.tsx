// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { addGap, addLogLines, resetBuffers, updateBuffer } from '@/lib/console';
import { renderPage, setLanguage } from '@/test/render';
import { ConsoleTab } from './ConsoleTab';

// The lines of the console (CMD-012): one line per command, with a symbol
// for where it comes from, and the answer in it or below it.

const session = vi.hoisted(() => ({
  user: { id: 'me', role: 'rcon_admin', pseudonym: 'Ada' },
  ui: { server_admin: false, supporters_enabled: true, supporters_allowed: true },
}));
vi.mock('@/api/session', () => ({ useSession: () => ({ data: session }) }));
vi.mock('@/api/live-servers', () => ({
  useServer: () => ({ id: 's1', name: 'main', status: 'connected', agent_id: 'a1' }),
}));
vi.mock('@/lib/live-context', () => ({ useTopic: () => undefined }));

const phone = (matches: boolean) =>
  vi.stubGlobal(
    'matchMedia',
    vi.fn(() => ({ matches, addEventListener: vi.fn(), removeEventListener: vi.fn() })),
  );

const entry = (command: string, extra: object = {}) => ({
  request_id: command,
  ts: '2026-12-15T10:00:07Z',
  user_id: 'me',
  pseudonym: 'Ada',
  role: 'rcon_admin',
  command,
  result: 'ok',
  ...extra,
});

async function open(...items: object[]) {
  vi.spyOn(api, 'GET').mockResolvedValue({
    data: { items, next_cursor: '' },
    response: new Response(),
  } as never);
  await renderPage(
    () => <ConsoleTab />,
    [
      [['allowed-commands', 's1'], { commands: [], player_pattern: '' }],
      [['players', 's1'], { available: true, players: [] }],
      [['templates', 's1'], []],
      [['favorites'], []],
      [['servers'], []],
    ],
  );
}

const line = (command: string) => screen.findByRole('article', { name: command });
const rows = (n: number) => Array.from({ length: n }, (_, i) => `row ${i + 1}`).join('\n');

beforeEach(() => {
  setLanguage('en');
  phone(false);
  // jsdom has no layout: without a size the list shows no lines.
  vi.spyOn(Element.prototype, 'clientHeight', 'get').mockReturnValue(600);
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  resetBuffers();
});

describe('lines of the console (CMD-012)', () => {
  it('puts a one-line answer behind the command', async () => {
    await open(entry('loadBans', { response: 'Bans loaded (12)\n' }));
    const b = await line('loadBans');
    expect(b.textContent).toContain('loadBans → Bans loaded (12)');
  });

  it('puts an answer of several lines below, whole and with its spaces', async () => {
    await open(entry('players', { response: `#0   Falkner\n${rows(200)}` }));
    const b = await line('players');
    expect(b.textContent).not.toContain('→');
    const pre = b.querySelector('pre');
    expect(pre?.textContent).toBe(`#0   Falkner\n${rows(200)}`);
    expect(within(b).queryByRole('button', { name: /more lines/ })).toBeNull();
  });

  it('tells time, user and role at the symbol, the name only for others', async () => {
    await open(
      entry('list', { response: 'ok' }),
      entry('say hi', { user_id: 'mo', pseudonym: 'Mira', role: 'moderator' }),
    );
    const own = within(await line('list')).getByRole('img');
    expect(own.getAttribute('aria-label')).toMatch(
      /^Own command · 15 Dec 2026, \d\d:\d\d · Ada · RCON admin$/,
    );
    expect(own.getAttribute('title')).toBe(own.getAttribute('aria-label'));
    expect((await line('list')).textContent).not.toContain('Ada');
    const other = await line('say hi');
    expect(within(other).getByRole('img').getAttribute('aria-label')).toMatch(
      /^Command of Mira · 15 Dec 2026, \d\d:\d\d · Moderator$/,
    );
    expect(other.textContent).toContain('Mira say hi');
    expect(other.getAttribute('data-tone')).toBe('others');
  });

  it('shows the seconds, and no mark of success without an answer', async () => {
    await open(entry('save'));
    const b = await line('save');
    expect(b.querySelector('time')?.textContent).toMatch(/^\d\d:\d\d:07$/);
    // Nothing but the time and the command stands there.
    expect(b.textContent?.replace(/^\d\d:\d\d:07/, '').trim()).toBe('save');
  });

  it('says in words why a command failed when the game says nothing', async () => {
    await open(entry('list', { result: 'timeout', reason: 'timeout' }));
    const b = await line('list');
    expect(b.textContent).toContain('list → The server did not answer in time');
    expect(b.getAttribute('data-tone')).toBe('error');
  });

  it('keeps markup of the game text', async () => {
    await open(entry('motd', { response: '<b id="x">evil</b>' }));
    const b = await line('motd');
    expect(b.textContent).toContain('<b id="x">evil</b>');
    expect(b.querySelector('#x')).toBeNull();
  });

  it('gives every log line its own line, a gap stays apart', async () => {
    updateBuffer('s1', (b) =>
      addGap(addLogLines(b, ['one', 'two'], '2026-12-15T10:00:01Z'), 4, '2026-12-15T10:00:02Z'),
    );
    await open();
    const log = await screen.findByRole('region', { name: 'Log lines' });
    expect([...log.querySelectorAll('time')]).toHaveLength(2);
    expect(within(log).getByText('one')).toBeTruthy();
    expect(within(log).getByText('two')).toBeTruthy();
    expect(screen.getByRole('note').textContent).toBe('⋯ 4 lines omitted');
  });
});

describe('lines on a phone (CMD-012)', () => {
  it('shows three lines of a long answer and the rest on demand', async () => {
    phone(true);
    await open(entry('players', { response: rows(5) }), entry('short', { response: rows(4) }));
    const b = await line('players');
    const pre = () => b.querySelector('pre')?.textContent;
    expect(pre()).toBe(rows(3));
    fireEvent.click(within(b).getByRole('button', { name: '⋯ 2 more lines' }));
    expect(pre()).toBe(rows(5));
    fireEvent.click(within(b).getByRole('button', { name: 'Show less' }));
    expect(pre()).toBe(rows(3));
    // Four lines are shown whole.
    expect((await line('short')).querySelector('pre')?.textContent).toBe(rows(4));
  });

  it('shows time without seconds; user, role and copy after a tap', async () => {
    phone(true);
    await open(entry('list', { response: 'ok' }));
    const b = await line('list');
    expect(b.querySelector('time')?.textContent).toMatch(/^\d\d:\d\d$/);
    expect(within(b).queryByRole('button', { name: 'Copy the block' })).toBeNull();
    fireEvent.click(within(b).getByText('list'));
    expect(within(b).getByRole('button', { name: 'Copy the block' })).toBeTruthy();
    expect(b.textContent).toMatch(/15 Dec 2026, \d\d:\d\d · Ada · RCON admin/);
    fireEvent.click(within(b).getByText('list'));
    expect(within(b).queryByRole('button', { name: 'Copy the block' })).toBeNull();
  });
});
