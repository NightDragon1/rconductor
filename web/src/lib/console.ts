// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useSyncExternalStore } from 'react';

export type Result = 'ok' | 'denied' | 'error' | 'timeout';

// CmdBlock is one command with its answer (CMD-012).
export interface CmdBlock {
  kind: 'cmd';
  id: string; // request ID
  ts: string;
  userId?: string;
  pseudonym?: string;
  role?: string;
  command: string;
  response?: string; // foreign data (SEC-006)
  truncated?: boolean;
  result: Result;
  reason?: string;
  // What was wrong, e.g. the parameter (422): detail in English, code and
  // params for the text in the chosen language (NFR-007).
  code?: string;
  params?: Record<string, unknown>;
  detail?: string;
  retryAfter?: number; // seconds, for rate_limited
  local?: boolean; // known only to this tab: the panel refused it before the history
}

// LogBlock holds the log lines of one delivery (CMD-014, UI-009).
export interface LogBlock {
  kind: 'log';
  id: string;
  ts: string;
  lines: string[]; // foreign data (SEC-006)
  // gap: lines that passed meanwhile, shown as a mark of the panel apart from
  // the lines, so that no container line can pass for it; lines is empty.
  gap?: number;
}

// MsgBlock holds messages the game server sent unasked (PROT-004), kept and
// counted like log lines.
export interface MsgBlock extends Omit<LogBlock, 'kind'> {
  kind: 'msg';
}

export type Block = CmdBlock | LogBlock | MsgBlock;

// Limits per server (G3): commands and log lines are counted apart, so
// logs never push commands out.
export const MAX_COMMANDS = 1000;
export const MAX_LOG_LINES = 500;
export const MAX_MESSAGES = 500;

export interface ConsoleBuffer {
  cmds: CmdBlock[];
  logs: LogBlock[];
  msgs: MsgBlock[];
  loaded: boolean; // the first page of the history is in
  cursor?: string; // next older page of the history
  epoch?: number; // counts refills: an older page from before one is void
  running?: number; // commands to this server without an answer yet
  logPos?: { run: string; last: number }; // number of the newest line held
  msgPos?: { run: string; last: number }; // the same for the messages
}

// A delivery of log lines; first numbers its first line within run.
export interface LogDelivery {
  lines: string[];
  current?: boolean; // the last lines for a new subscription
  first?: number;
  run?: string;
}

export const emptyBuffer: ConsoleBuffer = { cmds: [], logs: [], msgs: [], loaded: false };

const byTime = (a: { ts: string }, b: { ts: string }) => Date.parse(a.ts) - Date.parse(b.ts);

// addCommands merges commands by request ID: the answer from the REST
// call and the live event of the same command become one block. The
// newest MAX_COMMANDS stay.
export function addCommands(buf: ConsoleBuffer, entries: CmdBlock[]): ConsoleBuffer {
  const map = new Map(buf.cmds.map((c) => [c.id, c]));
  for (const e of entries) {
    const old = map.get(e.id);
    // not_answered is the history of a command still running: it never
    // replaces a result that is here already.
    if (old && e.reason === 'not_answered' && old.reason !== 'not_answered') continue;
    const reason = e.result === 'ok' ? undefined : (e.reason ?? old?.reason);
    map.set(e.id, old ? { ...old, ...e, reason, response: e.response ?? old.response } : e);
  }
  const cmds = [...map.values()].sort(byTime).slice(-MAX_COMMANDS);
  return { ...buf, cmds };
}

// RUNNING_MS is how long the history's not_answered means "still running":
// past the time a command gets, nothing comes any more (#150).
export const RUNNING_MS = 15_000;

export function isRunning(b: CmdBlock, now: number): boolean {
  return b.reason === 'not_answered' && now - Date.parse(b.ts) < RUNNING_MS;
}

export type Tone = 'own' | 'others' | 'log' | 'message' | 'error';

// tone tells whose a block is, or that its command failed (CMD-013).
export function tone(b: Block, me: string | undefined, now: number): Tone {
  if (b.kind === 'log') return 'log';
  if (b.kind === 'msg') return 'message';
  if (b.result !== 'ok' && !isRunning(b, now)) return 'error';
  return b.userId === me ? 'own' : 'others';
}

let logSeq = 0;

// newLines returns the lines of a delivery that follow what the buffer
// holds: the panel repeats the last lines to every new subscription.
export function newLines(buf: ConsoleBuffer, lines: string[]): string[] {
  const held = buf.logs.flatMap((l) => l.lines);
  for (let n = Math.min(held.length, lines.length); n > 0; n--) {
    if (lines.slice(0, n).every((line, i) => line === held[held.length - n + i])) {
      return lines.slice(n);
    }
  }
  return lines;
}

// addDelivery takes the new lines of a delivery by their numbers; repeated
// lines stay apart that way (#157). Lines that passed meanwhile leave a mark.
// Without a count to go by the text decides.
export function addDelivery(buf: ConsoleBuffer, d: LogDelivery, ts: string): ConsoleBuffer {
  const { lines, first, run } = d;
  if (first === undefined || run === undefined) {
    return addLogLines(buf, d.current ? newLines(buf, lines) : lines, ts);
  }
  const last = first + lines.length - 1;
  const pos = buf.logPos;
  if (pos?.run !== run) {
    const fresh = d.current ? newLines(buf, lines) : lines;
    return { ...addLogLines(buf, fresh, ts), logPos: { run, last } };
  }
  const fresh = lines.slice(Math.max(0, pos.last + 1 - first));
  const gap = first > pos.last + 1;
  const marked = gap ? addGap(buf, first - pos.last - 1, ts) : buf;
  return { ...addLogLines(marked, fresh, ts), logPos: { run, last: Math.max(pos.last, last) } };
}

// addGap appends the mark of lines omitted at a gap (K-6, UI-022).
// Gaps that follow each other become one mark.
export function addGap(buf: ConsoleBuffer, omitted: number, ts: string): ConsoleBuffer {
  const last = buf.logs[buf.logs.length - 1];
  if (last?.gap !== undefined) {
    return { ...buf, logs: [...buf.logs.slice(0, -1), { ...last, gap: last.gap + omitted }] };
  }
  return {
    ...buf,
    logs: [...buf.logs, { kind: 'log', id: `log-${++logSeq}`, ts, lines: [], gap: omitted }],
  };
}

// addLogLines appends one delivery of log lines and drops the oldest
// lines over MAX_LOG_LINES.
export function addLogLines(buf: ConsoleBuffer, lines: string[], ts: string): ConsoleBuffer {
  if (lines.length === 0) return buf;
  const added: LogBlock = { kind: 'log', id: `log-${++logSeq}`, ts, lines };
  return { ...buf, logs: newest([...buf.logs, added], MAX_LOG_LINES) };
}

// newest drops the oldest lines over max.
function newest<B extends LogBlock | MsgBlock>(blocks: B[], max: number): B[] {
  const out = [...blocks];
  // A mark of a gap counts as one line (G3).
  const size = (l: B) => (l.gap !== undefined ? 1 : l.lines.length);
  let total = out.reduce((n, l) => n + size(l), 0);
  while (total > max && out.length > 0) {
    const first = out[0];
    if (!first) break;
    const drop = total - max;
    if (size(first) <= drop) {
      out.shift();
      total -= size(first);
    } else {
      out[0] = { ...first, lines: first.lines.slice(drop) };
      total -= drop;
    }
  }
  return out;
}

// addMessages takes a delivery of server.<id>.feed: a new subscription
// starts empty, so the count alone tells what is new. Messages left out,
// here or on the way, leave a mark.
export function addMessages(
  buf: ConsoleBuffer,
  d: { lines: string[]; first: number; run: string; omitted: number },
  ts: string,
): ConsoleBuffer {
  const pos = buf.msgPos?.run === d.run ? buf.msgPos.last : undefined;
  const fresh = pos === undefined ? d.lines : d.lines.slice(Math.max(0, pos + 1 - d.first));
  const gap = Math.max(d.omitted, pos === undefined ? 0 : d.first - pos - 1);
  const msgs = [...buf.msgs];
  const last = msgs[msgs.length - 1];
  if (gap > 0) {
    if (last?.gap !== undefined) msgs[msgs.length - 1] = { ...last, gap: last.gap + gap };
    else msgs.push({ kind: 'msg', id: `msg-${++logSeq}`, ts, lines: [], gap });
  }
  if (fresh.length > 0) msgs.push({ kind: 'msg', id: `msg-${++logSeq}`, ts, lines: fresh });
  return {
    ...buf,
    msgs: newest(msgs, MAX_MESSAGES),
    msgPos: { run: d.run, last: Math.max(pos ?? 0, d.first + d.lines.length - 1) },
  };
}

// prependTail puts earlier lines from logs.tail before the buffer. The tail
// holds what the buffer starts with, and it may go on past the end of the
// buffer (#154), so only what comes before that place goes in; the limit of
// MAX_LOG_LINES then keeps the newest lines (G3).
export function prependTail(buf: ConsoleBuffer, tail: string[]): ConsoleBuffer {
  const have = buf.logs.flatMap((l) => l.lines);
  const fits = (at: number) => {
    const n = Math.min(have.length, tail.length - at);
    return n > 0 && tail.slice(at, at + n).every((line, i) => line === have[i]);
  };
  let start = tail.findIndex((_, at) => fits(at));
  if (start < 0) start = tail.length;
  const room = Math.max(0, MAX_LOG_LINES - have.length);
  const earlier = room === 0 ? [] : tail.slice(0, start).slice(-room);
  if (earlier.length === 0) return buf;
  const first = buf.logs[0];
  const ts = new Date((first ? Date.parse(first.ts) : Date.now()) - 1).toISOString();
  return {
    ...buf,
    logs: [{ kind: 'log', id: `log-${++logSeq}`, ts, lines: earlier }, ...buf.logs],
  };
}

export interface Tracks {
  own: boolean;
  others: boolean;
  logs: boolean;
  messages: boolean;
}

// visible merges the shown tracks in time order and applies the filter
// to command, answer, user and log lines (CMD-014).
export function visible(
  buf: ConsoleBuffer,
  tracks: Tracks,
  filter: string,
  me: string | undefined,
): Block[] {
  const q = filter.trim().toLowerCase();
  const hit = (...parts: (string | undefined)[]) =>
    !q || parts.some((p) => p?.toLowerCase().includes(q));
  const cmds = buf.cmds.filter(
    (c) =>
      (c.userId === me ? tracks.own : tracks.others) && hit(c.command, c.response, c.pseudonym),
  );
  // Of a delivery only the lines that fit; a mark of a gap never does.
  const fitting = <B extends LogBlock | MsgBlock>(blocks: B[]) =>
    q
      ? blocks
          .map((b) => ({ ...b, lines: b.lines.filter((l) => hit(l)) }))
          .filter((b) => b.lines.length > 0)
      : blocks;
  const logs = tracks.logs ? fitting(buf.logs) : [];
  const msgs = tracks.messages ? fitting(buf.msgs) : [];
  return [...cmds, ...logs, ...msgs].sort(byTime);
}

// MARK_GAP is the least distance of two marks in px (Design 11.1).
export const MARK_GAP = 4;

export interface Mark {
  index: number; // of the block to go to
  top: number; // px on the bar
  command: string;
  error: boolean;
}

// marksOf places a mark for every command on a bar of the given height, at
// the share of the list where its line starts (CMD-013). Marks closer than
// MARK_GAP count as one, and a failed command goes first.
export function marksOf(
  items: Block[],
  start: (index: number) => number,
  total: number,
  height: number,
  now: number,
): Mark[] {
  const out: Mark[] = [];
  for (const [index, b] of items.entries()) {
    if (b.kind !== 'cmd') continue;
    const top = total > 0 ? (start(index) / total) * (height - MARK_GAP) : 0;
    const error = tone(b, undefined, now) === 'error';
    const last = out[out.length - 1];
    if (!last || top - last.top >= MARK_GAP) out.push({ index, top, command: b.command, error });
    else if (error && !last.error) {
      out[out.length - 1] = { index, top: last.top, command: b.command, error };
    }
  }
  return out;
}

// missingSlash reports whether the input lacks the leading "/" that every
// command of the server carries, as in games that take input without it
// as chat (CAT-005). The command text stays as typed; the console only
// shows a hint (CMD-015).
export function missingSlash(paths: string[], input: string): boolean {
  const q = input.trimStart();
  return (
    q !== '' && !q.startsWith('/') && paths.length > 0 && paths.every((p) => p.startsWith('/'))
  );
}

// ownCommands lists the caller's commands, newest first, without repeats
// in a row, for the arrow keys (CMD-015).
export function ownCommands(buf: ConsoleBuffer, me: string | undefined): string[] {
  const out: string[] = [];
  for (const c of [...buf.cmds].reverse()) {
    if (c.userId === me && out[out.length - 1] !== c.command) out.push(c.command);
  }
  return out;
}

// The buffers live per server for the life of the tab, so a switch
// between servers keeps both histories (CMD-001).
const buffers = new Map<string, ConsoleBuffer>();
const listeners = new Set<() => void>();

export function updateBuffer(server: string, f: (b: ConsoleBuffer) => ConsoleBuffer) {
  buffers.set(server, f(buffers.get(server) ?? emptyBuffer));
  for (const l of listeners) l();
}

export function useBuffer(server: string): ConsoleBuffer {
  return useSyncExternalStore(
    (l) => {
      listeners.add(l);
      return () => listeners.delete(l);
    },
    () => buffers.get(server) ?? emptyBuffer,
  );
}

// resetBuffers is for tests.
export function resetBuffers() {
  buffers.clear();
}

let owner: string | undefined;
let generation = 0;

// bufferOwner names the signed-in user. The buffers hold what this user may
// see, so they go before another user's page renders (Design 6.3).
export function bufferOwner(user: string | undefined) {
  if (user === owner) return;
  owner = user;
  generation += 1;
  buffers.clear();
}

// bufferWriter is updateBuffer for an answer that comes later: taken when a
// request starts, it writes nothing once another user owns the buffers. An
// answer can outlive the session it was asked for.
export function bufferWriter(): typeof updateBuffer {
  const asked = generation;
  return (server, f) => {
    if (asked === generation) updateBuffer(server, f);
  };
}
