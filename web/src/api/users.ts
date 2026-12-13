// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQueries, useQuery } from '@tanstack/react-query';
import { api, ApiError, must } from './client';
import type { components } from './schema';

export type User = components['schemas']['User'];
export type Invite = components['schemas']['Invite'];
export type Assignments = components['schemas']['Assignments'];
export type AssignmentsUpdate = components['schemas']['AssignmentsUpdate'];
export type UserGroup = components['schemas']['UserGroup'];
export type Role = components['schemas']['Role'];

export const managedUsersKey = ['users'] as const;
export const invitesKey = ['invites'] as const;
export const userGroupsKey = ['user-groups'] as const;
export const assignmentsKey = (id: string) => ['assignments', id] as const;

export function useManagedUsers() {
  return useQuery({
    queryKey: managedUsersKey,
    queryFn: async () => must(await api.GET('/users', { params: { query: {} } })).items,
  });
}

export function useInvites() {
  return useQuery({
    queryKey: invitesKey,
    queryFn: async () => must(await api.GET('/invites')).items,
  });
}

// User groups are for RCON admin and server admin (Design 2.2).
export function useUserGroups(enabled: boolean) {
  return useQuery({
    queryKey: userGroupsKey,
    queryFn: async () => must(await api.GET('/user-groups')).items,
    enabled,
  });
}

export async function fetchAssignments(id: string): Promise<Assignments> {
  return must(await api.GET('/users/{id}/assignments', { params: { path: { id } } }));
}

// sameSections compares the given sections, in any order of their entries.
export function sameSections(a: Assignments, b: Assignments, keys: (keyof Assignments)[]) {
  const norm = (x: Assignments, k: keyof Assignments) =>
    JSON.stringify(Array.isArray(x[k]) ? [...x[k]].map((e) => JSON.stringify(e)).sort() : x[k]);
  return keys.every((k) => norm(a, k) === norm(b, k));
}

export function useAssignments(id: string | undefined, enabled = true) {
  return useQuery({
    queryKey: assignmentsKey(id ?? ''),
    queryFn: () => fetchAssignments(id ?? ''),
    enabled: !!id && enabled,
  });
}

// useAllAssignments loads the assignments of the listed users for the
// column of groups and scope.
export function useAllAssignments(ids: string[]) {
  return useQueries({
    queries: ids.map((id) => ({
      queryKey: assignmentsKey(id),
      queryFn: () => fetchAssignments(id),
    })),
  });
}

// Outcome is the result of one change for one user: ok, or the reason
// code of the refusal (Design 3.5) with the backend's detail (UI-016).
export interface Outcome {
  id: string;
  ok: boolean;
  reason?: string;
  detail?: string;
}

export async function outcome(id: string, run: () => Promise<unknown>): Promise<Outcome> {
  try {
    await run();
    return { id, ok: true };
  } catch (e) {
    return {
      id,
      ok: false,
      reason: e instanceof ApiError ? (e.problem?.reason ?? String(e.status)) : 'error',
      detail: e instanceof ApiError ? e.problem?.detail : undefined,
    };
  }
}

// Roles a caller may give: always below his own (ROLE-008).
export function rolesBelow(role: string | undefined): Role[] {
  const order: Role[] = ['rcon_admin', 'server_admin', 'moderator', 'supporter'];
  const i = order.indexOf(role as Role);
  return i < 0 ? [] : order.slice(i + 1);
}

export type CommandList = components['schemas']['CommandList'];
export type CommandListEntry = components['schemas']['CommandListEntry'];
export const commandListsKey = ['command-lists'] as const;

// Command lists are for RCON admin and server admin (Design 2.2).
export function useCommandLists(enabled: boolean) {
  return useQuery({
    queryKey: commandListsKey,
    queryFn: async () => must(await api.GET('/command-lists')).items,
    enabled,
  });
}

export type UserUpdate = components['schemas']['UserUpdate'];

// patchUser changes a user with the version read before as If-Match
// (ROLE-019): a change by someone else in between gives 409 and nothing
// is overwritten. Until the API file names If-Match for PATCH
// /users/{id} (then patchVersioned takes over), the header goes along
// past the generated type; a user without a version goes without.
export async function patchUser(id: string, version: string | undefined, body: UserUpdate) {
  const send = api.PATCH as unknown as (
    url: '/users/{id}',
    init: { params: { path: { id: string }; header?: { 'If-Match': string } }; body: UserUpdate },
  ) => Promise<{ data?: User; error?: unknown; response: Response }>;
  return must(
    await send('/users/{id}', {
      params: { path: { id }, ...(version ? { header: { 'If-Match': version } } : {}) },
      body,
    }),
  );
}
