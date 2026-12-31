// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, cleanup, fireEvent, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { playersOf } from '@/lib/players';
import { renderPage, setLanguage } from '@/test/render';
import { CommandInput } from './CommandInput';
import { MemberConsole } from './CommandsTab';

// What a player puts into a command (CMD-015, CMD-003): a value that is no
// single plain argument is offered nowhere. A space is fine (Design 11.2),
// and so is an ID, whatever the name beside it looks like (D-412).

vi.mock('@/api/session', () => ({
  useSession: () => ({
    data: { user: { id: 'me', role: 'member', pseudonym: 'Ada' }, ui: {} },
  }),
}));
vi.mock('@/api/live-servers', () => ({
  useServer: () => ({ id: 's1', name: 'main', status: 'connected' }),
}));
vi.mock('@/lib/live-context', () => ({ useTopic: () => undefined }));

const odd = ['x;quit', 'a|b', 'a&b', 'a"b', "a'b", 'a`b', 'a\\b', 'a\tb', '', ' '];
const entries = [
  ...odd.map((name) => ({ name, value: name })),
  { name: 'nobody', value: '' },
  { name: 'Mira Holt', value: 'Mira Holt' },
  { name: 'x;quit', id: '42', value: '42' },
];
const list = { available: true, stale: false, players: entries.map((e) => e.name), entries };
const commands = [
  {
    path: 'kick',
    description: 'Kick a player',
    params: [
      { name: 'player', type: 'player' as const },
      { name: 'reason', type: 'text' as const, optional: true },
    ],
  },
];

let text: string;
function Host() {
  const [value, setValue] = useState('');
  return (
    <CommandInput
      value={value}
      onChange={(v) => {
        text = v;
        setValue(v);
      }}
      walk={-1}
      onWalk={() => undefined}
      commands={commands}
      players={playersOf(list)}
      own={[]}
      busy={false}
      onSend={() => undefined}
      palette={null}
      user="me"
    />
  );
}

const field = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });
const offered = () =>
  within(screen.getByRole('list', { name: 'Suggestions' })).getAllByRole('button');
const type = (el: HTMLElement, value: string) => {
  act(() => el.focus());
  fireEvent.change(el, { target: { value } });
};
const phone = (is: boolean) =>
  vi.stubGlobal('matchMedia', () => ({
    matches: is,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
  }));
// The two that stay: the name with a space and the ID.
const expectOffer = () => {
  expect(offered()).toHaveLength(2);
  expect(offered()[0]?.textContent).toMatch(/^Mira Holt/);
  expect(offered()[1]?.textContent).toMatch(/^x;quit\s*42/);
};

beforeEach(() => {
  setLanguage('en');
  text = '';
  localStorage.clear();
  Element.prototype.scrollIntoView = () => undefined;
  vi.spyOn(api, 'GET').mockResolvedValue({ data: { items: [] } } as never);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('player values (F-186)', () => {
  it.each([
    ['text', false],
    ['text on a phone', true],
  ])('are offered in the %s only as one argument', async (_, isPhone) => {
    phone(isPhone);
    await renderPage(() => <Host />, []);
    for (const pick of [0, 1]) {
      type(field('Command'), 'kick ');
      expectOffer();
      fireEvent.mouseDown(offered()[pick] as HTMLElement);
      expect(text).toBe(['kick Mira Holt ', 'kick 42 '][pick]);
      type(field('Command'), '');
    }
  });

  it('are offered in the blocks only as one argument', async () => {
    await renderPage(() => <Host />, []);
    fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
    for (const pick of [0, 1]) {
      type(field('Command'), 'kick');
      fireEvent.keyDown(field('Command'), { key: 'Tab' });
      expectOffer();
      fireEvent.mouseDown(offered()[pick] as HTMLElement);
      expect(text.trim()).toBe(['kick Mira Holt', 'kick 42'][pick]);
      fireEvent.click(screen.getByRole('button', { name: 'Clear the input' }));
    }
  });

  it('go over from text to blocks as they were typed, none is put in', async () => {
    await renderPage(() => <Host />, []);
    for (const typed of ['kick a', 'kick x']) {
      type(field('Command'), typed);
      fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
      fireEvent.click(screen.getByRole('button', { name: 'Text' }));
      expect(field('Command').value.trim()).toBe(typed);
    }
  });

  it('are offered in the fields of the cards and to pick only as one argument', async () => {
    const { container } = await renderPage(
      () => <MemberConsole />,
      [
        [['allowed-commands', 's1'], { commands, player_pattern: '.+' }],
        [['players', 's1'], list],
        [['templates', 's1'], []],
        [['favorites'], []],
        [['servers'], []],
      ],
    );
    const options = [...container.querySelectorAll('datalist option')];
    expect(options.map((o) => o.getAttribute('value'))).toEqual(['Mira Holt', '42']);
    const card = screen.getByRole('form', { name: 'kick' });
    fireEvent.focus(within(card).getByLabelText(/^player/));
    const players = screen.getByRole('region', { name: 'Players online' });
    const free = within(players)
      .getAllByRole<HTMLButtonElement>('button')
      .filter((b) => !b.disabled);
    expect(free).toHaveLength(2);
    fireEvent.click(free[1] as HTMLElement);
    expect(within(card).getByLabelText<HTMLInputElement>(/^player/).value).toBe('42');
  });
});
