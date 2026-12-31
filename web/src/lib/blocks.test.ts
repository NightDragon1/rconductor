// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import {
  back,
  blocksText,
  close,
  COMMAND,
  emptyBlocks,
  open,
  readBlocks,
  ready,
  spaceCloses,
  type Blocks,
} from './blocks';
import type { Command } from './commandform';
import { take } from './commandinput';
import type { Player } from './players';

// CMD-015: the same command as text and as blocks.
const kick: Command = {
  path: 'kick',
  description: 'Kick a player',
  params: [
    { name: 'player', type: 'player' },
    { name: 'reason', type: 'text', optional: true },
  ],
};
const ban: Command = {
  path: 'ban',
  description: 'Ban a player',
  params: [
    { name: 'player', type: 'player' },
    { name: 'minutes', type: 'number', optional: true },
    { name: 'reason', type: 'text', optional: true },
  ],
};
const mode: Command = {
  path: 'gamemode',
  description: 'Mode of a player',
  params: [
    { name: 'mode', type: 'choice', values: ['creative', 'survival'] },
    { name: 'player', type: 'player' },
  ],
};
const list: Command = { path: 'whitelist list', description: 'Who may join', params: [] };
const free: Command = { path: 'mod reload', description: '', params: [] };
const commands = [kick, ban, mode, list, free];
const players: Player[] = [
  { name: 'Mira Holt', value: 'Mira Holt' },
  { name: 'Mira', value: 'Mira' },
  { name: 'Jonas', value: '7', id: '7' },
];
const read = (text: string) => readBlocks(text, commands, players);
// put closes one block after the other, as a person fills the chain.
const put = (...values: string[]) =>
  values.reduce((b: Blocks, v) => close(b, v, commands), emptyBlocks);

describe('the command of a chain', () => {
  it.each([
    [['kick', 'Mira Holt'], 'kick Mira Holt'],
    [['kick', '7', 'spam in chat'], 'kick 7 spam in chat'],
    [['BAN', '7', '30', 'griefing'], 'ban 7 30 griefing'],
    [['gamemode', 'creative', 'Mira'], 'gamemode creative Mira'],
    [['whitelist list'], 'whitelist list'],
  ])('%j is %s, as typed', (values, text) => {
    expect(blocksText(put(...values)).trim()).toBe(text);
    expect(ready(put(...values))).toBe(true);
    // Over to text and back: the same chain.
    expect(read(blocksText(put(...values)))).toEqual(put(...values));
  });

  it('is the one the suggestions of the text give', () => {
    const jonas = { kind: 'player', label: 'Jonas', value: '7' } as const;
    const { text } = take(jonas, 'kick Jo', '', commands, players);
    expect(blocksText(put('kick', '7'))).toBe(text);
  });
});

describe('taking over a text', () => {
  it('keeps what is half typed in its block', () => {
    expect(read('kick Jo')).toMatchObject({ command: kick, at: 0, draft: 'Jo' });
    expect(read('gamemode crea')).toMatchObject({ command: mode, at: 0, draft: 'crea' });
    expect(read('ki')).toMatchObject({ at: COMMAND, draft: 'ki' });
    for (const text of ['kick Jo', 'gamemode crea', 'ki', 'kick ']) {
      expect(blocksText(read(text))).toBe(text);
    }
  });

  it('takes a name with a space as one', () => {
    expect(read('ban Mira Holt 30 x y').values).toEqual(['Mira Holt', '30', 'x y']);
  });

  it('leaves what no block takes as free text in the first one', () => {
    for (const text of [
      'gamemode creative Mira now',
      'mod reload x',
      'dump all',
      'whitelist list x',
    ]) {
      expect(read(text)).toEqual({ ...emptyBlocks, draft: text });
      expect(blocksText(read(text))).toBe(text);
      expect(ready(read(text))).toBe(true);
    }
  });
});

describe('sending', () => {
  it('waits for every required value', () => {
    expect(ready(emptyBlocks)).toBe(false);
    expect(ready(put('kick'))).toBe(false);
    expect(ready(put('gamemode', 'creative'))).toBe(false);
    expect(ready(put('kick', 'Mira'))).toBe(true);
  });

  it('never drops a value behind a gap without a word', () => {
    // The minutes are taken out, the reason still stands.
    const gap = { ...open(put('ban', '7', '30', 'spam'), 1), draft: '' };
    expect(ready(gap)).toBe(false);
  });
});

describe('changing one block', () => {
  const full = put('ban', '7', '30', 'spam');

  it('leaves the others alone', () => {
    expect(blocksText(close(open(full, 0), 'Mira', commands))).toBe('ban Mira 30 spam');
    expect(blocksText(close(open(full, 1), '5', commands))).toBe('ban 7 5 spam');
    // Opened and not touched: still the old value.
    expect(blocksText(open(full, 0))).toBe('ban 7 30 spam');
    expect(open(full, 1).draft).toBe('30');
  });

  it('keeps what is typed in the block it leaves', () => {
    const typed = { ...put('kick', '7'), draft: 'spam in chat' };
    const b = open(typed, 0);
    expect(b).toMatchObject({ at: 0, values: ['7', 'spam in chat'] });
    expect(blocksText(b)).toBe('kick 7 spam in chat');
  });

  it('keeps the values another command has too', () => {
    expect(blocksText(close(open(full, COMMAND), 'kick', commands))).toBe('kick 7 spam');
  });

  it('goes back from an empty block to the one before', () => {
    let b = back(put('kick', '7'));
    expect(b).toMatchObject({ at: 0, command: kick });
    b = back(b);
    expect(b).toMatchObject({ at: COMMAND, command: kick, values: ['', ''] });
    expect(back(b)).toEqual(emptyBlocks);
  });
});

describe('a space', () => {
  const typed = (b: Blocks, draft: string) => spaceCloses({ ...b, draft }, commands, players);

  it('closes a block, but not a name that can go on', () => {
    expect(typed(put('kick'), 'Mira')).toBe(false);
    expect(typed(put('kick'), 'Mira Holt')).toBe(true);
    expect(typed(put('kick'), 'Jonas')).toBe(true);
    expect(typed(put('ban', '7'), '30')).toBe(true);
  });

  it('is part of a text at the end', () => {
    expect(typed(put('kick', '7'), 'spam')).toBe(false);
    expect(typed(put('ban', '7', '30'), 'spam')).toBe(false);
  });
});
