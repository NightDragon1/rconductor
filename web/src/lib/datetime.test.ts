// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { formatClock, formatDateTime } from './datetime';

// One date format for the whole interface (UI-001, FB-14): day, English
// month abbreviation, year, 24-hour time, in the browser's time zone.
describe('formatDateTime', () => {
  it('shows day, month, year and 24-hour time', () => {
    expect(formatDateTime(new Date(2026, 11, 15, 19, 25))).toBe('15 Dec 2026, 19:25');
  });

  it('takes the ISO strings of the API and milliseconds alike', () => {
    const at = new Date(2026, 11, 15, 19, 25, 59);
    expect(formatDateTime(at.toISOString())).toBe('15 Dec 2026, 19:25');
    expect(formatDateTime(at.getTime())).toBe('15 Dec 2026, 19:25');
  });

  it('pads hours and minutes but not the day', () => {
    expect(formatDateTime(new Date(2027, 0, 5, 7, 3))).toBe('5 Jan 2027, 07:03');
    expect(formatDateTime(new Date(2026, 5, 30, 0, 0))).toBe('30 Jun 2026, 00:00');
    expect(formatDateTime(new Date(2026, 11, 31, 23, 59))).toBe('31 Dec 2026, 23:59');
  });

  it('names every month by its three-letter English abbreviation', () => {
    const months = Array.from(
      { length: 12 },
      (_, m) => formatDateTime(new Date(2026, m, 1, 12, 0)).split(' ')[1],
    );
    expect(months).toEqual([
      'Jan',
      'Feb',
      'Mar',
      'Apr',
      'May',
      'Jun',
      'Jul',
      'Aug',
      'Sep',
      'Oct',
      'Nov',
      'Dec',
    ]);
  });

  it('shows nothing for a value that is not a date', () => {
    expect(formatDateTime('')).toBe('');
    expect(formatDateTime('not a date')).toBe('');
    expect(formatDateTime(Number.NaN)).toBe('');
  });
});

// Console and command lines show only the time of day (D-240).
describe('formatClock', () => {
  it('shows 24-hour time with leading zeros', () => {
    expect(formatClock(new Date(2026, 11, 15, 19, 25))).toBe('19:25');
    expect(formatClock(new Date(2026, 11, 15, 7, 5).toISOString())).toBe('07:05');
    expect(formatClock(new Date(2026, 11, 15, 0, 0).getTime())).toBe('00:00');
  });

  it('shows nothing for a value that is not a date', () => {
    expect(formatClock('garbage')).toBe('');
  });
});
