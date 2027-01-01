// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { Command } from '@/lib/commandform';
import { renderPage, setLanguage } from '@/test/render';
import { CommandInput } from './CommandInput';

// A command typed key by key into the blocks is the same command (CMD-015).

const player = { name: 'player', type: 'player' as const };
const commands: Command[] = [
  { path: 'whitelist add', description: 'Let a player in', params: [player] },
  {
    path: 'whitelist',
    description: 'Turn the list on or off',
    params: [{ name: 'action', type: 'choice', values: ['on', 'off', 'reload'] }],
  },
  {
    path: 'gamemode',
    description: 'Mode of a player',
    params: [{ name: 'mode', type: 'choice', values: ['creative', 'survival'] }, player],
  },
  {
    path: 'kick',
    description: 'Kick a player',
    params: [player, { name: 'reason', type: 'text', optional: true }],
  },
  {
    path: 'setaccesslevel',
    description: 'Access level of a player',
    params: [player, { name: 'level', type: 'choice', values: ['admin', 'none'] }],
  },
];
const players = ['Mira', 'Mira Holt'].map((name) => ({ name, value: name }));

let value: string;
let sent: string[];
function Host() {
  const [text, setText] = useState('');
  return (
    <CommandInput
      value={text}
      onChange={(v) => {
        value = v;
        setText(v);
      }}
      walk={-1}
      onWalk={() => undefined}
      commands={commands}
      players={players}
      own={[]}
      busy={false}
      onSend={(c) => sent.push(c)}
      palette={null}
      user="me"
    />
  );
}
// keys types like a person: into the field with the focus, a character only
// if its key was not taken.
const keys = (text: string) => {
  for (const key of text) {
    const el = document.activeElement as HTMLInputElement;
    expect(el.tagName).toBe('INPUT');
    if (fireEvent.keyDown(el, { key })) {
      fireEvent.change(el, { target: { value: el.value + key } });
    }
  }
};

beforeEach(async () => {
  setLanguage('en');
  value = '';
  sent = [];
  localStorage.clear();
  Element.prototype.scrollIntoView = () => undefined;
  await renderPage(() => <Host />, []);
  fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
  act(() => screen.getByRole('textbox', { name: 'Command' }).focus());
});

describe('typing into the blocks (F-190)', () => {
  it.each([
    'whitelist add Mira',
    'whitelist add Mira Holt',
    'whitelist add Nobody Here',
    'whitelist on',
    'whitelist on now',
    'gamemode creative Mira',
    'kick Mira spam in chat',
    'kick Nobody spam',
    'dump all',
  ])('%s gives and sends just that', (text) => {
    keys(text);
    expect(value.trim()).toBe(text);
    // What stands there is what goes out, on the first Enter.
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'Enter' });
    expect(sent).toEqual([text]);
  });

  it('keeps a value open that is none of the fixed ones, with all that follows', () => {
    keys('gamemode adventure Mira');
    expect(value).toBe('gamemode adventure Mira');
    expect(screen.getByRole<HTMLInputElement>('textbox', { name: 'mode' }).value).toBe(
      'adventure Mira',
    );
    // The player is still missing (Design 11.2).
    expect(screen.getByRole('button', { name: 'Send' })).toHaveProperty('disabled', true);
  });

  it('makes blocks of the longer command as well as of the shorter one', () => {
    const names = () =>
      [...screen.getByRole('group', { name: 'Command' }).querySelectorAll('small')].map(
        (x) => x.textContent,
      );
    keys('whitelist add Mi');
    expect(names()).toEqual(['player']);
    fireEvent.click(screen.getByRole('button', { name: 'Clear the input' }));
    keys('whitelist o');
    expect(names()).toEqual(['action']);
  });
});

// F-200: a name that waited for a longer one is done once none fits any
// more; what follows belongs to the next block.
describe('a value after a player', () => {
  const field = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });

  it.each(['setaccesslevel Mira admin', 'setaccesslevel Mira Holt admin'])(
    '%s gives and sends just that',
    (text) => {
      keys(text);
      expect(value.trim()).toBe(text);
      expect(field('level').value).toBe('admin');
      fireEvent.keyDown(document.activeElement as HTMLElement, { key: 'Enter' });
      expect(sent).toEqual([text]);
    },
  );

  it('waits as long as the longer name fits', () => {
    keys('setaccesslevel Mira H');
    expect(field('player').value).toBe('Mira H');
    keys('x');
    expect(field('level').value).toBe('Hx');
  });
});
