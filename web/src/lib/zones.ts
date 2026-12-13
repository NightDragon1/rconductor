// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Area } from '@/api/zones';

// areaLabel names an area by its admins (D-135); the servers without an
// admin form the area "No admin".
export function areaLabel(t: (k: string) => string, a: Pick<Area, 'admins'> | undefined): string {
  if (!a || a.admins.length === 0) return t('zones.noAdmin');
  return a.admins.map((x) => x.pseudonym).join(' + ');
}
