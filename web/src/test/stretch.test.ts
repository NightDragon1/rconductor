// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test } from 'vitest';
import { size, stretch, stretched } from './stretch';

test.each([
  ['Save', 8], // up to 10 characters: twice as long
  ['Manage servers', 24], // up to 20: 1.7 times
  ['Search game profiles by name', 40], // up to 50: 1.4 times
  ['The panel is busy. Please try again in a moment or later.', 75], // above: 1.3 times
])('%s grows by its class (NFR-023)', (text, want) => {
  expect(size(stretch(text))).toBe(want);
});

test('names, brackets and accents (NFR-023)', () => {
  expect(stretch('Stop {{name}}?')).toMatch(/^\[Stó+p \{\{name\}\}\?\]$/);
  expect(stretch('{{port}}/{{proto}}')).toBe('{{port}}/{{proto}}');
});

test('a budget holds the pseudo text (NFR-023)', () => {
  expect(size(stretch('Settings', 11))).toBe(11);
  expect(size(stretch('Settings', 8))).toBe(8);
  expect(stretched({ nav: { a: 'Settings' } }, { 'nav.a': 8 })).toEqual({ nav: { a: 'Séttíngš' } });
});

test('the product and the roles keep their names (NFR-023, D-336)', () => {
  const names = { app: { name: 'RCONductor' }, role: { moderator: 'Moderator' } };
  expect(stretched(names)).toEqual(names);
});
