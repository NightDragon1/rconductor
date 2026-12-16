// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
//
// Fitness function actions (FB-24, D-301): an action is a button, a target
// a link, and neither looks like the other. Every source file under src/,
// tests included, is read as syntax (comments do not count) for an <a>
// without href that reacts to a click, and for a <button> or <Button>
// styled as a link (underline, text-accent, also behind a variant such as
// hover:). The language file must not point with an arrow: a target is a
// text link without one. Optional argument: the directory of a project to
// check.
import { existsSync, readFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';
import ts from 'typescript';

const root = resolve(process.argv[2] ?? join(import.meta.dirname, '..'));
const src = join(root, 'src');
const linkStyle = new Set(['underline', 'text-accent']);

const findings: string[] = [];

function check(file: string) {
  const sf = ts.createSourceFile(
    file,
    readFileSync(file, 'utf8'),
    ts.ScriptTarget.Latest,
    true,
    ts.ScriptKind.TSX,
  );
  const report = (n: ts.Node, what: string) => {
    const { line } = sf.getLineAndCharacterOfPosition(n.getStart());
    findings.push(`actions ${relative(root, file)}:${line + 1} ${what}`);
  };
  // styled tells whether a string in a class expression is a link style.
  const styled = (n: ts.Node): boolean => {
    if (ts.isStringLiteralLike(n)) {
      return n.text.split(/\s+/).some((c) => linkStyle.has(c.slice(c.lastIndexOf(':') + 1)));
    }
    return ts.forEachChild(n, (c) => (styled(c) ? true : undefined)) ?? false;
  };
  const element = (tag: ts.JsxTagNameExpression, attrs: ts.JsxAttributes, n: ts.Node) => {
    const name = tag.getText(sf);
    const attr = (a: string) =>
      attrs.properties.find((p) => ts.isJsxAttribute(p) && p.name.getText(sf) === a) as
        ts.JsxAttribute | undefined;
    if (name === 'a' && attr('onClick') && !attr('href'))
      report(n, '<a> without href as an action');
    if (name === 'button' || name === 'Button') {
      const cls = attr('className')?.initializer;
      if (cls && styled(cls)) report(n, `<${name}> styled as a link`);
    }
  };
  const visit = (n: ts.Node) => {
    if (ts.isJsxOpeningElement(n) || ts.isJsxSelfClosingElement(n))
      element(n.tagName, n.attributes, n);
    ts.forEachChild(n, visit);
  };
  visit(sf);
}

process.on('uncaughtException', (e) => {
  console.error('fitness actions:', e.message);
  process.exit(2);
});
const files = ts.sys.readDirectory(src, ['.tsx', '.jsx']).map((f) => resolve(f));
for (const f of files) check(f);

const lang = join(src, 'i18n', 'en.json');
if (existsSync(lang)) {
  readFileSync(lang, 'utf8')
    .split('\n')
    .forEach((l, i) => {
      if (l.includes('→'))
        findings.push(`actions ${relative(root, lang)}:${i + 1} arrow in a text`);
    });
}

for (const f of findings) console.log(`${f}: an action is a button, a target a link without arrow`);
if (findings.length > 0) process.exit(1);
console.log(`actions ok (${files.length} files)`);
