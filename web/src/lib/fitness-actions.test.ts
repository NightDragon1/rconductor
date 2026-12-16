// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';

// Fitness function actions (FB-24, D-301): no action as a text link. The
// CI runs the script itself (job web); this test shows that it finds every
// kind and passes on the project.
const script = 'scripts/fitness-actions.ts';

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
  tmp = mkdtempSync(join(tmpdir(), 'fitness-actions-'));
  for (const [name, text] of Object.entries(files)) {
    mkdirSync(dirname(join(tmp, name)), { recursive: true });
    writeFileSync(join(tmp, name), text);
  }
  return tmp;
}

describe('fitness function actions', () => {
  it('passes on the project', () => {
    const r = run();
    expect(r.out).toContain('actions ok');
    expect(r.status).toBe(0);
  });

  it('reports every action that looks like a link', () => {
    const root = project({
      'src/Bad.tsx': [
        'const a = <a onClick={go}>Delete</a>;',
        'const b = <button className="hover:underline" onClick={go}>Edit</button>;',
        'const c = <Button variant="quiet" className="text-accent underline">Edit</Button>;',
        "const d = <button className={cn('underline', x)}>Edit</button>;",
        'const e = <a role="button" onClick={go}>Edit</a>;',
        "const link = 'tap text-accent underline';",
        'const f = <button className={link} onClick={go}>Edit</button>;',
        'const g = <button className={`tap underline ${x}`}>Edit</button>;',
        'const h = <Button className={`${x} hover:underline`}>Edit</Button>;',
      ].join('\n'),
      'src/i18n/en.json': '{\n  "all": "All servers →"\n}\n',
    });
    const r = run(root);
    expect(r.status).toBe(1);
    for (const line of [
      'Bad.tsx:1',
      'Bad.tsx:2',
      'Bad.tsx:3',
      'Bad.tsx:4',
      'Bad.tsx:5',
      'Bad.tsx:7',
      'Bad.tsx:8',
      'Bad.tsx:9',
      'en.json:2',
    ]) {
      expect(r.out).toContain(line);
    }
  });

  it('lets links and plain buttons pass', () => {
    const root = project({
      'src/Good.tsx': [
        'const a = <a href="/x" className="underline">Docs</a>;',
        'const b = <Link to="/x" className="tap text-accent underline">Open</Link>;',
        'const c = <Button variant="secondary" onClick={go}>Edit</Button>;',
        '// <button className="underline"> in a comment',
        "const d = 'underline';",
        "const plain = 'tap font-mono';",
        'const e = <button className={plain}>Edit</button>;',
        'const f = <button className={`tap ${x} font-mono`}>Edit</button>;',
      ].join('\n'),
    });
    const r = run(root);
    expect(r.out).toContain('actions ok');
    expect(r.status).toBe(0);
  });
});
