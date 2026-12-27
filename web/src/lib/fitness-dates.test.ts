// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';

// Fitness function dates (UI-001, FB-14, D-240): only src/lib/datetime.ts
// formats a date. The CI runs the script itself (job web); this test shows
// that it finds every kind of formatting and passes on the project.
const script = 'scripts/fitness-dates.ts';

function run(root?: string) {
  const r = spawnSync('node', [script, ...(root ? [root] : [])], { encoding: 'utf8' });
  return { status: r.status, out: r.stdout + r.stderr };
}

let tmp = '';
afterEach(() => {
  if (tmp) rmSync(tmp, { recursive: true, force: true });
  tmp = '';
});

function project(files: Record<string, string>) {
  tmp = mkdtempSync(join(tmpdir(), 'fitness-dates-'));
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(dirname(join(tmp, name)), { recursive: true });
    writeFileSync(join(tmp, name), text);
  }
  return tmp;
}

describe('fitness function dates', () => {
  it('passes on the project', () => {
    const r = run();
    expect(r.out).toContain('dates ok');
    expect(r.status).toBe(0);
  });

  it('reports every date formatting outside the formatter', () => {
    const root = project({
      'src/Bad.tsx': [
        "const a = new Date().toLocaleDateString('en');",
        "const b = new Date().toLocaleTimeString('en');",
        'const c = new Date().toLocaleString();',
        "const d = new Intl.DateTimeFormat('en').format(new Date());",
        "const e = Intl['DateTimeFormat'];",
        'const f = `${new Date().getHours()}:${new Date().getMinutes()}`;',
        'const g = new Date().getUTCFullYear();',
        'const h = new Date().toDateString();',
        'export const all = [a, b, c, d, e, f, g, h];',
      ].join('\n'),
      'src/i18n/en.json': '{ "at": "Since {{time, datetime}}" }',
      'src/i18n/de.json': '{ "at": "Seit {{time, relativetime}}" }',
      'src/lib/datetime.ts': 'export const ok = new Date().getHours();',
    });
    const r = run(root);
    expect(r.status).toBe(1);
    for (const want of [
      'src/Bad.tsx:1 toLocaleDateString',
      'src/Bad.tsx:2 toLocaleTimeString',
      'src/Bad.tsx:3 toLocaleString',
      'src/Bad.tsx:4 Intl.DateTimeFormat',
      'src/Bad.tsx:5 Intl.DateTimeFormat',
      'src/Bad.tsx:6 getHours',
      'src/Bad.tsx:6 getMinutes',
      'src/Bad.tsx:7 getUTCFullYear',
      'src/Bad.tsx:8 toDateString',
      'src/i18n/en.json',
      'src/i18n/de.json',
    ])
      expect(r.out).toContain(want);
    expect(r.out).not.toContain('dates src/lib/datetime.ts');
  });

  it('leaves wire formats, comments and strings alone', () => {
    const root = project({
      'src/Ok.ts': [
        '// toLocaleDateString in a comment',
        "const s = 'getHours';",
        'export const t = new Date().toISOString() + s + new Date().getTime();',
      ].join('\n'),
    });
    const r = run(root);
    expect(r.out).toContain('dates ok');
    expect(r.status).toBe(0);
  });
});
