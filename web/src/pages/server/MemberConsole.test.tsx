// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { resetBuffers } from '@/lib/console';
import { renderPage, setLanguage } from '@/test/render';
import { ConsoleTab } from './ConsoleTab';

const session = vi.hoisted(() => ({
  user: { id: 'me', role: 'member', pseudonym: 'Mo' },
  ui: { server_admin: false, supporters_enabled: true, supporters_allowed: true },
}));
vi.mock('@/api/session', () => ({ useSession: () => ({ data: session }) }));
vi.mock('@/api/live-servers', () => ({ useServer: () => ({ id: 's1', name: 'main' }) }));
const topics = vi.hoisted(() => new Set<string>());
vi.mock('@/lib/live-context', () => ({
  useTopic: (topic: string | undefined) => {
    if (topic) topics.add(topic);
  },
}));

const ok = (data: unknown) => ({ data, response: new Response() });
const refused = (status: number, problem: object) => ({
  error: problem,
  response: new Response(null, { status }),
});

// The history answers with an own command and, as if the backend failed
// to filter, one of the moderator's own supporter (ROLE-009).
const entries = [
  {
    request_id: 'r1',
    ts: '2026-12-15T10:00:00Z',
    user_id: 'me',
    command: 'say hi',
    response: 'Said hi',
    result: 'ok',
  },
  {
    request_id: 'r2',
    ts: '2026-12-15T10:01:00Z',
    user_id: 'sup',
    command: 'kick eve',
    response: 'Kicked eve',
    result: 'ok',
  },
];

const seed: [readonly unknown[], unknown][] = [
  [
    ['allowed-commands', 's1'],
    { commands: [{ path: 'say', description: 'Say', params: [] }], player_pattern: '' },
  ],
  [['players', 's1'], { available: true, players: [] }],
  [['templates', 's1'], []],
];

function page() {
  return renderPage(() => <ConsoleTab />, seed);
}

function send(command: string) {
  const input = screen.getByRole('textbox', { name: 'Command' });
  fireEvent.change(input, { target: { value: command } });
  fireEvent.click(screen.getByRole('button', { name: 'Send' }));
}

describe('member console (CMD-002, CMD-003 rev 2)', () => {
  let history: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    setLanguage('en');
    topics.clear();
    history = vi
      .spyOn(api, 'GET')
      .mockResolvedValue(ok({ items: entries, next_cursor: '' }) as never);
  });
  afterEach(() => {
    vi.restoreAllMocks();
    resetBuffers();
  });

  it('shows only answers to own commands, no live topic and no logs', async () => {
    await page();
    const console = screen.getByRole('region', { name: 'Console' });
    await within(console).findByText('Said hi');
    expect(console.textContent).not.toContain('kick eve');
    expect(console.textContent).not.toContain('Kicked eve');
    // The history is asked for the own commands only; no topic carries
    // commands of others or log lines.
    expect(history).toHaveBeenCalledWith(
      '/servers/{id}/history',
      expect.objectContaining({
        params: expect.objectContaining({ query: expect.objectContaining({ own: true }) }),
      }),
    );
    expect([...topics]).toEqual([]);
    // The tracks of the admin console are not there.
    expect(screen.queryByRole('button', { name: 'Logs' })).toBeNull();
    expect(screen.queryByRole('button', { name: "Others' commands" })).toBeNull();
  });

  it('shows the lines of the admin console in its list (CMD-012)', async () => {
    await page();
    const list = await screen.findByRole('list', { name: 'Answers to your own commands' });
    const line = within(within(list).getByRole('listitem')).getByRole('article', {
      name: 'say hi',
    });
    expect(line.textContent).toContain('say hi → Said hi');
    expect(line.getAttribute('data-tone')).toBe('own');
  });

  it('shows the answer to a command typed freely', async () => {
    vi.spyOn(api, 'POST').mockResolvedValue(
      ok({
        request_id: 'r3',
        ts: '2026-12-15T10:02:00Z',
        command: 'say yo',
        response: 'Said yo',
        result: 'ok',
      }) as never,
    );
    await page();
    send('say yo');
    await screen.findByText('Said yo');
  });

  it('tells a refusal in words, with the parameter, and asks for the list again', async () => {
    const post = vi.spyOn(api, 'POST');
    post.mockResolvedValueOnce(refused(403, { reason: 'not_in_list', request_id: 'x1' }) as never);
    post.mockResolvedValueOnce(
      refused(422, {
        reason: 'invalid',
        detail: 'parameter player: not a player name',
        request_id: 'x2',
      }) as never,
    );
    post.mockResolvedValueOnce(
      refused(403, { reason: 'wrapper_blocked', request_id: 'x3' }) as never,
    );
    post.mockResolvedValueOnce(refused(404, { reason: 'not_found', request_id: 'x4' }) as never);
    const { qc } = await page();
    const invalidate = vi.spyOn(qc, 'invalidateQueries');
    send('op eve');
    await screen.findByText('Not in your command list');
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['allowed-commands', 's1'] });
    send('whitelist add x y');
    await screen.findByText('(parameter player: not a player name)');
    expect(screen.getByText(/The command does not fit its fields/)).toBeTruthy();
    send('execute run op eve');
    await screen.findByText('This command is blocked for your role');
    // The assignment is gone: the next command is refused readably.
    send('say hi');
    await screen.findByText('This server is no longer yours to command');
  });

  it('tells the waiting time of the rate limit', async () => {
    vi.spyOn(api, 'POST').mockResolvedValue({
      error: { reason: 'rate_limited', request_id: 'x5' },
      response: new Response(null, { status: 429, headers: { 'Retry-After': '7' } }),
    } as never);
    await page();
    send('say hi');
    await screen.findByText('Too many commands. Try again in 7 s.');
  });

  it('completes the commands of the list and walks the own commands', async () => {
    await page();
    const input = screen.getByRole('textbox', { name: 'Command' });
    await screen.findByText('Said hi');
    fireEvent.focus(input);
    fireEvent.change(input, { target: { value: 'sa' } });
    const list = screen.getByRole('list', { name: 'Suggestions' });
    expect(within(list).getByRole('button').textContent).toContain('say');
    fireEvent.change(input, { target: { value: '' } });
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    await waitFor(() => expect((input as HTMLInputElement).value).toBe('say hi'));
  });
});

// A server admin of another area who is moderator on this server gets the
// console of his own commands here (ROLE-011, CMD-003 rev 2): the role on
// this server counts, not the highest role of the session.
describe('the role on this server decides the console', () => {
  beforeEach(() => {
    setLanguage('en');
    topics.clear();
    session.ui.server_admin = true;
    vi.spyOn(api, 'GET').mockResolvedValue(ok({ items: entries, next_cursor: '' }) as never);
  });
  afterEach(() => {
    session.ui.server_admin = false;
    vi.restoreAllMocks();
    resetBuffers();
  });

  it('a server admin elsewhere moderates here: own answers only, no live topic', async () => {
    await renderPage(
      () => <ConsoleTab />,
      [
        [
          ['allowed-commands', 's1'],
          {
            free_input: false,
            commands: [{ path: 'say', description: 'Say', params: [] }],
            player_pattern: '',
          },
        ],
        [['players', 's1'], { available: true, players: [] }],
        [['templates', 's1'], []],
      ],
    );
    const console = screen.getByRole('region', { name: 'Console' });
    await within(console).findByText('Said hi');
    expect(console.textContent).not.toContain('Kicked eve');
    expect([...topics]).toEqual([]);
    expect(screen.queryByRole('button', { name: "Others' commands" })).toBeNull();
  });
});
