// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import type { Page } from '@playwright/test';
import { stretched } from '../src/test/stretch';

// The layout check of the languages (NFR-023, D-353). One open page is
// measured in English and then, without a reload, in every other language.
//
//   level 3  always a fault: own text that is cut, overlaps other text or
//            stands outside its element or the window; a description of
//            a page on more than one line of a desktop (D-329)
//   level 2  to look at: a button, tab, link of the navigation, column head
//            or badge that wraps, grows in height or moves to another row,
//            or another number of cards per row

type Tree = { [key: string]: string | Tree };
const read = (file: string) => JSON.parse(readFileSync(file, 'utf8')) as Tree;

const budget = existsSync('length-budget.json')
  ? (read('length-budget.json') as Record<string, never>)
  : {};
const english = read('src/i18n/en.json');

// PSEUDO is the code of the pseudo language; no real language has it.
export const PSEUDO = 'xx';
export const texts: Record<string, Tree> = {
  en: english,
  ...Object.fromEntries(
    readdirSync('src/i18n')
      .filter((f) => /^[a-z]{2}\.json$/.test(f) && f !== 'en.json')
      .map((f) => [f.slice(0, 2), read(`src/i18n/${f}`)]),
  ),
  [PSEUDO]: stretched(english, budget),
};

export type Item = { kind: string; label: string; lines: number; height: number; row: number };
export type Measure = { faults: string[]; items: Item[] };

interface TestI18n {
  language: string;
  addResourceBundle(l: string, ns: string, texts: unknown, deep: boolean, over: boolean): void;
  changeLanguage(l: string): Promise<unknown>;
}

// speak switches the open page to a language and waits for the new layout.
export async function speak(page: Page, lng: string) {
  await page.evaluate(
    async ({ lng, texts }) => {
      const i18n = (globalThis as unknown as { rcdTestI18n: TestI18n }).rcdTestI18n;
      i18n.addResourceBundle(lng, 'translation', texts, true, true);
      // English over the marked English is no change of the language.
      if (i18n.language === lng) await i18n.changeLanguage('cimode');
      await i18n.changeLanguage(lng);
      await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    },
    { lng, texts: texts[lng] },
  );
}

export const spoken = (page: Page) =>
  page.evaluate(() => (globalThis as unknown as { rcdTestI18n: TestI18n }).rcdTestI18n.language);

// measure looks at the topmost dialog or menu, else at the page. Data of
// users, servers and agents stands in <bdi>, <code> or <pre> and may be cut
// with a tooltip (D-358); every other text is the panel's own.
export const measure = (page: Page): Promise<Measure> =>
  page.evaluate(() => {
    const layers = Array.from(document.querySelectorAll('[role=dialog],[role=menu]'));
    const root = layers.at(-1) ?? document.body;
    const faults = new Set<string>();
    const css = new Map<Element, CSSStyleDeclaration>();
    const style = (e: Element) => {
      const known = css.get(e);
      if (known) return known;
      const s = getComputedStyle(e);
      css.set(e, s);
      return s;
    };
    const short = (s: string) => s.replace(/\s+/g, ' ').trim().slice(0, 60);
    const scrolls = (v: string) => v === 'auto' || v === 'scroll';
    // layer is the nearest box out of the flow: a sticky bar covers what
    // scrolls below it.
    const layer = (e: Element | null): Element | null => {
      for (let p = e; p && p !== root; p = p.parentElement)
        if (/fixed|sticky|absolute/.test(style(p).position)) return p;
      return root;
    };
    type Piece = { text: string; r: DOMRect; layer: Element | null; own: boolean; node: Node };
    const pieces: Piece[] = [];
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const text = short(n.textContent ?? '');
      const el = n.parentElement;
      if (!text || !el || el.closest('script,style,option,svg')) continue;
      // Closed details, hidden parts and their contents.
      if (!el.checkVisibility({ visibilityProperty: true, opacityProperty: true })) continue;
      const box = el.getBoundingClientRect();
      if (box.width <= 1 || box.height <= 1) continue; // for screen readers only
      const own = !el.closest('bdi,code,pre');
      const range = document.createRange();
      range.selectNodeContents(n);
      const rects = Array.from(range.getClientRects()).filter((r) => r.width > 0);
      let reachable = false;
      let hidden = false;
      const say = (what: string) => {
        if (own) faults.add(`${what}: ${text}`);
      };
      let block: Element | null = el;
      while (
        block &&
        style(block).display.startsWith('inline') &&
        style(block).display === 'inline'
      )
        block = block.parentElement;
      for (const r of rects) {
        const b = (block ?? el).getBoundingClientRect();
        const own = scrolls(style(block ?? el).overflowX);
        if (!own && (r.right > b.right + 1.5 || r.left < b.left - 1.5)) say('outside its element');
      }
      for (let p: Element | null = el; p && p !== document.documentElement; p = p.parentElement) {
        const ps = style(p);
        const b = p.getBoundingClientRect();
        if (b.width <= 1 || b.height <= 1) hidden = true;
        if (scrolls(ps.overflowX)) reachable = true;
        for (const r of rects) {
          if (
            /hidden|clip/.test(ps.overflowX) &&
            !reachable &&
            (r.right > b.right + 1.5 || r.left < b.left - 1.5)
          )
            say('cut');
          // Lines below the edge of a box without scrolling are cut too.
          if (
            /hidden|clip/.test(ps.overflowY) &&
            !scrolls(ps.overflowY) &&
            !reachable &&
            r.bottom > b.bottom + 3
          )
            say('cut');
        }
        if (scrolls(ps.overflowY)) reachable = true;
        if (p === root) break;
      }
      if (hidden) continue;
      if (!reachable)
        for (const r of rects)
          if (r.right > window.innerWidth + 1 || r.left < -1) say('outside the window');
      for (const r of rects) {
        // Only what the boxes around it let through can cover other text.
        let { left, right, top, bottom } = r;
        for (let p: Element | null = el; p && p !== document.body; p = p.parentElement) {
          const b = p.getBoundingClientRect();
          if (style(p).overflowX !== 'visible') {
            left = Math.max(left, b.left);
            right = Math.min(right, b.right);
          }
          if (style(p).overflowY !== 'visible') {
            top = Math.max(top, b.top);
            bottom = Math.min(bottom, b.bottom);
          }
        }
        if (right - left > 1 && bottom - top > 1)
          pieces.push({
            text,
            r: new DOMRect(left, top, right - left, bottom - top),
            layer: layer(el),
            own,
            node: n,
          });
      }
    }
    // Texts over each other, at least one of them the panel's own.
    pieces.sort((a, b) => a.r.top - b.r.top);
    pieces.forEach((a, i) => {
      for (let j = i + 1; j < pieces.length; j++) {
        const b = pieces[j];
        if (!b || b.r.top >= a.r.bottom - 4) break;
        if (a.node === b.node || a.layer !== b.layer || !(a.own || b.own)) continue;
        const w = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
        const h = Math.min(a.r.bottom, b.r.bottom) - b.r.top;
        if (w > 2 && h > 4) faults.add(`overlap: ${a.text} | ${b.text}`);
      }
    });
    // The description of a page stays on one line on a desktop (D-329).
    for (const e of Array.from(root.querySelectorAll('[data-page-description]'))) {
      const range = document.createRange();
      range.selectNodeContents(e);
      const tops = new Set(Array.from(range.getClientRects()).map((r) => Math.round(r.top)));
      if (window.innerWidth >= 1024 && tops.size > 1)
        faults.add(`description on ${tops.size} lines: ${short(e.textContent ?? '')}`);
    }
    // The chosen option of a select and the hint of an empty field.
    const pen = document.createElement('canvas').getContext('2d');
    for (const e of Array.from(
      root.querySelectorAll('select,input[placeholder],textarea[placeholder]'),
    )) {
      const field = e as HTMLInputElement | HTMLSelectElement;
      const s = style(e);
      const text =
        field instanceof HTMLSelectElement
          ? (field.selectedOptions[0]?.text ?? '')
          : field.value
            ? ''
            : field.placeholder;
      if (!text || !pen || e.getBoundingClientRect().width <= 1 || e.matches('textarea')) continue;
      pen.font = `${s.fontWeight} ${s.fontSize} ${s.fontFamily}`;
      const arrow = field instanceof HTMLSelectElement && s.appearance !== 'none' ? 18 : 0;
      const room = e.clientWidth - parseFloat(s.paddingLeft) - parseFloat(s.paddingRight) - arrow;
      if (pen.measureText(text).width > room + 1.5) faults.add(`cut in its field: ${short(text)}`);
    }
    const kinds: [string, string][] = [
      ['tab', '[role=tab]'],
      ['navigation', 'nav a, nav button'],
      ['button', 'button:not([role=tab]), a.inline-flex'],
      ['column', 'th'],
      ['badge', '[class*="rounded"][class*="text-hint"]'],
      ['card', '[role=article], article'],
    ];
    const seen = new Set<Element>();
    const items: Item[] = [];
    for (const [kind, selector] of kinds)
      for (const e of Array.from(root.querySelectorAll(selector))) {
        const r = e.getBoundingClientRect();
        if (seen.has(e) || r.width <= 1 || r.height <= 1) continue;
        seen.add(e);
        const range = document.createRange();
        range.selectNodeContents(e);
        const tops: number[] = [];
        if (kind !== 'card')
          for (const l of Array.from(range.getClientRects()))
            if (l.height > 4 && !tops.some((t) => Math.abs(t - l.top) < 8)) tops.push(l.top);
        // row: how many of the brothers before it stand beside it.
        const before = Array.from(e.parentElement?.children ?? []).slice(
          0,
          Array.from(e.parentElement?.children ?? []).indexOf(e),
        );
        const row = before.filter((b) => {
          const q = b.getBoundingClientRect();
          return q.width > 1 && q.top < r.bottom - 2 && q.bottom > r.top + 2;
        }).length;
        items.push({
          kind,
          label: short(e.getAttribute('aria-label') ?? e.textContent ?? ''),
          lines: tops.length,
          height: Math.round(r.height),
          row,
        });
      }
    return { faults: [...faults], items };
  });

// compare lists the deviations of level 2 against English.
export function compare(en: Item[], other: Item[]): string[] {
  const out: string[] = [];
  if (en.length !== other.length) return [`${en.length} elements in English, ${other.length} here`];
  en.forEach((a, i) => {
    const b = other[i];
    if (!b) return;
    const what = [
      a.kind !== 'card' && b.lines > a.lines && `${a.lines} to ${b.lines} lines`,
      a.kind !== 'card' && b.height > a.height + 2 && `${a.height} to ${b.height} px high`,
      b.row !== a.row && (a.kind === 'card' ? 'another number of cards per row' : 'in another row'),
    ].filter(Boolean);
    if (what.length) out.push(`${a.kind} "${a.label}" / "${b.label}": ${what.join(', ')}`);
  });
  return out;
}
