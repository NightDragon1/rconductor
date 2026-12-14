// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The one place that turns an instant into text (UI-001, FB-14, D-240).
// Every list, history, link lifetime and "since" shows formatDateTime;
// console and command lines show formatClock. The fitness function
// scripts/fitness-dates.ts keeps date formatting out of every other file.
// Built by hand, not with Intl: the format stays the same in every browser
// and locale, in the browser's time zone.

const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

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

// formatDateTime: "15 Dec 2026, 19:25". Empty for a value that is not a
// date.
export function formatDateTime(at: Instant): string {
  const d = toDate(at);
  if (!d) return '';
  return `${d.getDate()} ${months[d.getMonth()]} ${d.getFullYear()}, ${formatClock(d)}`;
}
