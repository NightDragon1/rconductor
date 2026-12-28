// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The pseudo language of the layout check (NFR-023, D-328): English with
// accents, in brackets, longer by the class of its length. A short text
// grows most in a translation. Where a text has a length budget, the
// pseudo text stays inside it as every translation must.
export const classes = [
  { upTo: 10, factor: 2 },
  { upTo: 20, factor: 1.7 },
  { upTo: 50, factor: 1.4 },
  { upTo: Infinity, factor: 1.3 },
];

const accents: Record<string, string> = {
  a: 'á',
  e: 'é',
  i: 'í',
  o: 'ó',
  u: 'ú',
  y: 'ý',
  A: 'Á',
  E: 'É',
  I: 'Í',
  O: 'Ó',
  U: 'Ú',
  c: 'č',
  s: 'š',
  z: 'ž',
};

// size counts the characters of a text without the names in {{ }}.
export const size = (text: string) => [...text.replace(/\{\{.*?\}\}/g, '')].length;

export function stretch(text: string, budget = Infinity): string {
  const length = size(text);
  if (!/\p{L}{2,}/u.test(text.replace(/\{\{.*?\}\}/g, ''))) return text;
  const factor = classes.find((c) => length <= c.upTo)?.factor ?? 1;
  const want = Math.min(Math.ceil(length * factor), budget);
  const brackets = want >= length + 2;
  // The vowels repeat in turn, so words grow as compounds do.
  const parts = text
    .split(/(\{\{.*?\}\})/)
    .map((p) => (p.startsWith('{{') ? [p] : [...p].map((ch) => accents[ch] ?? ch)));
  const vowels: [number, number][] = [];
  parts.forEach((p, i) => {
    if (p.length === 1 && p[0]?.startsWith('{{')) return;
    p.forEach((ch, j) => {
      if (/[áéíóúý]/i.test(ch)) vowels.push([i, j]);
    });
  });
  let missing = want - length - (brackets ? 2 : 0);
  for (let k = 0; missing > 0 && vowels.length > 0; k++, missing--) {
    const [i, j] = vowels[k % vowels.length] ?? [0, 0];
    const part = parts[i];
    if (part) part[j] += (part[j] ?? '').slice(-1).toLowerCase();
  }
  const out = parts.map((p) => p.join('')).join('');
  return brackets ? `[${out}]` : out;
}

// What no translation changes: the product, the roles (D-336), and samples
// of a log line, an address and a command.
const kept =
  /^(app\.(name|org|logo|mark)|role\.|about\.(author|github)$|logs\.split\.bracketHint$|smtp\.trust\.urlPlaceholder$|ports\.proto\.|lists\.addPlaceholder$)/;

type Tree = { [key: string]: string | Tree };

// stretched turns the texts of a language file into the pseudo language.
export function stretched(v: Tree, budget: Record<string, number> = {}, path = ''): Tree {
  return Object.fromEntries(
    Object.entries(v).map(([k, x]) => {
      const key = path ? `${path}.${k}` : k;
      if (typeof x !== 'string') return [k, stretched(x, budget, key)];
      return [k, kept.test(key) ? x : stretch(x, budget[key])];
    }),
  );
}
