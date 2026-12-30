// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { buildCommand, fromCatalog, type Command, type Values } from '@/lib/commandform';
import { plainText } from '@/lib/foreign';
import type { Player } from '@/lib/players';

// The input of the console as text and as data (CMD-015, Design 11.2):
// which command of the catalog a text is, what stands for its parameters,
// what to suggest at the end of it and what is still missing. All of it is
// help only; the backend decides on every command.

export const MAX_SUGGESTIONS = 8;

export interface Reading {
  command?: Command;
  args: string[]; // as typed, in the order of the parameters
  at: number; // the parameter being typed, -1 for none
  rest: string; // what no parameter takes
}

const starts = (text: string, part: string) => text.toLowerCase().startsWith(part.toLowerCase());
const begins = (text: string, word: string) =>
  text.length === word.length ? starts(text, word) : starts(text, `${word} `);

// playerAt gives the player a text begins with. A name with a space counts
// as one: the longest that fits, or the whole text while such a name may
// still go on.
function playerAt(text: string, players: Player[]): string | undefined {
  if (/\s/.test(text) && players.some((p) => starts(p.name, text) || starts(p.value, text))) {
    return text;
  }
  const fits = players.flatMap((p) => [p.name, p.value]).filter((n) => n && begins(text, n));
  const longest = Math.max(0, ...fits.map((n) => n.length));
  return longest > 0 ? text.slice(0, longest) : undefined;
}

// readCommand takes a text apart, also one half typed. The last parameter
// of type text takes the rest of the line.
export function readCommand(text: string, commands: Command[], players: Player[]): Reading {
  const s = text.trimStart();
  const command = commands
    .filter((c) => begins(s, c.path))
    .sort((a, b) => b.path.length - a.path.length)[0];
  const out: Reading = { command, args: [], at: -1, rest: '' };
  if (!command) return { ...out, rest: s };
  let rest = s.slice(command.path.length);
  if (!fromCatalog(command) || command.params.length === 0) return { ...out, rest: rest.trim() };
  if (!rest) return out;
  rest = rest.trimStart();
  for (const [i, p] of command.params.entries()) {
    const last = i === command.params.length - 1;
    const arg =
      last && p.type === 'text'
        ? rest
        : ((p.type === 'player' ? playerAt(rest, players) : undefined) ?? rest.split(/\s/, 1)[0]);
    out.args.push(arg ?? '');
    rest = rest.slice(arg?.length ?? 0);
    if (!rest) return { ...out, at: i };
    rest = rest.trimStart();
  }
  return { ...out, rest };
}

export function valuesOf(r: Reading): Values {
  return Object.fromEntries((r.command?.params ?? []).map((p, i) => [p.name, r.args[i] ?? '']));
}

export interface Suggestion {
  kind: 'command' | 'player' | 'choice';
  value: string; // what goes into the command
  label: string;
  description?: string;
  id?: string;
  ping?: number;
}

const word = /[\p{L}\p{N}]+/gu;
const playerFits = (p: Player, q: string) =>
  starts(p.name, q) ||
  [...p.name.matchAll(word)].some((m) => starts(p.name.slice(m.index), q)) ||
  (!!p.id && starts(p.id, q.replace(/^#/, '')));

// suggestFor lists the values of a parameter that begin like q.
export function suggestFor(
  p: Command['params'][number] | undefined,
  q: string,
  players: Player[],
): Suggestion[] {
  if (p?.type === 'player') {
    return (
      players
        // Offered only as they are: a cleaned value would hit another player.
        .filter((x) => playerFits(x, q) && x.value !== q && plainText(x.value) === x.value)
        .map((x) => ({ kind: 'player', label: x.name, value: x.value, id: x.id, ping: x.ping }))
    );
  }
  if (p?.type === 'choice') {
    return (p.values ?? [])
      .filter((v) => starts(v, q) && v !== q)
      .map((v) => ({ kind: 'choice', label: v, value: v }));
  }
  return [];
}

// suggestCommands lists the commands whose path begins like q.
export function suggestCommands(q: string, commands: Command[]): Suggestion[] {
  if (!q) return [];
  return commands
    .filter((c) => starts(c.path, q) && c.path.length > q.length)
    .map((c) => ({ kind: 'command', label: c.path, value: c.path, description: c.description }));
}

// suggest completes the end of a text: the values of the parameter being
// typed and the commands that begin like it.
export function suggest(text: string, commands: Command[], players: Player[]): Suggestion[] {
  const r = readCommand(text, commands, players);
  return [
    ...(r.at >= 0
      ? suggestFor(r.command?.params[r.at], (r.args[r.at] ?? '').trimEnd(), players)
      : []),
    ...suggestCommands(text.trimStart(), commands),
  ];
}

// take puts a suggestion at the end of the text before the caret and keeps
// what follows it, less the rest of the word it replaces. A space comes
// after it if something can follow.
export function take(
  s: Suggestion,
  before: string,
  after: string,
  commands: Command[],
  players: Player[],
): { text: string; caret: number } {
  const r = readCommand(before, commands, players);
  let head: string;
  let typed: string;
  let more: boolean;
  if (s.kind === 'command' || !r.command) {
    const c = commands.find((x) => x.path === s.value);
    head = s.value;
    typed = before.trimStart();
    more = !c || !fromCatalog(c) || c.params.length > 0;
  } else {
    const name = r.command.params[r.at]?.name ?? '';
    head = buildCommand(r.command, { ...valuesOf(r), [name]: s.value });
    typed = r.args[r.at] ?? '';
    more = r.at < r.command.params.length - 1;
  }
  const tail = (
    starts(typed + after, s.value)
      ? after.slice(s.value.length - typed.length)
      : after.replace(/^\S+/, '')
  ).trimStart();
  if (more || tail) head += ' ';
  return { text: head + tail, caret: head.length };
}

// missing names what a command still needs after a text: optional
// parameters in brackets. It starts with a space if the text has none.
export function missing(text: string, commands: Command[], players: Player[]): string {
  const { command, args, at } = readCommand(text, commands, players);
  if (!command || (args.length > 0 && at < 0)) return '';
  if (at < 0 && text.trimStart().length > command.path.length) return '';
  const left = command.params.slice(at < 0 ? 0 : args[at] ? at + 1 : at);
  if (left.length === 0) return '';
  return (
    (/\s$/.test(text) ? '' : ' ') + left.map((p) => (p.optional ? `[${p.name}]` : p.name)).join(' ')
  );
}
