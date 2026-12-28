// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { spawnSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';

// Fitness function language (NFR-023): every language file there is, the
// texts of the source and the glossary. The first test is the check of the
// project; the others show that it finds each kind of fault.
function run(root?: string) {
  const r = spawnSync('node', ['scripts/fitness-language.ts', ...(root ? [root] : [])], {
    encoding: 'utf8',
  });
  return { status: r.status, out: r.stdout + r.stderr };
}

let tmp = '';
afterEach(() => {
  if (tmp) rmSync(tmp, { recursive: true, force: true });
  tmp = '';
});

const en = {
  nav: { console: 'Console', hello: 'Hello {{name}}' },
  users_one: '{{count}} user',
  users_other: '{{count}} users',
};
const de = {
  nav: { console: 'Konsole', hello: 'Hallo {{name}}' },
  users_one: '{{count}} Benutzer',
  users_other: '{{count}} Benutzer',
};
const page = [
  'export const Page = ({ t, k, n }) => (',
  '  <a title={t(\'users\', { count: n })} href="/fixed/path">',
  "    {t(`nav.${k}`)} · {n > 1 ? '···' : t('nav.hello')}",
  '  </a>',
  ');',
].join('\n');

function project(files: Record<string, unknown>) {
  tmp = mkdtempSync(join(tmpdir(), 'fitness-language-'));
  const all = {
    'src/i18n/en.json': en,
    'src/i18n/de.json': de,
    'glossary/de.json': { console: ['Konsole'], RCON: ['RCON'] },
    'src/Page.tsx': page,
    ...files,
  };
  for (const [name, text] of Object.entries(all)) {
    if (text === undefined) continue;
    mkdirSync(dirname(join(tmp, name)), { recursive: true });
    writeFileSync(join(tmp, name), typeof text === 'string' ? text : JSON.stringify(text));
  }
  return run(tmp);
}

describe('fitness function language', () => {
  it('passes on the project', () => {
    const r = run();
    expect(r.out).toContain('language ok (');
    expect(r.status).toBe(0);
  });

  it('passes with a complete second language', () => {
    expect(project({})).toEqual({ status: 0, out: 'language ok (de en; 1 files)\n' });
  });

  it.each<[string, Record<string, unknown>, string]>([
    [
      'a missing key',
      { 'src/i18n/de.json': { ...de, nav: { hello: 'Hallo {{name}}' } } },
      'de.json keys: nav.console is missing',
    ],
    [
      'a key English does not have',
      { 'src/i18n/de.json': { ...de, more: 'Mehr' } },
      'de.json keys: more is not in en.json',
    ],
    [
      'an empty text',
      { 'src/i18n/de.json': { ...de, users_one: ' ' } },
      'de.json keys: users_one is empty',
    ],
    [
      'a wrong placeholder',
      { 'src/i18n/de.json': { ...de, nav: { console: 'Konsole', hello: 'Hallo {{nam}}' } } },
      'de.json placeholders: nav.hello has nam, not name',
    ],
    [
      'a wrong term',
      { 'src/i18n/de.json': { ...de, nav: { console: 'Terminal', hello: 'Hallo {{name}}' } } },
      'de.json glossary: nav.console needs Konsole for console',
    ],
    [
      'a text above its budget',
      { 'length-budget.json': { 'nav.console': 6 } },
      'de.json length: nav.console has 7 characters, at most 6',
    ],
    [
      'a budget without its text',
      { 'length-budget.json': { 'nav.gone': 6 } },
      'length-budget.json: nav.gone is not in en.json',
    ],
    ['a missing glossary', { 'glossary/de.json': undefined }, 'glossary/de.json is missing'],
    [
      'a language without known plural forms',
      { 'src/i18n/xx.json': de },
      'xx.json no plural forms known',
    ],
    [
      'an unused key',
      { 'src/i18n/en.json': { ...en, old: 'Old' }, 'src/i18n/de.json': { ...de, old: 'Alt' } },
      'en.json unused: old',
    ],
  ])('reports %s', (_, files, want) => {
    const r = project(files);
    expect(r.out).toContain(want);
    expect(r.status).toBe(1);
  });

  // Design 10.4: the plural forms of each language after CLDR.
  it.each([
    ['de', 'one other'],
    ['hu', 'one other'],
    ['pl', 'one few many other'],
    ['cs', 'one few many other'],
    ['sk', 'one few many other'],
    ['fr', 'one many other'],
    ['it', 'one many other'],
    ['es', 'one many other'],
  ])('wants the plural forms of %s', (lng, forms) => {
    const r = project({
      'src/i18n/de.json': undefined,
      [`src/i18n/${lng}.json`]: { nav: de.nav },
      [`glossary/${lng}.json`]: {},
    });
    const missing = [...r.out.matchAll(/keys: users_(\w+) is missing/g)].map((m) => m[1]);
    expect(missing.sort()).toEqual(forms.split(' ').sort());
  });

  it('reports a fixed text wherever the interface shows it', () => {
    const r = project({
      'src/Bad.tsx': [
        'export const Bad = ({ on, n }) => (',
        '  <p title="Fixed title" className="not shown">',
        '    Fixed child',
        "    {on ? 'Fixed branch' : `${n} fixed template`}",
        "    {on && 'Fixed end'}",
        '  </p>',
        ');',
      ].join('\n'),
    });
    for (const want of [
      'src/Bad.tsx:2 fixed: Fixed title',
      'fixed: Fixed child',
      'src/Bad.tsx:4 fixed: Fixed branch',
      'src/Bad.tsx:4 fixed: fixed template',
      'src/Bad.tsx:5 fixed: Fixed end',
    ])
      expect(r.out).toContain(want);
    expect(r.out).not.toContain('not shown');
    expect(r.status).toBe(1);
  });
});
