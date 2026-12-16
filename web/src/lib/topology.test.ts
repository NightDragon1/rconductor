// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import {
  agentOlder,
  layoutTopology,
  nodeHeight,
  topologySizes as s,
  type Box,
  type Column,
} from './topology';

const center = (b: Box) => b.x + b.width / 2;
const overlaps = (a: Box, b: Box) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

// nth is the i-th entry, which the test requires.
function nth<T>(list: T[], i: number): T {
  const v = list[i];
  if (v === undefined) throw new Error(`no entry ${i}`);
  return v;
}

// cols are hosts of three lines with the given number of servers of three
// lines each.
const cols = (counts: number[]): Column[] =>
  counts.map((n) => ({
    host: nodeHeight(3),
    servers: Array.from({ length: n }, () => nodeHeight(3)),
  }));

function boxes(l: ReturnType<typeof layoutTopology>): Box[] {
  return [l.panel, ...l.hosts.flatMap((h) => [h.box, ...h.servers])];
}

describe('layoutTopology (FB-15, UI-010)', () => {
  it('puts one host straight below the panel, without a cross bar', () => {
    const l = layoutTopology(cols([2]), 1000);
    const h = nth(l.hosts, 0);
    expect(center(h.box)).toBe(center(l.panel));
    expect(h.box.y).toBeGreaterThanOrEqual(l.panel.y + l.panel.height);
    // Every line runs straight down: no horizontal part.
    for (const line of l.lines) expect(line.x1).toBe(line.x2);
  });

  it.each([2, 3])('centres %i hosts in a row below the panel', (n) => {
    const l = layoutTopology(cols(Array.from({ length: n }, (_, i) => i + 1)), 1200);
    const xs = l.hosts.map((h) => center(h.box));
    expect((nth(xs, 0) + nth(xs, n - 1)) / 2).toBe(center(l.panel));
    // One row, left to right, all below the panel.
    for (const h of l.hosts) {
      expect(h.box.y).toBe(nth(l.hosts, 0).box.y);
      expect(h.box.y).toBeGreaterThanOrEqual(l.panel.y + l.panel.height);
    }
    for (let i = 1; i < n; i++) expect(nth(xs, i)).toBeGreaterThan(nth(xs, i - 1));
    // The bar joins the first and the last host only when there are several.
    expect(l.lines.some((x) => x.y1 === x.y2 && x.x1 !== x.x2)).toBe(true);
  });

  it.each([1, 2, 3])('keeps %i hosts and their servers apart, servers straight below', (n) => {
    const l = layoutTopology(cols(Array.from({ length: n }, () => 3)), 1200);
    const all = boxes(l);
    for (let i = 0; i < all.length; i++)
      for (let j = i + 1; j < all.length; j++)
        expect(overlaps(nth(all, i), nth(all, j))).toBe(false);
    for (const h of l.hosts) {
      expect(h.servers).toHaveLength(3);
      let top = h.box.y + h.box.height;
      for (const srv of h.servers) {
        expect(center(srv)).toBe(center(h.box));
        expect(srv.y).toBeGreaterThanOrEqual(top);
        top = srv.y + srv.height;
      }
    }
    for (const b of all) {
      expect(b.x).toBeGreaterThanOrEqual(0);
      expect(b.x + b.width).toBeLessThanOrEqual(l.width);
      expect(b.y + b.height).toBeLessThanOrEqual(l.height);
    }
  });

  // FB-22: the heights come from the data, a host with a warning line is
  // higher, a server without load lower; nothing overlaps at any of them.
  it.each([1, 2, 3])('keeps %i hosts apart at the heights of their lines (FB-22)', (n) => {
    const input: Column[] = Array.from({ length: n }, (_, i) => ({
      host: nodeHeight(i % 2 === 0 ? 3 : 4),
      servers: [nodeHeight(3), nodeHeight(2), nodeHeight(3)].slice(0, i + 1),
    }));
    for (const width of [0, 700, 1200]) {
      const l = layoutTopology(input, width);
      const all = boxes(l);
      for (let i = 0; i < all.length; i++)
        for (let j = i + 1; j < all.length; j++)
          expect(overlaps(nth(all, i), nth(all, j))).toBe(false);
      l.hosts.forEach((h, i) => {
        const want = nth(input, i);
        expect(h.box.height).toBe(want.host);
        expect(h.servers.map((b) => b.height)).toEqual(want.servers);
        expect(nth(h.servers, 0).y).toBe(h.box.y + h.box.height + s.serverGap);
      });
      for (const b of all) expect(b.y + b.height).toBeLessThanOrEqual(l.height);
      expect(layoutTopology(input, width)).toEqual(l);
    }
  });

  it('makes a node as high as its lines (FB-22)', () => {
    expect(nodeHeight(3)).toBeGreaterThan(nodeHeight(2));
    expect(nodeHeight(4) - nodeHeight(3)).toBe(nodeHeight(3) - nodeHeight(2));
  });

  it('narrows the gaps for many hosts down to the minimum, then scrolls', () => {
    const wide = layoutTopology(cols([1, 1, 1]), 1200);
    expect(wide.gap).toBe(s.maxGap);
    expect(wide.width).toBe(1200);
    // Four hosts in 1100 px: the gap shrinks and the row still fits.
    const tight = layoutTopology(cols([1, 1, 1, 1]), 1100);
    expect(tight.gap).toBeLessThan(s.maxGap);
    expect(tight.gap).toBeGreaterThan(s.minGap);
    expect(tight.width).toBe(1100);
    // Ten hosts do not fit: the minimum gap, wider than the view, it scrolls.
    const many = layoutTopology(cols(Array.from({ length: 10 }, () => 1)), 1100);
    expect(many.gap).toBe(s.minGap);
    expect(many.width).toBe(10 * s.nodeWidth + 9 * s.minGap);
    expect(many.width).toBeGreaterThan(1100);
    expect(center(many.panel)).toBe(many.width / 2);
  });

  it('is deterministic and needs no width to lay out', () => {
    expect(layoutTopology(cols([2, 0, 1]), 900)).toEqual(layoutTopology(cols([2, 0, 1]), 900));
    const none = layoutTopology(cols([1]), 0);
    expect(none.width).toBe(s.nodeWidth);
    expect(none.panel.x).toBe(0);
    expect(layoutTopology([], 500).hosts).toEqual([]);
  });
});

describe('agentOlder (FB-15)', () => {
  it.each([
    ['1.3.9', '1.4.0', true],
    ['v1.4.0', '1.4.1', true],
    ['0.9.0', '1.0.0', true],
    ['1.4.0-rc2', '1.4.0', true],
    ['1.4.0-rc2', '1.4.0-rc3', true],
    ['1.4.0', '1.4.0', false],
    ['1.5.0', '1.4.0', false],
    ['2.0.0', '1.4.0', false],
    ['1.4.0', '1.4.0-rc3', false],
    ['unknown', '1.4.0', false],
    ['1.0.0', 'dev', false],
    ['', '', false],
  ])('agent %s, panel %s: %s', (agent, panel, older) => {
    expect(agentOlder(agent, panel)).toBe(older);
  });
});
