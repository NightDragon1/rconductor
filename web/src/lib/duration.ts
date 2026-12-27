// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

import i18n from '@/i18n';

// Durations of the settings come as Go durations ("72h0m0s", "15m0s",
// "30s"); the page shows and takes them as "72 h", "15 min", "30 s".

const goPart = /(\d+(?:\.\d+)?)(h|m|s|ms)/g;
const goDuration = /^(\d+(?:\.\d+)?(?:h|m|s|ms))+$/;

// isGoDuration tells a duration value from other strings.
export const isGoDuration = (v: unknown): v is string =>
  typeof v === 'string' && goDuration.test(v);

function seconds(go: string): number {
  let total = 0;
  for (const [, n, unit] of go.matchAll(goPart)) {
    const v = Number(n);
    total += unit === 'h' ? v * 3600 : unit === 'm' ? v * 60 : unit === 's' ? v : v / 1000;
  }
  return total;
}

// formatDuration shows a Go duration in the largest unit that fits
// exactly: hours, minutes or seconds, with the unit of the chosen language.
export function formatDuration(go: string): string {
  const s = seconds(go);
  if (s > 0 && s % 3600 === 0) return i18n.t('time.hours', { count: s / 3600 });
  if (s > 0 && s % 60 === 0) return i18n.t('time.minutes', { count: s / 60 });
  return i18n.t('time.seconds', { count: s });
}

const units: Record<string, string> = {
  h: 'h',
  hr: 'h',
  hrs: 'h',
  hour: 'h',
  hours: 'h',
  m: 'm',
  min: 'm',
  mins: 'm',
  minute: 'm',
  minutes: 'm',
  s: 's',
  sec: 's',
  secs: 's',
  second: 's',
  seconds: 's',
};

// unitOf is the Go unit of a word: one of the list or of the chosen
// language, with or without its dot.
function unitOf(word: string): string | undefined {
  const plain = (w: string) => w.replace(/[\d\s.]/g, '').toLowerCase();
  const own = { h: 'time.hours', m: 'time.minutes', s: 'time.seconds' };
  return (
    units[plain(word)] ??
    Object.entries(own).find(([, key]) => plain(i18n.t(key, { count: 5 })) === plain(word))?.[0]
  );
}

// parseDuration reads "72 h", "15 min", "30 s" (also "72h", "1.5 h") into
// a Go duration; null when it is none. The backend checks the range.
export function parseDuration(text: string): string | null {
  const m = /^\s*(\d+(?:[.,]\d+)?)\s*(\p{L}+\.?)\s*$/u.exec(text);
  if (!m) return null;
  const unit = unitOf(m[2] ?? '');
  const n = Number((m[1] ?? '').replace(',', '.'));
  if (!unit || !Number.isFinite(n) || n <= 0) return null;
  if (Number.isInteger(n)) return `${n}${unit}`;
  // Go takes fractions only through smaller units.
  const s = Math.round(n * (unit === 'h' ? 3600 : unit === 'm' ? 60 : 1));
  return `${s}s`;
}
