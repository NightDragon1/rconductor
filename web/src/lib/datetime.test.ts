// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { formatClock, formatDateTime, formatIso } from './datetime';

// One date format per language (UI-001, FB-14, D-327), here the English one:
// day, month abbreviation, year, 24-hour time, in the browser's time zone.
describe('formatDateTime', () => {
  it('shows day, month, year and 24-hour time', () => {
    expect(formatDateTime(new Date(2026, 11, 15, 19, 25), 'en')).toBe('15 Dec 2026, 19:25');
  });

  it('takes the ISO strings of the API and milliseconds alike', () => {
    const at = new Date(2026, 11, 15, 19, 25, 59);
    expect(formatDateTime(at.toISOString(), 'en')).toBe('15 Dec 2026, 19:25');
    expect(formatDateTime(at.getTime(), 'en')).toBe('15 Dec 2026, 19:25');
  });

  it('pads hours and minutes but not the day', () => {
    expect(formatDateTime(new Date(2027, 0, 5, 7, 3), 'en')).toBe('5 Jan 2027, 07:03');
    expect(formatDateTime(new Date(2026, 5, 30, 0, 0), 'en')).toBe('30 Jun 2026, 00:00');
    expect(formatDateTime(new Date(2026, 11, 31, 23, 59), 'en')).toBe('31 Dec 2026, 23:59');
  });

  it('names every month by its three-letter English abbreviation', () => {
    const months = Array.from(
      { length: 12 },
      (_, m) => formatDateTime(new Date(2026, m, 1, 12, 0), 'en').split(' ')[1],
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
    expect(formatDateTime('', 'en')).toBe('');
    expect(formatDateTime('not a date', 'en')).toBe('');
    expect(formatDateTime(Number.NaN, 'en')).toBe('');
  });
});

// NFR-007, D-327: the table of the design (10.4), after CLDR 48.
describe('formatDateTime per language', () => {
  const table: Record<string, [string, string]> = {
    en: ['11 Sep 2027, 15:04', 'Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec'],
    de: ['11. Sept. 2027, 15:04', 'Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez.'],
    pl: ['11 wrz 2027, 15:04', 'sty lut mar kwi maj cze lip sie wrz paź lis gru'],
    cs: ['11. 9. 2027, 15:04', '1. 2. 3. 4. 5. 6. 7. 8. 9. 10. 11. 12.'],
    sk: ['11. 9. 2027, 15:04', '1. 2. 3. 4. 5. 6. 7. 8. 9. 10. 11. 12.'],
    hu: [
      '2027. szept. 11., 15:04',
      'jan. febr. márc. ápr. máj. jún. júl. aug. szept. okt. nov. dec.',
    ],
    fr: ['11 sept. 2027, 15:04', 'janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc.'],
    it: ['11 set 2027, 15:04', 'gen feb mar apr mag giu lug ago set ott nov dic'],
    es: ['11 sept 2027, 15:04', 'ene feb mar abr may jun jul ago sept oct nov dic'],
  };
  for (const [lng, [example, months]] of Object.entries(table)) {
    it(lng, () => {
      expect(formatDateTime(new Date(2027, 8, 11, 15, 4), lng)).toBe(example);
      const shown = Array.from(
        { length: 12 },
        (_, m) => formatDateTime(new Date(2027, m, 11, 15, 4), lng).split(' ')[1],
      );
      expect(shown.join(' ')).toBe(months);
    });
  }

  it('falls back to English for an unknown language', () => {
    expect(formatDateTime(new Date(2027, 8, 11, 15, 4), 'xx')).toBe('11 Sep 2027, 15:04');
  });
});

// The audit and the system log show the same text in every language (D-327).
describe('formatIso', () => {
  it('shows date and time with seconds', () => {
    expect(formatIso(new Date(2027, 0, 5, 7, 3, 9))).toBe('2027-01-05 07:03:09');
  });

  it('shows nothing for a value that is not a date', () => {
    expect(formatIso('garbage')).toBe('');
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
