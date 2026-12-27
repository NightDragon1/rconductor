// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Fitness function dates (UI-001, FB-14, D-240): only src/lib/datetime.ts
// turns an instant into text. Every other source file under src/, tests
// included, is read as syntax (comments and strings do not count) for
// toLocale*String, toDateString and the like, Intl.DateTimeFormat or
// Intl.RelativeTimeFormat and the Date getters a format is composed of;
// no language file may format a date through i18next. Wire formats
// (toISOString, getTime) stay allowed. Optional argument: the directory of
// a project to check.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import ts from 'typescript';

const root = resolve(process.argv[2] ?? join(import.meta.dirname, '..'));
const src = join(root, 'src');
const formatter = join(src, 'lib', 'datetime.ts');

const methods = new Set([
  'toLocaleString',
  'toLocaleDateString',
  'toLocaleTimeString',
  'toDateString',
  'toTimeString',
  'toUTCString',
  'toGMTString',
  'getFullYear',
  'getYear',
  'getMonth',
  'getDate',
  'getDay',
  'getHours',
  'getMinutes',
  'getSeconds',
  'getUTCFullYear',
  'getUTCMonth',
  'getUTCDate',
  'getUTCDay',
  'getUTCHours',
  'getUTCMinutes',
  'getUTCSeconds',
]);
const intl = new Set(['DateTimeFormat', 'RelativeTimeFormat']);

const findings: string[] = [];

function check(file: string) {
  const sf = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true);
  const report = (n: ts.Node, what: string) => {
    const { line } = sf.getLineAndCharacterOfPosition(n.getStart());
    findings.push(`dates ${relative(root, file)}:${line + 1} ${what}`);
  };
  const visit = (n: ts.Node) => {
    // x.getHours, x?.toLocaleString
    if (ts.isPropertyAccessExpression(n)) {
      const name = n.name.text;
      if (methods.has(name)) report(n.name, name);
      if (intl.has(name) && n.expression.getText() === 'Intl') report(n, `Intl.${name}`);
    }
    // x['getHours'], Intl['DateTimeFormat']
    if (ts.isElementAccessExpression(n) && ts.isStringLiteralLike(n.argumentExpression)) {
      const name = n.argumentExpression.text;
      if (methods.has(name)) report(n, name);
      if (intl.has(name) && n.expression.getText() === 'Intl') report(n, `Intl.${name}`);
    }
    ts.forEachChild(n, visit);
  };
  visit(sf);
}

process.on('uncaughtException', (e) => {
  console.error('fitness dates:', e.message);
  process.exit(2);
});
const files = ts.sys
  .readDirectory(src, ['.ts', '.tsx', '.mts', '.cts'])
  .map((f) => resolve(f))
  .filter((f) => f !== formatter && !f.endsWith('.d.ts'));
for (const f of files) check(f);

// i18next formats dates in the text itself: {{at, datetime}}.
const dir = join(src, 'i18n');
for (const f of existsSync(dir) ? readdirSync(dir).filter((f) => f.endsWith('.json')) : []) {
  const lang = join(dir, f);
  readFileSync(lang, 'utf8')
    .split('\n')
    .forEach((l, i) => {
      if (/\{\{[^}]*,\s*(datetime|relativetime)/i.test(l))
        findings.push(`dates ${relative(root, lang)}:${i + 1} i18next date format`);
    });
}

for (const f of findings) console.log(`${f}: format dates with src/lib/datetime.ts`);
if (findings.length > 0) process.exit(1);
console.log(`dates ok (${files.length} files)`);
