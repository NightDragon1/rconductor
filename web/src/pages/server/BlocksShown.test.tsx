// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen } from '@testing-library/react';
import { useState } from 'react';
import { beforeEach, describe, expect, it } from 'vitest';
import type { Command } from '@/lib/commandform';
import { renderPage, setLanguage } from '@/test/render';
import { CommandInput } from './CommandInput';

// The blocks send what they show (CMD-015, Design 11.2).

const player = { name: 'player', type: 'player' as const };
const reason = { name: 'reason', type: 'text' as const, optional: true };
const commands: Command[] = [
  { path: 'kick', description: 'Kick a player', params: [player, reason] },
  { path: 'warn', description: 'Warn a player', params: [player, reason] },
  { path: 'list', description: 'List players', params: [] },
];
const players = [{ name: 'Mira Holt', value: 'Mira Holt' }];

let sent: string[];
function Host() {
  const [value, setValue] = useState('');
  return (
    <CommandInput
      value={value}
      onChange={setValue}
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
const field = (name: string) => screen.getByRole<HTMLInputElement>('textbox', { name });
const put = (name: string, value: string, key: string) => {
  act(() => field(name).focus());
  fireEvent.change(field(name), { target: { value } });
  fireEvent.keyDown(field(name), { key });
};
// chain is what the reader sees: the closed blocks.
const chain = () => screen.getByRole('group', { name: 'Command' }).textContent.replace(/^\s+/, '');

beforeEach(async () => {
  setLanguage('en');
  sent = [];
  localStorage.clear();
  Element.prototype.scrollIntoView = () => undefined;
  await renderPage(() => <Host />, []);
  fireEvent.click(screen.getByRole('button', { name: 'Blocks' }));
});

describe('another command with the values of the first one (F-188)', () => {
  beforeEach(() => {
    put('Command', 'kick', ' ');
    put('player', 'Mira Holt', ' ');
    put('reason', 'spam in chat', 'Tab');
    fireEvent.click(screen.getByRole('button', { name: 'kick' }));
  });

  it('shows the whole chain on the first Enter and sends it on the next', () => {
    put('Command', 'warn', 'Enter');
    expect(sent).toEqual([]);
    expect(chain()).toMatch(/^warnplayerMira Holtreasonspam in chat/);
    fireEvent.keyDown(field('Command'), { key: 'Enter' });
    expect(sent).toEqual(['warn Mira Holt spam in chat']);
  });

  it('does the same with the button', () => {
    act(() => field('Command').focus());
    fireEvent.change(field('Command'), { target: { value: 'warn' } });
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));
    expect(sent).toEqual([]);
    expect(chain()).toMatch(/^warnplayerMira Holtreasonspam in chat/);
    fireEvent.click(screen.getByRole('button', { name: 'Send' }));
    expect(sent).toEqual(['warn Mira Holt spam in chat']);
  });

  it('sends on the first Enter what already stands there', () => {
    put('Command', 'list', 'Enter');
    expect(sent).toEqual(['list']);
  });
});
