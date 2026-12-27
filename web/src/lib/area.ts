// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Area, Zone } from '@/api/zones';
import { areaLabel, areaTitle } from './zones';

// adminsHidden: the backend leaves the admins of an area out for a caller
// who is not one of them (UI-021). Such an area has a key; the one without
// an admin has none.
export const adminsHidden = (a?: Pick<Area, 'key' | 'admins'>): boolean =>
  !!a?.key && a.admins.length === 0;

// ownAreaLabel is areaLabel, but names an area with hidden admins by its
// zones instead of "No admin".
export function ownAreaLabel(
  t: (k: string) => string,
  a: Pick<Area, 'key' | 'admins'> | undefined,
  zones: Pick<Zone, 'area_key' | 'name' | 'is_unassigned'>[],
): string {
  if (!adminsHidden(a)) return areaLabel(t, a);
  const names = zones.filter((z) => z.area_key === a?.key && !z.is_unassigned).map((z) => z.name);
  return names.join(', ') || t('zones.unassigned');
}

// ownAreaTitle is areaTitle with the same rule.
export const ownAreaTitle = (...args: Parameters<typeof areaTitle>): string =>
  adminsHidden(args[1]) ? ownAreaLabel(...args) : areaTitle(...args);
