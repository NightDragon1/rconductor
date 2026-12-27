// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { cn } from './utils';

// UI-029, FB-14: the sizes of index.css are font sizes, not colours, so a
// text colour beside them does not remove them.
describe('cn', () => {
  for (const size of ['text-body', 'text-hint', 'text-section-title', 'text-page-title']) {
    it(`keeps ${size} beside a colour`, () => {
      expect(cn(size, 'text-muted').split(' ')).toEqual([size, 'text-muted']);
      expect(cn('text-danger', size).split(' ')).toEqual(['text-danger', size]);
    });
  }

  it('lets the last size and the last colour win', () => {
    expect(cn('text-body text-muted', 'text-hint text-danger')).toBe('text-hint text-danger');
    expect(cn('text-body', 'text-sm')).toBe('text-sm');
  });
});
