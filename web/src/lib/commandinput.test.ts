// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import type { Command } from './commandform';
import { missing, readCommand, suggest, take } from './commandinput';
import type { Player } from './players';

// The text input of the console (CMD-015, Design 11.2).

const commands: Command[] = [
  { path: 'players', description: 'List players', params: [] },
  {
    path: 'kick',
    description: 'Kick a player',
    params: [
      { name: 'player', type: 'player' },
      { name: 'reason', type: 'text', optional: true },
    ],
  },
  {
    path: 'ban',
    description: 'Ban a player',
    params: [
      { name: 'player', type: 'player' },
      { name: 'minutes', type: 'number', optional: true },
      { name: 'reason', type: 'text', optional: true },
    ],
  },
  { path: 'time', description: 'Tell the time', params: [] },
  {
    path: 'time set',
    description: 'Set the time',
    params: [{ name: 'time', type: 'choice', values: ['day', 'noon', 'night'] }],
  },
  { path: 'weather', description: '', params: [] },
];
const players: Player[] = [
  { name: 'Falkner', value: '0', id: '0', ping: 112 },
  { name: 'Mira Holt', value: '1', id: '1', ping: 38 },
  { name: 'Jonas', value: '7', id: '7' },
  { name: 'Joker', value: '23', id: '23' },
];
const names: Player[] = ['Steve', 'Mira Holt', 'Mira'].map((name) => ({ name, value: name }));

const labels = (text: string, list = players) => suggest(text, commands, list).map((s) => s.label);
const read = (text: string, list = names) => {
  const r = readCommand(text, commands, list);
  return { path: r.command?.path, args: r.args, at: r.at, rest: r.rest };
};

describe('suggestions for what is being typed', () => {
  it('commands whose path begins so', () => {
    expect(labels('ti')).toEqual(['time', 'time set']);
    expect(labels('TIME ')).toEqual(['time set']);
    expect(labels('')).toEqual([]);
    expect(labels('ime')).toEqual([]);
  });

  it('players by name, by the start of a word in it and by ID', () => {
    expect(labels('kick jo')).toEqual(['Jonas', 'Joker']);
    expect(labels('kick ho')).toEqual(['Mira Holt']);
    expect(labels('kick 2')).toEqual(['Joker']);
    expect(labels('kick #7')).toEqual(['Jonas']);
    expect(labels('kick ')).toEqual(['Falkner', 'Mira Holt', 'Jonas', 'Joker']);
    expect(labels('kick mira h')).toEqual(['Mira Holt']);
    expect(labels('kick okl')).toEqual([]);
  });

  it('fixed values; nothing for numbers, texts and without a player list', () => {
    expect(labels('time set n')).toEqual(['noon', 'night']);
    expect(labels('ban 7 ')).toEqual([]);
    expect(labels('kick 7 j')).toEqual([]);
    expect(labels('kick jo', [])).toEqual([]);
  });
});

describe('taking a suggestion', () => {
  const pick = (before: string, after = '') => {
    const s = suggest(before, commands, players)[0];
    if (!s) throw new Error(`nothing suggested for ${before}`);
    return take(s, before, after, commands, players);
  };

  it('puts the value in and a space only if something can follow', () => {
    expect(pick('ki')).toEqual({ text: 'kick ', caret: 5 });
    expect(pick('pla')).toEqual({ text: 'players', caret: 7 });
    expect(pick('kick jo')).toEqual({ text: 'kick 7 ', caret: 7 });
    expect(pick('time set d')).toEqual({ text: 'time set day', caret: 12 });
    expect(pick('wea')).toEqual({ text: 'weather ', caret: 8 });
  });

  it('keeps what stands behind the caret', () => {
    expect(pick('kick jo', 'nas spam in chat')).toEqual({
      text: 'kick 7 spam in chat',
      caret: 7,
    });
    expect(pick('ki', 'ck Steve')).toEqual({ text: 'kick Steve', caret: 5 });
  });
});

describe('what is missing', () => {
  const hint = (text: string) => missing(text, commands, players);

  it('names the parameters, optional ones in brackets', () => {
    expect(hint('ban')).toBe(' player [minutes] [reason]');
    expect(hint('ban ')).toBe('player [minutes] [reason]');
    expect(hint('ban 7')).toBe(' [minutes] [reason]');
    expect(hint('ban 7 ')).toBe('[minutes] [reason]');
    expect(hint('ban 7 10 ')).toBe('[reason]');
  });

  it('is empty when all is there or the command is unknown', () => {
    expect(hint('kick 7 spam in')).toBe('');
    expect(hint('time set day ')).toBe('');
    expect(hint('players')).toBe('');
    expect(hint('players ')).toBe('');
    expect(hint('weather clear')).toBe('');
    expect(hint('unknown x')).toBe('');
    expect(hint('')).toBe('');
  });
});

describe('reading a text', () => {
  it('keeps a player name with a space whole, the longest that fits', () => {
    expect(read('kick Mira Holt spam in chat')).toEqual({
      path: 'kick',
      args: ['Mira Holt', 'spam in chat'],
      at: 1,
      rest: '',
    });
    // Half typed: the name may still go on.
    expect(read('kick mira h')).toMatchObject({ args: ['mira h'], at: 0 });
    expect(read('kick Mira spam')).toMatchObject({ args: ['Mira', 'spam'], at: 1 });
  });

  it('takes the longest path and leaves over what no parameter takes', () => {
    expect(read('time set day')).toMatchObject({ path: 'time set', args: ['day'] });
    expect(read('time set day now')).toMatchObject({ args: ['day'], at: -1, rest: 'now' });
    expect(read('timer')).toMatchObject({ path: undefined, rest: 'timer' });
  });
});
