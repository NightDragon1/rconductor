// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { api, ApiError, must } from './client';
import type { components } from './schema';

export type User = components['schemas']['User'];
export type Invite = components['schemas']['Invite'];
export type Role = components['schemas']['Role'];

export const managedUsersKey = ['users'] as const;
export const invitesKey = ['invites'] as const;

export function useManagedUsers() {
  return useQuery({
    queryKey: managedUsersKey,
    queryFn: async () => must(await api.GET('/users', { params: { query: {} } })).items,
  });
}

export function useInvites(enabled = true) {
  return useQuery({
    queryKey: invitesKey,
    queryFn: async () => must(await api.GET('/invites')).items,
    enabled,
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
