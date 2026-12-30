// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { buildCommand, fromCatalog, type Command, type Param } from '@/lib/commandform';
import { readCommand, suggestCommands, suggestFor, type Suggestion } from '@/lib/commandinput';
import type { Player } from '@/lib/players';

// The input of the console as a chain of blocks (CMD-015, Design 11.2):
// the command, then one block per parameter. The text it stands for is
// built by the function the forms use too, so both ways send the same.

export const COMMAND = -1;

export interface Blocks {
  command?: Command;
  values: string[]; // in the order of the parameters, '' for none
  at: number | null; // the open block, COMMAND for the first, null for none
  draft: string; // what is typed in the open block
}

export const emptyBlocks: Blocks = { values: [], at: COMMAND, draft: '' };

const listed = (p?: Param) => p?.type === 'player' || p?.type === 'choice';
const paramAt = (b: Blocks) => (b.at === null ? undefined : b.command?.params[b.at]);
// The value of block i: what is typed there stands for the old value.
const valueAt = (b: Blocks, i: number) =>
  ((b.at === i && b.draft.trim()) || b.values[i] || '').trim();

// firstOpen is the first block without a value, null if all have one.
function firstOpen(command: Command, values: string[]): number | null {
  const i = command.params.findIndex((_, i) => !values[i]);
  return i < 0 ? null : i;
}

// readBlocks takes over a text, also one half typed. What no block can
// take stays as free text in the first one.
export function readBlocks(text: string, commands: Command[], players: Player[]): Blocks {
  const r = readCommand(text, commands, players);
  const { command } = r;
  if (!command || !fromCatalog(command) || r.rest)
    return { ...emptyBlocks, draft: text.trimStart() };
  const values = command.params.map((_, i) => (r.args[i] ?? '').trim());
  const typed = r.args[r.at] ?? '';
  const p = command.params[r.at];
  // A player or fixed value that can still go on stays open.
  const known = players.some((x) => x.value === typed) || p?.values?.includes(typed);
  if (typed && listed(p) && !known && suggestFor(p, typed, players).length > 0) {
    values[r.at] = '';
    return { command, values, at: r.at, draft: typed };
  }
  return { command, values, at: firstOpen(command, values), draft: '' };
}

// blocksText is the text a chain stands for. It ends with a space as long
// as the open block is empty, so that it reads as the same chain again.
export function blocksText(b: Blocks): string {
  if (!b.command || (b.at === COMMAND && b.draft)) return b.draft;
  const { params } = b.command;
  const text = buildCommand(
    b.command,
    Object.fromEntries(params.map((p, i) => [p.name, valueAt(b, i)])),
  );
  return b.at !== null && b.at !== COMMAND && !valueAt(b, b.at) ? `${text} ` : text;
}

// ready tells whether a chain can be sent: free text, or a command with
// every required value and no gap before a later one.
export function ready(b: Blocks): boolean {
  if (!b.command || (b.at === COMMAND && b.draft)) return b.draft.trim() !== '';
  const { params } = b.command;
  const last = params.findLastIndex((p, i) => !p.optional || !!valueAt(b, i));
  return params.every((_, i) => i > last || !!valueAt(b, i));
}

export function suggestBlock(b: Blocks, commands: Command[], players: Player[]): Suggestion[] {
  if (b.at === COMMAND) return suggestCommands(b.draft.trimStart(), commands);
  return suggestFor(paramAt(b), b.draft.trim(), players);
}

// setCommand puts a command into the first block and keeps the values of
// parameters both commands have.
export function setCommand(b: Blocks, command: Command): Blocks {
  const values = command.params.map((p) => {
    const i = b.command?.params.findIndex((o) => o.name === p.name && o.type === p.type) ?? -1;
    return b.values[i] ?? '';
  });
  return { command, values, at: firstOpen(command, values), draft: '' };
}

// close ends the open block with a value and goes on to the next one
// without. The first block closes only with a command of the catalog.
export function close(b: Blocks, value: string, commands: Command[]): Blocks {
  const v = value.trim();
  if (b.at === null) return b;
  if (b.at === COMMAND) {
    const c = commands.find((c) => fromCatalog(c) && c.path.toLowerCase() === v.toLowerCase());
    return c ? setCommand(b, c) : b;
  }
  if (!b.command || !v) return b;
  const values = b.values.with(b.at, v);
  return { ...b, values, at: firstOpen(b.command, values), draft: '' };
}

// open opens one block to change it and leaves the others alone. A value
// picked from a list stays until another one is there; a typed one can be
// typed on.
export function open(b: Blocks, i: number): Blocks {
  if (!b.command) return b;
  // What was typed in the block left behind stays its value.
  const values = b.command.params.map((_, n) => valueAt(b, n));
  if (i === COMMAND || listed(b.command.params[i])) return { ...b, values, at: i, draft: '' };
  return { ...b, at: i, draft: values[i] ?? '', values: values.with(i, '') };
}

// back leaves an empty block to the one before it; before the first one
// the chain is empty.
export function back(b: Blocks): Blocks {
  if (!b.command || b.at === COMMAND) return emptyBlocks;
  if (b.at === null) return open(b, b.command.params.length - 1);
  return open({ ...b, values: b.values.with(b.at, '') }, b.at - 1);
}

// spaceCloses tells whether a space ends the open block. It does not while
// the name of a player or a command can go on after it, and a last text
// takes the rest of the line.
export function spaceCloses(b: Blocks, players: Player[]): boolean {
  if (b.at === null || b.at === COMMAND) return true;
  const p = paramAt(b);
  if (p?.type === 'text' && b.at === (b.command?.params.length ?? 0) - 1) return false;
  const next = `${b.draft.trimStart().toLowerCase()} `;
  return p?.type !== 'player' || !players.some((x) => x.name.toLowerCase().startsWith(next));
}
