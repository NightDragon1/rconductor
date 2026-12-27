// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';

// Fitness function colors (UI-029, D-359): this test is where the CI runs
// it, and shows that it finds a fixed color of every kind.
function run(root?: string) {
  const r = spawnSync('node', ['scripts/fitness-colors.ts', ...(root ? [root] : [])], {
    encoding: 'utf8',
  });
  return { status: r.status, out: r.stdout + r.stderr };
}

let tmp = '';
afterEach(() => {
  if (tmp) rmSync(tmp, { recursive: true, force: true });
  tmp = '';
});

function project(files: Record<string, string>) {
  tmp = mkdtempSync(join(tmpdir(), 'fitness-colors-'));
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(dirname(join(tmp, name)), { recursive: true });
    writeFileSync(join(tmp, name), text);
  }
  return tmp;
}

describe('fitness function colors', () => {
  it('passes on the project', () => {
    const r = run();
    expect(r.out).toBe('colors ok\n');
    expect(r.status).toBe(0);
  });

  it('reports every fixed color outside the tokens', () => {
    const r = run(
      project({
        'src/Bad.tsx': [
          'const a = <p className="bg-[#fb923c]" />;',
          "const b = <p style={{ color: 'red' }} />;",
          'const c = <p className={`p-2 text-red-500 ${a}`} />;',
          "const d = 'rgb(251, 146, 60)';",
          'const e = <svg fill="orange" />;',
          "const f = { x: 'hover:bg-white' };",
          "const g = '#abc';",
          'export const all = [a, b, c, d, e, f, g];',
        ].join('\n'),
        'src/index.css': [
          ':root { ',
          '  --warn: #fb923c;',
          '}',
          '.logo-gradient {',
          '  background-image: linear-gradient(90deg, #8b5cf6, #22d3ee);',
          '}',
          '.bad { color: #fb923c; }',
          '.worse { background: hsl(20 90% 50%); }',
        ].join('\n'),
        'src/other.css': '.x { --mine: #123456; }',
      }),
    );
    expect(r.status).toBe(1);
    expect(
      r.out
        .split('\n')
        .filter((l) => l.startsWith('colors '))
        .sort(),
    ).toEqual([
      'colors src/Bad.tsx:1 #fb923c',
      'colors src/Bad.tsx:2 color:red',
      'colors src/Bad.tsx:3 text-red-500',
      'colors src/Bad.tsx:4 rgb(',
      'colors src/Bad.tsx:5 fill:orange',
      'colors src/Bad.tsx:6 bg-white',
      'colors src/Bad.tsx:7 #abc',
      'colors src/index.css:7 #fb923c',
      'colors src/index.css:8 hsl(',
      'colors src/other.css:1 #123456',
    ]);
  });

  it('leaves tokens, comments, issue numbers and links alone', () => {
    const r = run(
      project({
        'src/Ok.tsx': [
          '// the ring was #fb923c, see #150',
          'const a = <a href="#details" className="bg-warn text-on-red border-control/50" />;',
          "export const b = [a, 'issue #1234567', 'var(--accent)'];",
        ].join('\n'),
      }),
    );
    expect(r.out).toBe('colors ok\n');
    expect(r.status).toBe(0);
  });
});
