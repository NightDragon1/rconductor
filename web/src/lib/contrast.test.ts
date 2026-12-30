// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
/// <reference types="node" />
import { readdirSync, readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

// UI-001 with WCAG 1.4.11: symbols, control frames, the focus ring and
// status dots reach 3:1 on every surface, in both designs. The frames of
// cards and tables (--border) only structure the page and are left out:
// the content of a card is recognisable without them.
const css = readFileSync('src/index.css', 'utf8');
const [dark, light] = css.split(":root[data-theme='light']") as [string, string];

function tokens(block: string) {
  return Object.fromEntries(
    [...block.matchAll(/--([a-z0-9-]+): (#[0-9a-f]{6});/g)].map((m) => [m[1], m[2]]),
  ) as Record<string, string>;
}

function luminance(hex: string) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(hex.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  }) as [number, number, number];
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x) as [number, number];
  return (hi + 0.05) / (lo + 0.05);
}

const surfaces = ['background', 'surface', 'surface-raised'];
const parts: Record<string, string[]> = {
  symbols: ['text', 'text-muted', 'accent', 'ok', 'warn', 'danger'],
  'control frames': ['control-border'],
  'focus ring': ['focus'],
  'status dots': ['ok', 'warn', 'danger', 'text-muted'],
  'group frames': ['frame'],
  'console symbols': ['console-own', 'console-others', 'console-message'],
};

describe.each([
  ['dark', tokens(dark)],
  ['light', tokens(light)],
])('non-text contrast in the %s design', (_, colors) => {
  it.each(Object.entries(parts))('%s reach 3:1', (_part, names) => {
    for (const name of names) {
      for (const surface of surfaces) {
        const [fg = '', bg = ''] = [colors[name], colors[surface]];
        expect(fg, name).not.toBe('');
        expect(bg, surface).not.toBe('');
        expect(contrast(fg, bg), `${name} on ${surface}`).toBeGreaterThanOrEqual(3);
      }
    }
  });
});

describe.each([
  ['dark', tokens(dark)],
  ['light', tokens(light)],
])('text contrast in the %s design', (_, colors) => {
  it.each(['text', 'text-muted', 'accent', 'ok', 'warn', 'danger'])('%s reaches 4.5:1', (name) => {
    for (const surface of surfaces) {
      const [fg = '', bg = ''] = [colors[name], colors[surface]];
      expect(contrast(fg, bg), `${name} on ${surface}`).toBeGreaterThanOrEqual(4.5);
    }
  });
});

// Design 6.1: the text on a filled accent or danger button reaches 4.5:1.
describe.each([
  ['dark', tokens(dark)],
  ['light', tokens(light)],
])('text on filled colours in the %s design', (_, colors) => {
  it.each([
    ['accent-text', 'accent'],
    ['danger-text', 'danger'],
  ])('%s on %s reaches 4.5:1', (fg, bg) => {
    const [a = '', b = ''] = [colors[fg], colors[bg]];
    expect(a, fg).not.toBe('');
    expect(contrast(a, b)).toBeGreaterThanOrEqual(4.5);
  });
});

// CMD-017: the Minecraft colors of answers are text and reach 4.5:1 on
// every surface in both designs.
describe.each([
  ['dark', tokens(dark)],
  ['light', tokens(light)],
])('Minecraft colors in the %s design', (_, colors) => {
  it.each('0123456789abcdef'.split('').map((c) => `mc-${c}`))('%s reaches 4.5:1', (name) => {
    for (const surface of surfaces) {
      const [fg = '', bg = ''] = [colors[name], colors[surface]];
      expect(fg, name).not.toBe('');
      expect(contrast(fg, bg), `${name} on ${surface}`).toBeGreaterThanOrEqual(4.5);
    }
  });
});

// CMD-012, UI-029: the colours of the console as the design sets them
// (Design 11.12, D-406, D-408); all of them are text on the surface and
// reach 5.4:1 there, rounded as the design gives it.
describe.each([
  [
    'dark',
    tokens(dark),
    {
      'console-own': '#7dcfb4',
      'console-others': '#8aafc4',
      'console-message': '#e879f9',
      'console-text': '#adb4c0',
      'console-input': '#d6dae2',
      'text-muted': '#9aa1ae',
      danger: '#f87171',
    },
  ],
  [
    'light',
    tokens(light),
    {
      'console-own': '#17694f',
      'console-others': '#4a6f86',
      'console-message': '#86198f',
      'console-text': '#3b4250',
      'console-input': '#15181e',
      'text-muted': '#4d5563',
      danger: '#b91c1c',
    },
  ],
])('console colours in the %s design', (_, colors, want) => {
  it.each(Object.entries(want))('%s is %s and readable', (name, hex) => {
    expect(colors[name]).toBe(hex);
    const ratio = Math.round(contrast(hex, colors.surface ?? '') * 10) / 10;
    expect(ratio).toBeGreaterThanOrEqual(5.4);
  });
});

it('measures like the WCAG formula', () => {
  expect(contrast('#000000', '#ffffff')).toBeCloseTo(21);
  expect(contrast('#767676', '#ffffff')).toBeCloseTo(4.54, 1);
});

// UI-023: the logo of each design is readable on every surface of it. The
// words in solid colour reach 4.5:1 like text. The gradient of "RCON" and
// of the mark reaches 3:1 along all of it (UI-001 with WCAG 1.4.11): the
// mark alone stands for the logo in the collapsed sidebar. The light
// design ends the gradient in a dark cyan for that (scripts/logo.sh).
describe.each([
  ['dark', tokens(dark), 'src/assets/logo/logo-dark.svg', 'src/assets/logo/mark.svg'],
  ['light', tokens(light), 'src/assets/logo/logo.svg', 'src/assets/logo/mark-light.svg'],
])('logo contrast in the %s design', (_, colors, wordMark, mark) => {
  const read = (file: string) => readFileSync(file, 'utf8');
  const solid = [...read(wordMark).matchAll(/<path [^>]*fill="(#[0-9A-Fa-f]{6})"/g)].map(
    (m) => m[1] ?? '',
  );

  it('words in solid colour reach 4.5:1', () => {
    expect(solid.length).toBeGreaterThan(0);
    for (const fg of solid) {
      for (const surface of surfaces) {
        expect(contrast(fg, colors[surface] ?? ''), `${fg} on ${surface}`).toBeGreaterThanOrEqual(
          4.5,
        );
      }
    }
  });

  it.each([
    ['word mark', wordMark],
    ['mark', mark],
  ])('the gradient of the %s reaches 3:1 at every stop and in between', (_part, file) => {
    const gradients = [...read(file).matchAll(/<linearGradient[\s\S]*?<\/linearGradient>/g)].map(
      (g) => [...g[0].matchAll(/stop-color="(#[0-9A-Fa-f]{6})"/g)].map((m) => m[1] ?? ''),
    );
    expect(gradients.length).toBeGreaterThan(0);
    for (const stops of gradients) {
      expect(stops.length).toBeGreaterThan(1);
      // The stops and ten steps between each pair, mixed in sRGB like the
      // browser does by default.
      const measured = stops.flatMap((a, i) => {
        const b = stops[i + 1];
        return b ? Array.from({ length: 10 }, (_, k) => mix(a, b, k / 10)) : [a];
      });
      for (const fg of measured) {
        for (const surface of surfaces) {
          expect(contrast(fg, colors[surface] ?? ''), `${fg} on ${surface}`).toBeGreaterThanOrEqual(
            3,
          );
        }
      }
    }
  });
});

function mix(a: string, b: string, t: number) {
  return (
    '#' +
    [1, 3, 5]
      .map((i) => {
        const [x, y] = [parseInt(a.slice(i, i + 2), 16), parseInt(b.slice(i, i + 2), 16)];
        return Math.round(x + (y - x) * t)
          .toString(16)
          .padStart(2, '0');
      })
      .join('')
  );
}

// FB-21 (Owner 15.12.2026, D-265): the dark design is brighter (variant D
// of the mockups); the light design stays as it was.
it('uses the brighter dark surfaces of variant D', () => {
  const colors = tokens(dark);
  expect({
    background: colors.background,
    surface: colors.surface,
    'surface-raised': colors['surface-raised'],
    border: colors.border,
    'control-border': colors['control-border'],
  }).toEqual({
    background: '#14181f',
    surface: '#1c212a',
    'surface-raised': '#252b36',
    border: '#333a48',
    'control-border': '#767e8c',
  });
});

// FB-21: text on a tinted surface (bg-<token>/<percent>, e.g. the profile
// initials) reaches 4.5:1 on every surface of both designs. The tint is
// mixed onto the surface; the text is the text-<token> of the same element,
// else the body text. Tints of other colours (the dark overlay behind a
// dialog) carry no text.
function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory()
      ? sources(`${dir}/${e.name}`)
      : e.name.endsWith('.tsx') && !e.name.endsWith('.test.tsx')
        ? [`${dir}/${e.name}`]
        : [],
  );
}

const tinted = sources('src').flatMap((file) =>
  [...readFileSync(file, 'utf8').matchAll(/(?:className|cn\()[^>]*?bg-([a-z-]+)\/(\d+)[^>]*/g)].map(
    (m) => ({
      file,
      tint: m[1] ?? '',
      alpha: Number(m[2]) / 100,
      text:
        /(?:^|\s|')text-(text|text-muted|accent|ok|warn|danger)(?=[\s'"`])/.exec(m[0])?.[1] ??
        'text',
    }),
  ),
);

describe.each([
  ['dark', tokens(dark)],
  ['light', tokens(light)],
])('text on tints in the %s design', (_, colors) => {
  it('finds the tints the interface uses', () => {
    expect(tinted.some((t) => t.tint === 'accent')).toBe(true);
  });
  it('reaches 4.5:1 on every surface', () => {
    for (const t of tinted.filter((x) => colors[x.tint] !== undefined)) {
      for (const surface of surfaces) {
        const bg = mix(colors[surface] ?? '', colors[t.tint] ?? '', t.alpha);
        expect(
          contrast(colors[t.text] ?? '', bg),
          `${t.file}: text-${t.text} on bg-${t.tint}/${t.alpha * 100} over ${surface}`,
        ).toBeGreaterThanOrEqual(4.5);
      }
    }
  });
});
