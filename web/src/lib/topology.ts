// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The sizes of the topology in px (FB-15): one width for every node, the
// height of the panel, one text line of a node, the gap between its lines
// and its padding with the border, the gap between the rows, the gap of
// the servers in a column, and the gap between hosts, which shrinks from
// maxGap down to minGap before the row scrolls. Below a host its trunk
// stands trunk px inside its left edge, the servers start indent px right
// of that edge and are narrow px narrower than the host (FB-25), so they
// stand out indent - narrow px on the right.
export const topologySizes = {
  nodeWidth: 300,
  panelHeight: 64,
  line: 20,
  lineGap: 2,
  frame: 18,
  rowGap: 48,
  serverGap: 8,
  maxGap: 64,
  minGap: 16,
  trunk: 20,
  indent: 44,
  narrow: 20,
};

// nodeHeight is the height of a host or server node with the given number
// of text lines (FB-22): the node follows its content.
export const nodeHeight = (lines: number, s = topologySizes) =>
  s.frame + lines * s.line + Math.max(0, lines - 1) * s.lineGap;

// Column is one host of the row: the height of its node and those of its
// servers, top down.
export type Column = { host: number; servers: number[] };

export type Box = { x: number; y: number; width: number; height: number };
export type Line = { x1: number; y1: number; x2: number; y2: number };

export type TopologyLayout = {
  width: number;
  height: number;
  gap: number;
  panel: Box;
  hosts: { box: Box; servers: Box[] }[];
  lines: Line[];
};

// layoutTopology places the panel on top, its hosts in one row centred
// below it and the servers of each host below their host as a comb: one
// trunk from the host down to its last server, one branch to each server
// (FB-15, FB-25, UI-010). columns holds the node heights of each host and its servers in
// the order of the row (FB-22); available is the width of the view. The result depends on
// these two only, so the same data always give the same picture; it is
// wider than the view when the row does not fit with the minimum gap.
export function layoutTopology(
  columns: Column[],
  available: number,
  s = topologySizes,
): TopologyLayout {
  const n = columns.length;
  const w = s.nodeWidth;
  // out is what the servers stand out right of their host; every column
  // keeps it, and the row keeps it on both sides to stay centred.
  const out = s.indent - s.narrow;
  const free = n > 1 ? (available - 2 * out - n * w) / (n - 1) - out : 0;
  const gap = n > 1 ? Math.min(s.maxGap, Math.max(s.minGap, free)) : 0;
  const row = n * w + Math.max(0, n - 1) * (gap + out);
  const width = Math.max(available, row + 2 * out, w + 2 * out);
  const mid = width / 2;
  const panel = { x: mid - w / 2, y: 0, width: w, height: s.panelHeight };
  const top = s.panelHeight + s.rowGap;
  const bus = s.panelHeight + s.rowGap / 2;
  const left = mid - row / 2;
  const lines: Line[] = [];
  let height = s.panelHeight;
  const hosts = columns.map((col, i) => {
    const box = { x: left + i * (w + gap + out), y: top, width: w, height: col.host };
    const cx = box.x + w / 2;
    // With one host the line runs straight down; with several it drops to
    // the bar, which joins the first and the last host.
    if (n > 1) lines.push({ x1: cx, y1: bus, x2: cx, y2: top });
    const stem = box.x + s.trunk;
    let y = top + col.host;
    const list: Box[] = [];
    for (const h of col.servers) {
      const srv = { x: box.x + s.indent, y: y + s.serverGap, width: w - s.narrow, height: h };
      const at = srv.y + h / 2;
      lines.push({ x1: stem, y1: at, x2: srv.x, y2: at });
      list.push(srv);
      y = srv.y + h;
    }
    const last = list[list.length - 1];
    if (last) lines.push({ x1: stem, y1: top + col.host, x2: stem, y2: last.y + last.height / 2 });
    height = Math.max(height, y);
    return { box, servers: list };
  });
  if (n === 1) lines.push({ x1: mid, y1: s.panelHeight, x2: mid, y2: top });
  if (n > 1) {
    lines.push({ x1: mid, y1: s.panelHeight, x2: mid, y2: bus });
    lines.push({ x1: left + w / 2, y1: bus, x2: left + row - w / 2, y2: bus });
  }
  return { width, height, gap, panel, hosts, lines };
}

// versionParts reads major, minor, patch and the pre-release of a version,
// a leading "v" ignored; undefined when it does not start with numbers.
function versionParts(v: string) {
  const m = /^v?(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?/.exec(v.trim());
  if (!m) return undefined;
  return { core: [Number(m[1]), Number(m[2]), Number(m[3])], pre: m[4] };
}

// agentOlder tells whether an agent runs an older version than the panel
// (FB-15): a pre-release is older than its release; versions without
// numbers, as "unknown" or "dev", are not compared.
export function agentOlder(agent: string, panel: string): boolean {
  const a = versionParts(agent);
  const p = versionParts(panel);
  if (!a || !p) return false;
  for (let i = 0; i < 3; i++) {
    const x = a.core[i] ?? 0;
    const y = p.core[i] ?? 0;
    if (x !== y) return x < y;
  }
  if (!a.pre) return false;
  if (!p.pre) return true;
  return a.pre.localeCompare(p.pre, 'en', { numeric: true }) < 0;
}
