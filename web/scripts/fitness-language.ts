// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Fitness function language (NFR-023): checks every language file there is
// in src/i18n against en.json, without a change for a new one.
//
//   keys          the same keys as en.json, none missing, none more
//   placeholders  the same {{names}} in every text
//   plurals       the forms of the language, see categories
//   unused        no key without a use in src/; the codes of notices come
//                 from the panel, a Go test compares them (internal/web)
//   fixed         no text in the interface that is not from a key
//   glossary      the terms of glossary/<language>.json in every text whose
//                 English one has them
//   length        no text above its budget in length-budget.json (D-328)
//
// The budget holds the most characters for the narrow places, measured in
// the browser: the descriptions of pages, which stay on one line of a
// desktop (D-329), the navigation and the hints of search fields.
// A glossary file maps an English term to the words the language may use
// for it, for example { "Console": ["Konsole"], "RCON": ["RCON"] }. A term
// counts as a whole word of the English text, also with a plural s; of the
// words one must be part of the translation, so that an ending may follow.
// Upper and lower case do not matter. Optional argument: the directory of a
// project to check.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import ts from 'typescript';

const root = resolve(process.argv[2] ?? join(import.meta.dirname, '..'));
const src = join(root, 'src');

// The plural forms of each language after CLDR.
const categories: Record<string, string[]> = {
  en: ['one', 'other'],
  de: ['one', 'other'],
  hu: ['one', 'other'],
  pl: ['one', 'few', 'many', 'other'],
  cs: ['one', 'few', 'many', 'other'],
  sk: ['one', 'few', 'many', 'other'],
  fr: ['one', 'many', 'other'],
  it: ['one', 'many', 'other'],
  es: ['one', 'many', 'other'],
};
const form = /_(zero|one|two|few|many|other)$/;

const findings: string[] = [];

process.on('uncaughtException', (e) => {
  console.error('fitness language:', e.message);
  process.exit(2);
});

type Texts = Map<string, string>;

function read(file: string): Texts {
  const out: Texts = new Map();
  const walk = (v: unknown, path: string) => {
    if (typeof v === 'string') out.set(path, v);
    else for (const [k, x] of Object.entries(v as object)) walk(x, path ? `${path}.${k}` : k);
  };
  walk(JSON.parse(readFileSync(file, 'utf8')), '');
  return out;
}

const dir = join(src, 'i18n');
const languages = readdirSync(dir)
  .filter((f) => f.endsWith('.json'))
  .map((f) => f.slice(0, -'.json'.length));
const en = read(join(dir, 'en.json'));
const base = (key: string) => key.replace(form, '');
// A family is a text with plural forms; en.json has the form other of it.
const isPlural = (key: string) => form.test(key) && en.has(`${base(key)}_other`);

const budgetFile = join(root, 'length-budget.json');
const budget = existsSync(budgetFile)
  ? (JSON.parse(readFileSync(budgetFile, 'utf8')) as Record<string, number>)
  : {};
for (const key of Object.keys(budget))
  if (!en.has(key)) findings.push(`language length-budget.json: ${key} is not in en.json`);

const names = (text: string) =>
  [...text.matchAll(/\{\{\s*([^}]*?)\s*\}\}/g)].map((m) => m[1] ?? '').sort();

for (const lng of languages) {
  const report = (what: string) => findings.push(`language ${lng}.json ${what}`);
  const texts = read(join(dir, `${lng}.json`));
  const forms = categories[lng];
  if (!forms) {
    report('no plural forms known for this language');
    continue;
  }
  const want = new Set<string>();
  for (const key of en.keys())
    if (isPlural(key)) for (const f of forms) want.add(`${base(key)}_${f}`);
    else want.add(key);
  for (const key of want) if (!texts.has(key)) report(`keys: ${key} is missing`);
  for (const [key, text] of texts) {
    if (!want.has(key)) {
      report(`keys: ${key} is not in en.json`);
      continue;
    }
    if (!text.trim()) report(`keys: ${key} is empty`);
    const english = en.get(key) ?? en.get(`${base(key)}_other`) ?? '';
    if (names(text).join() !== names(english).join())
      report(`placeholders: ${key} has ${names(text).join(' ')}, not ${names(english).join(' ')}`);
    const length = [...text].length;
    const most = budget[key] ?? Infinity;
    if (length > most) report(`length: ${key} has ${length} characters, at most ${most}`);
  }
  if (lng === 'en') continue;
  const file = join(root, 'glossary', `${lng}.json`);
  if (!existsSync(file)) {
    report(`glossary: glossary/${lng}.json is missing`);
    continue;
  }
  const glossary = JSON.parse(readFileSync(file, 'utf8')) as Record<string, string[]>;
  for (const [term, words] of Object.entries(glossary)) {
    const inEnglish = new RegExp(`(?<![\\p{L}\\p{N}])${term}s?(?![\\p{L}\\p{N}])`, 'iu');
    for (const [key, text] of texts) {
      const english = en.get(key) ?? en.get(`${base(key)}_other`) ?? '';
      if (!inEnglish.test(english.replace(/\{\{.*?\}\}/g, ''))) continue;
      if (!words.some((w) => text.toLowerCase().includes(w.toLowerCase())))
        report(`glossary: ${key} needs ${words.join(' or ')} for ${term}`);
    }
  }
}

// The source: the texts it names and those it holds itself.
const literals = new Set<string>();
const patterns: RegExp[] = [];
// Attributes and properties the interface shows.
const shown = new Set([
  'aria-label',
  'title',
  'placeholder',
  'alt',
  'label',
  'description',
  'text',
]);
// Names of protocols are the same in every language.
const protocols = new Set(['tcp', 'udp']);
const words = (s: string) => /\p{L}{2,}/u.test(s) && !protocols.has(s.trim());
const quote = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

function check(file: string) {
  const sf = ts.createSourceFile(
    file,
    readFileSync(file, 'utf8'),
    ts.ScriptTarget.Latest,
    true,
    file.endsWith('x') ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  );
  const report = (n: ts.Node, text: string) => {
    const { line } = sf.getLineAndCharacterOfPosition(n.getStart());
    findings.push(`language ${relative(root, file)}:${line + 1} fixed: ${text.trim()}`);
  };
  // fixed reports the texts an expression can show: itself, the branches
  // of a condition, the parts of a template.
  const fixed = (e: ts.Expression | undefined) => {
    if (!e) return;
    if (ts.isStringLiteralLike(e)) {
      if (words(e.text)) report(e, e.text);
    } else if (ts.isTemplateExpression(e)) {
      const own = [e.head.text, ...e.templateSpans.map((s) => s.literal.text)].join(' ');
      if (words(own)) report(e, own);
    } else if (ts.isConditionalExpression(e)) {
      fixed(e.whenTrue);
      fixed(e.whenFalse);
    } else if (ts.isParenthesizedExpression(e)) fixed(e.expression);
    else if (ts.isBinaryExpression(e)) {
      const op = e.operatorToken.kind;
      if (op !== ts.SyntaxKind.AmpersandAmpersandToken) fixed(e.left);
      fixed(e.right);
    }
  };
  const visit = (n: ts.Node) => {
    if (ts.isStringLiteralLike(n)) literals.add(n.text);
    if (ts.isTemplateExpression(n) && n.head.text.includes('.'))
      patterns.push(
        new RegExp(
          `^${quote(n.head.text)}${n.templateSpans.map((s) => `.+${quote(s.literal.text)}`).join('')}$`,
        ),
      );
    if (ts.isJsxText(n) && words(n.text)) report(n, n.text);
    if (ts.isJsxExpression(n) && !ts.isJsxAttribute(n.parent)) fixed(n.expression);
    if (ts.isJsxAttribute(n) && shown.has(n.name.getText()) && n.initializer)
      fixed(
        ts.isJsxExpression(n.initializer)
          ? n.initializer.expression
          : (n.initializer as ts.StringLiteral),
      );
    ts.forEachChild(n, visit);
  };
  visit(sf);
}

const files = ts.sys
  .readDirectory(src, ['.ts', '.tsx'])
  .filter((f) => !/\.(test|d)\.tsx?$/.test(f) && !resolve(f).startsWith(join(src, 'test')));
for (const f of files) check(resolve(f));
for (const key of new Set([...en.keys()].map((k) => (isPlural(k) ? base(k) : k))))
  if (!key.startsWith('notice.') && !literals.has(key) && !patterns.some((p) => p.test(key)))
    findings.push(`language en.json unused: ${key}`);

for (const f of findings) console.log(f);
if (findings.length > 0) process.exit(1);
console.log(`language ok (${languages.join(' ')}; ${files.length} files)`);
