// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { api, ApiError, must } from './client';
import type { Refusal } from '@/lib/problem';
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
// code of the refusal (Design 3.5) with the code, the values and the detail
// of the backend's text (UI-016, NFR-007).
export interface Outcome extends Refusal {
  id: string;
  ok: boolean;
}

export async function outcome(id: string, run: () => Promise<unknown>): Promise<Outcome> {
  try {
    await run();
    return { id, ok: true };
  } catch (e) {
    if (!(e instanceof ApiError)) return { id, ok: false, reason: 'error' };
    const { reason = String(e.status), code, params, detail } = e.problem ?? {};
    return { id, ok: false, reason, code, params, detail };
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
