// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Fitness function colors (UI-029, D-359): a color of the interface comes
// from the tokens in src/index.css. The strings of every source file under
// src/, tests left out, and its style sheets must not hold a hex value, a
// color function, a color name in a style or a class of Tailwind's own
// palette. In index.css only the declarations of the tokens and the gradient
// of the logo hold colors. Two grounds do not follow the design and are
// listed below. src/lib/fitness-colors.test.ts runs it. Optional argument:
// the directory of a project to check.
import { readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import ts from 'typescript';

const root = resolve(process.argv[2] ?? join(import.meta.dirname, '..'));
const src = join(root, 'src');

const names = 'white|black|red|orange|yellow|green|blue|purple|pink|gray|grey|cyan|magenta';
const palette =
  'white|black|slate|gray|zinc|neutral|stone|red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose';
const patterns = [
  /#(?:[0-9a-f]{8}|[0-9a-f]{6}|[0-9a-f]{3,4})(?![\w-])/gi,
  /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\(/gi,
  new RegExp(
    `(?<![\\w-])(?:bg|text|border(?:-[xytrbl])?|outline|ring|fill|stroke|from|via|to|decoration|shadow|accent|caret|divide)-(?:${palette})(?:-\\d+)?(?:/\\d+)?(?![\\w-])`,
    'g',
  ),
  new RegExp(`(?:color|background|fill|stroke)["']?\\s*[:=]\\s*["']?(?:${names})(?![\\w-])`, 'gi'),
];

// The veil behind a dialog darkens both designs, and a QR code needs its
// white ground to be read.
const allowed = new Set([
  'src/components/ui/dialog.tsx bg-black/60',
  'src/components/ui/sheet.tsx bg-black/60',
  'src/components/TwoFactorSetup.tsx bg-white',
]);

const findings: string[] = [];

function search(file: string, line: number, text: string) {
  const name = relative(root, file);
  for (const p of patterns)
    for (const [hit] of text.matchAll(p))
      if (!allowed.has(`${name} ${hit}`)) findings.push(`colors ${name}:${line} ${hit}`);
}

function checkSource(file: string) {
  const sf = ts.createSourceFile(file, readFileSync(file, 'utf8'), ts.ScriptTarget.Latest, true);
  const visit = (n: ts.Node) => {
    const at = () => sf.getLineAndCharacterOfPosition(n.getStart()).line + 1;
    if (ts.isStringLiteralLike(n) || ts.isTemplateHead(n) || ts.isTemplateMiddleOrTemplateTail(n)) {
      // style={{ color: 'red' }} and fill="red": the name goes along.
      const p = n.parent;
      const key = ts.isPropertyAssignment(p) || ts.isJsxAttribute(p) ? `${p.name.getText()}:` : '';
      search(file, at(), key + n.text);
    }
    ts.forEachChild(n, visit);
  };
  visit(sf);
}

function checkStyles(file: string) {
  const blank = (s: string) => s.replace(/[^\n]/g, ' ');
  let css = readFileSync(file, 'utf8').replace(/\/\*[\s\S]*?\*\//g, blank);
  if (relative(root, file) === join('src', 'index.css'))
    css = css.replace(/^\s*--[\w-]+:[^;]*;/gm, blank).replace(/\.logo-gradient \{[^}]*\}/, blank);
  css.split('\n').forEach((text, i) => search(file, i + 1, text));
}

for (const f of ts.sys.readDirectory(src, ['.ts', '.tsx', '.mts', '.cts']))
  if (!f.endsWith('.d.ts') && !/\.test\.tsx?$/.test(f)) checkSource(resolve(f));
for (const f of ts.sys.readDirectory(src, ['.css'])) checkStyles(resolve(f));

for (const f of findings) console.log(f);
if (findings.length > 0) {
  console.log('A color comes from the tokens in src/index.css (UI-029).');
  process.exitCode = 1;
} else console.log('colors ok');
