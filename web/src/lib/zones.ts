// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Area, Zone } from '@/api/zones';

// areaLabel names an area by its admins (D-135); the servers without an
// admin form the area "No admin".
export function areaLabel(t: (k: string) => string, a: Pick<Area, 'admins'> | undefined): string {
  if (!a || a.admins.length === 0) return t('zones.noAdmin');
  return a.admins.map((x) => x.pseudonym).join(' + ');
}

// areaTitle names an area by its admins and, in brackets, its zones
// without the Unassigned one: "anna + ben (Survival, Events)" (FB-1).
export function areaTitle(
  t: (k: string) => string,
  a: Pick<Area, 'key' | 'admins'> | undefined,
  zones: Pick<Zone, 'area_key' | 'name' | 'is_unassigned'>[],
): string {
  const names = a
    ? zones.filter((z) => z.area_key === a.key && !z.is_unassigned).map((z) => z.name)
    : [];
  return names.length ? `${areaLabel(t, a)} (${names.join(', ')})` : areaLabel(t, a);
}
