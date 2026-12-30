// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { renderHook } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import {
  addCommands,
  addDelivery,
  addGap,
  addLogLines,
  addMessages,
  isRunning,
  marksOf,
  RUNNING_MS,
  bufferOwner,
  bufferWriter,
  newLines,
  prependTail,
  emptyBuffer,
  MAX_COMMANDS,
  MAX_LOG_LINES,
  MAX_MESSAGES,
  ownCommands,
  resetBuffers,
  updateBuffer,
  useBuffer,
  visible,
  type CmdBlock,
  type ConsoleBuffer,
} from './console';

const at = (s: number) => new Date(Date.UTC(2026, 10, 3, 12, 0, s)).toISOString();
const cmd = (id: string, s: number, user = 'me', extra: Partial<CmdBlock> = {}): CmdBlock => ({
  kind: 'cmd',
  id,
  ts: at(s),
  userId: user,
  command: `cmd ${id}`,
  result: 'ok',
  ...extra,
});

describe('console buffer', () => {
  it('merges the answer and the live event of one command (CMD-012)', () => {
    let b = addCommands(emptyBuffer, [cmd('a', 1, 'me', { response: 'done' })]);
    b = addCommands(b, [cmd('a', 1, 'me', { pseudonym: 'admin', role: 'rcon_admin' })]);
    expect(b.cmds).toHaveLength(1);
    expect(b.cmds[0]).toMatchObject({ response: 'done', pseudonym: 'admin' });
  });

  it('keeps commands and log lines apart in their limits (G3)', () => {
    let b = addCommands(
      emptyBuffer,
      Array.from({ length: MAX_COMMANDS + 5 }, (_, i) => cmd(`c${i}`, i)),
    );
    expect(b.cmds).toHaveLength(MAX_COMMANDS);
    expect(b.cmds[0]?.id).toBe('c5');
    for (let i = 0; i < 12; i++) {
      b = addLogLines(
        b,
        Array.from({ length: 50 }, (_, j) => `line ${i}-${j}`),
        at(2000 + i),
      );
    }
    expect(b.logs.reduce((n, l) => n + l.lines.length, 0)).toBe(MAX_LOG_LINES);
    expect(b.logs[0]?.lines[0]).toBe('line 2-0');
    // Logs never push commands out.
    expect(b.cmds).toHaveLength(MAX_COMMANDS);
  });

  it('shows the tracks and the filter (CMD-014)', () => {
    let b = addCommands(emptyBuffer, [
      cmd('a', 1, 'me'),
      cmd('b', 3, 'other', { pseudonym: 'mod' }),
    ]);
    b = addLogLines(b, ['joined'], at(2));
    const all = { own: true, others: true, logs: true, messages: true };
    expect(visible(b, all, '', 'me').map((x) => x.kind)).toEqual(['cmd', 'log', 'cmd']);
    expect(visible(b, { ...all, others: false }, '', 'me')).toHaveLength(2);
    expect(visible(b, { ...all, logs: false }, '', 'me')).toHaveLength(2);
    expect(visible(b, all, 'MOD', 'me').map((x) => x.id)).toEqual(['b']);
    expect(visible(b, all, 'joined', 'me').map((x) => x.kind)).toEqual(['log']);
  });
});

describe('input (CMD-015)', () => {
  it('walks the own commands newest first', () => {
    const b = addCommands(emptyBuffer, [
      cmd('a', 1, 'me', { command: 'list' }),
      cmd('b', 2, 'other', { command: 'say x' }),
      cmd('c', 3, 'me', { command: 'say hi' }),
      cmd('d', 4, 'me', { command: 'say hi' }),
    ]);
    expect(ownCommands(b, 'me')).toEqual(['say hi', 'list']);
  });
});

describe('earlier log lines (revision 2.4 candidate 20)', () => {
  it('puts only the lines before the overlap in front', () => {
    const b = addLogLines(emptyBuffer, ['c', 'd', 'e'], at(10));
    const after = prependTail(b, ['a', 'b', 'c', 'd']);
    expect(after.logs.flatMap((l) => l.lines)).toEqual(['a', 'b', 'c', 'd', 'e']);
    expect(Date.parse(after.logs[0]?.ts ?? '')).toBeLessThan(Date.parse(at(10)));
    // Nothing new: the buffer stays.
    expect(prependTail(after, ['a', 'b'])).toBe(after);
    // No overlap: all lines go in front.
    expect(prependTail(b, ['x', 'y']).logs.flatMap((l) => l.lines)).toEqual([
      'x',
      'y',
      'c',
      'd',
      'e',
    ]);
  });

  it('keeps the limit of log lines', () => {
    const b = addLogLines(
      emptyBuffer,
      Array.from({ length: MAX_LOG_LINES - 2 }, (_, i) => `n${i}`),
      at(5),
    );
    const after = prependTail(b, ['o1', 'o2', 'o3', 'o4']);
    const lines = after.logs.flatMap((l) => l.lines);
    expect(lines).toHaveLength(MAX_LOG_LINES);
    expect(lines.slice(0, 3)).toEqual(['o3', 'o4', 'n0']);
  });
});

describe('owner of the buffers (Design 6.3)', () => {
  const held = () => renderHook(() => useBuffer('s1')).result.current.logs.length;

  it('forgets everything when another user signs in', () => {
    bufferOwner('admin');
    updateBuffer('s1', (b) => addLogLines(b, ['op secret'], '2026-11-06T10:00:00Z'));
    expect(held()).toBe(1);
    bufferOwner('moderator');
    expect(held()).toBe(0);
  });

  it('forgets everything on signing out, also what arrives afterwards', () => {
    bufferOwner('admin');
    updateBuffer('s1', (b) => addLogLines(b, ['first'], '2026-11-06T10:00:00Z'));
    bufferOwner(undefined);
    expect(held()).toBe(0);
    updateBuffer('s1', (b) => addLogLines(b, ['late answer'], '2026-11-06T10:00:01Z'));
    bufferOwner('admin');
    expect(held()).toBe(0);
  });

  it('keeps the buffers of the same user', () => {
    bufferOwner('admin');
    updateBuffer('s1', (b) => addLogLines(b, ['mine'], '2026-11-06T10:00:00Z'));
    bufferOwner('admin');
    expect(held()).toBe(1);
    resetBuffers();
  });
});

describe('repeated log lines (#149)', () => {
  const buf = (lines: string[]) => addLogLines(emptyBuffer, lines, '2026-11-06T10:00:00Z');

  it('adds nothing when all lines are here', () => {
    expect(newLines(buf(['a', 'b', 'c']), ['b', 'c'])).toEqual([]);
    expect(newLines(buf(['a', 'b', 'c']), ['a', 'b', 'c'])).toEqual([]);
  });

  it('adds only what followed', () => {
    expect(newLines(buf(['a', 'b']), ['a', 'b', 'c', 'd'])).toEqual(['c', 'd']);
  });

  it('keeps lines that repeat in the log itself', () => {
    expect(newLines(buf(['x', 'x']), ['x', 'x', 'x'])).toEqual(['x']);
  });

  it('adds all lines after a gap or into an empty buffer', () => {
    expect(newLines(buf(['a']), ['y', 'z'])).toEqual(['y', 'z']);
    expect(newLines(emptyBuffer, ['y'])).toEqual(['y']);
  });
});

describe('bufferWriter (Design 6.3)', () => {
  const buffers = (server: string) => renderHook(() => useBuffer(server)).result.current;

  it('writes for the user who asked, not for the next one', () => {
    resetBuffers();
    bufferOwner('alice');
    const late = bufferWriter();
    late('s', (b) => ({ ...b, running: 1 }));
    expect(buffers('s').running).toBe(1);

    bufferOwner('bob');
    late('s', (b) => ({ ...b, running: 2 }));
    expect(buffers('s').running).toBeUndefined();

    // A later sign-in of the same user does not bring old answers back.
    bufferOwner('alice');
    late('s', (b) => ({ ...b, running: 3 }));
    expect(buffers('s').running).toBeUndefined();
    bufferOwner(undefined);
  });
});

describe('a command without an answer (#150)', () => {
  const block = (ts: string): CmdBlock => ({
    kind: 'cmd',
    id: '1',
    ts,
    command: 'list',
    result: 'error',
    reason: 'not_answered',
  });

  it('counts as running for a while, then as failed', () => {
    const at = Date.parse('2026-11-06T10:00:00Z');
    const b = block('2026-11-06T10:00:00Z');
    expect(isRunning(b, at + RUNNING_MS - 1)).toBe(true);
    expect(isRunning(b, at + RUNNING_MS)).toBe(false);
    expect(isRunning({ ...b, reason: 'timeout' }, at)).toBe(false);
  });
});

describe('log lines by number', () => {
  const ts = '2026-11-06T10:00:00Z';
  const lines = (b: ConsoleBuffer) => b.logs.flatMap((l) => l.lines);
  const held = (n: number) =>
    addDelivery(
      emptyBuffer,
      { lines: Array.from({ length: n }, () => 'tick'), first: 1, run: 'r' },
      ts,
    );

  it('keeps repeated lines after coming back (#157)', () => {
    const again = Array.from({ length: 50 }, () => 'tick');
    const b = addDelivery(held(50), { lines: again, first: 11, run: 'r', current: true }, ts);
    expect(lines(b)).toHaveLength(60);
    expect(b.logPos).toEqual({ run: 'r', last: 60 });
  });

  it('takes nothing twice from a repeated subscription (#149)', () => {
    const b = held(3);
    const same = addDelivery(b, { lines: ['tick'], first: 3, run: 'r', current: true }, ts);
    expect(lines(same)).toHaveLength(3);
  });

  it('marks a gap apart from the lines (K-6, UI-022)', () => {
    const b = addDelivery(held(3), { lines: ['n'], first: 9, run: 'r' }, ts);
    expect(lines(b).slice(-1)).toEqual(['n']);
    const marks = b.logs.filter((l) => l.gap !== undefined);
    expect(marks).toHaveLength(1);
    expect(marks[0]).toMatchObject({ gap: 5, lines: [] });
  });

  it('keeps a container line that reads like the mark a line (C261)', () => {
    const b = addDelivery(held(3), { lines: ['⋯ 5 lines omitted'], first: 9, run: 'r' }, ts);
    const marks = b.logs.filter((l) => l.gap !== undefined);
    expect(marks).toEqual([expect.objectContaining({ gap: 5, lines: [] })]);
    expect(lines(b).slice(-1)).toEqual(['⋯ 5 lines omitted']);
  });

  it('joins gaps that follow each other and counts a mark as one line (C261, G3)', () => {
    let b = addGap(held(3), 2, ts);
    b = addGap(b, 3, ts);
    expect(b.logs.filter((l) => l.gap !== undefined)).toEqual([
      expect.objectContaining({ gap: 5 }),
    ]);
    for (let i = 0; i < 300; i++) b = addLogLines(addGap(b, 1, ts), [`l${i}`, `m${i}`], ts);
    const size = b.logs.reduce((n, l) => n + (l.gap !== undefined ? 1 : l.lines.length), 0);
    expect(size).toBeLessThanOrEqual(MAX_LOG_LINES);
  });

  it('starts over with a new count, by text for a new subscription', () => {
    const b = addDelivery(
      held(2),
      { lines: ['tick', 'new'], first: 1, run: 's', current: true },
      ts,
    );
    expect(lines(b)).toEqual(['tick', 'tick', 'new']);
    expect(b.logPos).toEqual({ run: 's', last: 2 });
  });

  it('does not repeat lines after Clear (K-7)', () => {
    const cleared = { ...held(3), logs: [] };
    const b = addDelivery(cleared, { lines: ['tick'], first: 3, run: 'r', current: true }, ts);
    expect(lines(b)).toEqual([]);
  });
});

describe('earlier lines', () => {
  const ts = '2026-11-06T10:00:00Z';
  const lines = (b: ConsoleBuffer) => b.logs.flatMap((l) => l.lines);

  it('do not double a buffer the tail goes past (#154)', () => {
    const b = addLogLines(emptyBuffer, ['h1', 'h2', 'h3'], ts);
    const after = prependTail(b, ['e1', 'h1', 'h2', 'h3', 'n1']);
    expect(lines(after)).toEqual(['e1', 'h1', 'h2', 'h3']);
  });

  it('stay out of a full buffer (K-7)', () => {
    const full = Array.from({ length: MAX_LOG_LINES }, (_, i) => `l${i}`);
    const b = addLogLines(emptyBuffer, full, ts);
    expect(prependTail(b, ['x', 'y'])).toBe(b);
  });
});

// Display limits of the console in the browser: a change of a value must
// be deliberate.
it('keeps the console limits at 1000 commands, 500 log lines and 500 messages', () => {
  expect(MAX_MESSAGES).toBe(500);
  expect(MAX_COMMANDS).toBe(1000);
  expect(MAX_LOG_LINES).toBe(500);
});

describe('messages of the game server (PROT-004, CMD-014)', () => {
  const ts = '2026-12-15T10:00:00Z';
  const take = (b: ConsoleBuffer, first: number, lines: string[], omitted = 0, run = 'r') =>
    addMessages(b, { lines, first, run, omitted }, ts);
  const text = (b: ConsoleBuffer) =>
    b.msgs.flatMap((m) => (m.gap !== undefined ? [`gap ${m.gap}`] : m.lines));

  it('takes repeated texts by their numbers and nothing twice', () => {
    let b = take(emptyBuffer, 1, ['hi', 'hi']);
    b = take(b, 2, ['hi', 'hi']);
    expect(text(b)).toEqual(['hi', 'hi', 'hi']);
  });

  it('marks what was left out, on the way or by the limit', () => {
    let b = take(emptyBuffer, 1, ['a']);
    // Away for a while: 2 to 4 passed.
    b = take(b, 5, ['b']);
    expect(text(b)).toEqual(['a', 'gap 3', 'b']);
    // Left out over the limit, with and without a number of their own.
    b = take(b, 6, ['c'], 7);
    b = take(b, 16, ['d'], 9);
    expect(text(b).slice(3)).toEqual(['gap 7', 'c', 'gap 9', 'd']);
    // Only left out so far: one mark with those that follow.
    b = take(b, 17, [], 2);
    b = take(b, 17, ['e'], 1);
    expect(text(b).slice(-2)).toEqual(['gap 3', 'e']);
  });

  it('starts to count again with a new run', () => {
    expect(text(take(take(emptyBuffer, 9, ['a']), 1, ['b'], 0, 's'))).toEqual(['a', 'b']);
  });

  it('keeps the newest 500 and leaves logs and commands alone', () => {
    let b = addLogLines(emptyBuffer, ['log'], ts);
    for (let i = 0; i < 12; i++) {
      b = take(
        b,
        i * 50 + 1,
        Array.from({ length: 50 }, (_, j) => `m${i * 50 + j + 1}`),
      );
    }
    expect(text(b)).toHaveLength(500);
    expect(text(b)[0]).toBe('m101');
    expect(b.logs).toHaveLength(1);
  });

  it('are a track of their own, filtered line by line', () => {
    const b = take(addLogLines(emptyBuffer, ['log'], ts), 1, ['Jonas joined', 'Edda left']);
    const off = { own: true, others: true, logs: false, messages: false };
    expect(visible(b, off, '', 'me')).toEqual([]);
    const on = { ...off, messages: true };
    expect(visible(b, on, '', 'me').map((x) => x.kind)).toEqual(['msg']);
    expect(visible(b, on, 'edda', 'me')).toMatchObject([{ lines: ['Edda left'] }]);
  });
});

describe('marks on the scroll bar (CMD-013)', () => {
  const now = Date.parse(at(10_000));
  const failed: Partial<CmdBlock> = { result: 'error', reason: 'timeout' };

  it('stand at the share of the list, for commands only', () => {
    let b = addCommands(emptyBuffer, [cmd('a', 1), cmd('c', 3, 'other', failed)]);
    b = addLogLines(b, ['line'], at(2));
    const items = visible(b, { own: true, others: true, logs: true, messages: true }, '', 'me');
    // Lines at 0, 100 and 200 of 400 px, on a bar of 204 px: 200 px to go.
    expect(marksOf(items, (i) => i * 100, 400, 204, now)).toEqual([
      { index: 0, top: 0, command: 'cmd a', error: false },
      { index: 2, top: 100, command: 'cmd c', error: true },
    ]);
  });

  it('count as one below 4 px; of 1000 commands no failed one is lost', () => {
    const items = Array.from({ length: MAX_COMMANDS }, (_, i) =>
      cmd(`${i}`, i, 'me', i === 501 ? failed : {}),
    );
    const marks = marksOf(items, (i) => i * 16, 16_000, 404, now);
    expect(marks.length).toBeLessThanOrEqual(101);
    marks.slice(1).forEach((m, i) => {
      expect(m.top - (marks[i]?.top ?? 0)).toBeGreaterThanOrEqual(4);
    });
    expect(marks.filter((m) => m.error)).toMatchObject([{ index: 501 }]);
  });
});
