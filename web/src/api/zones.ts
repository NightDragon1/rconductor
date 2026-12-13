// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { api, must } from './client';
import type { components } from './schema';

// The rights model 1.4 (ROLE-011 to ROLE-019): server admins per server,
// areas derived from them, zones and assignments per area. Every decision
// about rights stays in the backend; these calls only read and send.
export type Area = components['schemas']['Area'];
export type Zone = components['schemas']['Zone'];
export type ServerAdmins = components['schemas']['ServerAdmins'];
export type ServerAdminSet = components['schemas']['ServerAdminSet'];
export type ZoneDecision = components['schemas']['ZoneDecision'];
export type Preview = components['schemas']['ServerAdminsPreview'];
export type PreviewEffect = components['schemas']['PreviewEffect'];
export type Assignment = components['schemas']['Assignment'];
export type OwnAssignments = components['schemas']['OwnAssignments'];

export const areasKey = ['areas'] as const;
export const zonesKey = ['zones'] as const;
export const serverAdminsKey = ['server-admins'] as const;
export const zoneAssignmentsKey = ['assignments'] as const;
export const ownAssignmentsKey = ['me', 'assignments'] as const;

// useModel14 tells whether the panel runs the rights model 1.4: the
// areas answer only then. Until the old model is gone (Etappe 3) the
// interface shows either the new pages or the old ones.
export function useModel14() {
  const q = useQuery({
    queryKey: [...areasKey, 'model'],
    queryFn: async () => {
      const r = await api.GET('/areas');
      return r.response.ok && Array.isArray(r.data?.items);
    },
    staleTime: 300_000,
    retry: false,
  });
  return { known: q.isSuccess, on: q.data === true };
}

export function useAreas(enabled = true) {
  return useQuery({
    queryKey: areasKey,
    queryFn: async () => must(await api.GET('/areas')).items,
    enabled,
  });
}

export function useZones(enabled = true) {
  return useQuery({
    queryKey: zonesKey,
    queryFn: async () => must(await api.GET('/zones')).items,
    enabled,
  });
}

export function useServerAdmins(enabled = true) {
  return useQuery({
    queryKey: serverAdminsKey,
    queryFn: async () => must(await api.GET('/server-admins')),
    enabled,
  });
}

export function useZoneAssignments(enabled = true) {
  return useQuery({
    queryKey: zoneAssignmentsKey,
    queryFn: async () => must(await api.GET('/assignments')).items,
    enabled,
  });
}

export function useOwnAssignments() {
  return useQuery({
    queryKey: ownAssignmentsKey,
    queryFn: async () => must(await api.GET('/me/assignments')),
  });
}

// previewAdmins asks the panel for the effects of a change of the server
// admins and the decisions it needs (M-4); nothing is written.
export async function previewAdmins(servers: ServerAdminSet[]): Promise<Preview> {
  return must(await api.POST('/server-admins/preview', { body: { servers } }));
}

// applyAdmins writes the change with every decision, on the base the
// preview named; another change in between gives 409 (M-4).
export async function applyAdmins(
  baseVersion: string,
  servers: ServerAdminSet[],
  decisions: ZoneDecision[],
) {
  return must(
    await api.POST('/server-admins/apply', {
      params: { header: { 'If-Match': `"${baseVersion}"` } },
      body: { servers, decisions },
    }),
  );
}

// sameAdmins compares two admin sets regardless of order.
export function sameAdmins(a: readonly string[], b: readonly string[]): boolean {
  if (a.length !== b.length) return false;
  const s = new Set(a);
  return b.every((x) => s.has(x));
}

// changedSets lists the servers whose admin set differs from the stored one.
export function changedSets(
  stored: ServerAdminSet[],
  pending: ReadonlyMap<string, string[]>,
): ServerAdminSet[] {
  const before = new Map(stored.map((s) => [s.server_id, s.admin_ids]));
  const out: ServerAdminSet[] = [];
  for (const [id, admins] of pending) {
    if (!sameAdmins(before.get(id) ?? [], admins)) out.push({ server_id: id, admin_ids: admins });
  }
  return out;
}
