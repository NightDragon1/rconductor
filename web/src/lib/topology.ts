// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The sizes of the topology in px (FB-15): one width for every node, the
// heights of panel, host and server cards, the gap between the rows, the
// gap of the servers in a column, and the gap between hosts, which shrinks
// from maxGap down to minGap before the row scrolls.
export const topologySizes = {
  nodeWidth: 240,
  panelHeight: 64,
  hostHeight: 104,
  serverHeight: 40,
  rowGap: 48,
  serverGap: 8,
  maxGap: 64,
  minGap: 16,
};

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
// below it and the servers of each host straight below their host (FB-15,
// UI-010). servers holds the number of servers per host in the order of
// the row; available is the width of the view. The result depends on
// these two only, so the same data always give the same picture; it is
// wider than the view when the row does not fit with the minimum gap.
export function layoutTopology(
  servers: number[],
  available: number,
  s = topologySizes,
): TopologyLayout {
  const n = servers.length;
  const w = s.nodeWidth;
  const free = n > 1 ? (available - n * w) / (n - 1) : 0;
  const gap = n > 1 ? Math.min(s.maxGap, Math.max(s.minGap, free)) : 0;
  const row = n * w + Math.max(0, n - 1) * gap;
  const width = Math.max(available, row, w);
  const mid = width / 2;
  const panel = { x: mid - w / 2, y: 0, width: w, height: s.panelHeight };
  const top = s.panelHeight + s.rowGap;
  const bus = s.panelHeight + s.rowGap / 2;
  const left = mid - row / 2;
  const lines: Line[] = [];
  let height = s.panelHeight;
  const hosts = servers.map((count, i) => {
    const box = { x: left + i * (w + gap), y: top, width: w, height: s.hostHeight };
    const cx = box.x + w / 2;
    // With one host the line runs straight down; with several it drops to
    // the bar, which joins the first and the last host.
    if (n > 1) lines.push({ x1: cx, y1: bus, x2: cx, y2: top });
    let y = top + s.hostHeight;
    const list: Box[] = [];
    for (let k = 0; k < count; k++) {
      const srv = { x: box.x, y: y + s.serverGap, width: w, height: s.serverHeight };
      lines.push({ x1: cx, y1: y, x2: cx, y2: srv.y });
      list.push(srv);
      y = srv.y + s.serverHeight;
    }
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
