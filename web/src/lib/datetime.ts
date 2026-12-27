// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The one place that turns an instant into text (UI-001, FB-14, D-327).
// Every list, history, link lifetime and "since" shows formatDateTime in
// the language of the user; the audit and the system log show formatIso,
// the same in every language; console and command lines show formatClock.
// The fitness function scripts/fitness-dates.ts keeps date formatting out
// of every other file. Built by hand, not with Intl: the format stays the
// same in every browser, in the browser's time zone.

type Pattern = { months: string[]; format: (d: number, month: string, y: number) => string };

const names = (s: string) => s.split(' ');
const numbers = Array.from({ length: 12 }, (_, m) => String(m + 1));
const plain = (d: number, month: string, y: number) => `${d} ${month} ${y}`;
const dotted = (d: number, month: string, y: number) => `${d}. ${month}. ${y}`;

const english: Pattern = {
  months: names('Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec'),
  format: plain,
};

// Patterns and month abbreviations after CLDR 48; the mails use the same
// table (internal/mail).
const patterns: Record<string, Pattern> = {
  en: english,
  de: {
    months: names('Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez.'),
    format: (d, month, y) => `${d}. ${month} ${y}`,
  },
  pl: { months: names('sty lut mar kwi maj cze lip sie wrz paź lis gru'), format: plain },
  cs: { months: numbers, format: dotted },
  sk: { months: numbers, format: dotted },
  hu: {
    months: names('jan. febr. márc. ápr. máj. jún. júl. aug. szept. okt. nov. dec.'),
    format: (d, month, y) => `${y}. ${month} ${d}.`,
  },
  fr: {
    months: names('janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc.'),
    format: plain,
  },
  it: { months: names('gen feb mar apr mag giu lug ago set ott nov dic'), format: plain },
  es: { months: names('ene feb mar abr may jun jul ago sept oct nov dic'), format: plain },
};

export type Instant = string | number | Date;

function toDate(at: Instant): Date | undefined {
  const d = at instanceof Date ? at : new Date(at);
  return Number.isNaN(d.getTime()) ? undefined : d;
}

const two = (n: number) => String(n).padStart(2, '0');

// formatClock: "19:25", 24 hours. Empty for a value that is not a date.
export function formatClock(at: Instant): string {
  const d = toDate(at);
  return d ? `${two(d.getHours())}:${two(d.getMinutes())}` : '';
}

// formatDateTime: "15 Dec 2026, 19:25" in the given language, English for
// an unknown one. Empty for a value that is not a date.
export function formatDateTime(at: Instant, lng: string): string {
  const d = toDate(at);
  if (!d) return '';
  const p = patterns[lng] ?? english;
  return `${p.format(d.getDate(), p.months[d.getMonth()] ?? '', d.getFullYear())}, ${formatClock(d)}`;
}

// formatIso: "2026-12-15 19:25:07", ISO 8601 for the technical views.
// Empty for a value that is not a date.
export function formatIso(at: Instant): string {
  const d = toDate(at);
  if (!d) return '';
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())} ${formatClock(d)}:${two(d.getSeconds())}`;
}
