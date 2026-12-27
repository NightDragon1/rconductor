// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Server } from '@/api/servers';
import type { Area, Zone } from '@/api/zones';
import { hostCounts, type HostCounts } from '@/lib/hostgroups';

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

export type ZoneGroup = {
  id: string;
  // name is what a person wrote; undefined for the servers without a zone
  // of their own, the Unassigned ones.
  name?: string;
  servers: Server[];
  counts: HostCounts;
  // admins are the names of the server admins of the area.
  admins: string[];
};

// byZone sorts the cards by the id of their zone (UI-021, D-338): zones by
// name in the order of the language, two zones of one name apart, the
// Unassigned ones last. A zone without a card is left out; a server no zone
// names stands under Unassigned, so none is hidden.
export function byZone(
  servers: Server[],
  zones: Zone[],
  areas: Pick<Area, 'key' | 'admins'>[],
  lng: string,
): ZoneGroup[] {
  const left = new Map(servers.map((s) => [s.id, s]));
  const admins = new Map(areas.map((a) => [a.key, a.admins.map((x) => x.pseudonym)]));
  const groups: ZoneGroup[] = [];
  const add = (id: string, name: string | undefined, list: Server[], names: string[]) => {
    if (list.length > 0)
      groups.push({ id, name, servers: list, counts: hostCounts(list), admins: names });
  };
  for (const z of zones) {
    const own = new Set(z.server_ids);
    const list = servers.filter((s) => own.has(s.id));
    for (const s of list) left.delete(s.id);
    add(z.id, z.is_unassigned ? undefined : z.name, list, admins.get(z.area_key) ?? []);
  }
  add('rest', undefined, [...left.values()], []);
  return groups.sort((a, b) => {
    if (a.name === undefined || b.name === undefined)
      return Number(a.name === undefined) - Number(b.name === undefined);
    return a.name.localeCompare(b.name, lng);
  });
}
