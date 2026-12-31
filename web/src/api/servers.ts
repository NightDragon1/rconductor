// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import {
  queryOptions,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query';
import { roleOf, type Role } from '@/nav';
import { api, ApiError, must } from './client';
import { useSession } from './session';
import type { components } from './schema';

export type Server = components['schemas']['Server'];
export type ServerRuntime = components['schemas']['ServerRuntime'];
export type GameProfile = components['schemas']['GameProfile'];
export type EffectiveProfile = components['schemas']['EffectiveProfile'];
export type Agent = components['schemas']['Agent'];
export type User = components['schemas']['User'];

export const serversKey = ['servers'] as const;
export const profilesKey = ['profiles'] as const;
export const serverProfileKey = ['server-profile'] as const;
export const agentsKey = ['agents'] as const;
export const usersKey = ['users'] as const;

export type HistoryEntry = components['schemas']['HistoryEntry'];
export type PlayerList = components['schemas']['PlayerList'];
export type AllowedCommands = components['schemas']['AllowedCommands'];

// serversQuery is the list of servers in scope; the server page and its
// guards read a server from it.
export const serversQuery = queryOptions({
  queryKey: serversKey,
  queryFn: async () => must(await api.GET('/servers')).items,
});

export function useServers() {
  return useQuery(serversQuery);
}

export function usePlayers(id: string) {
  return useQuery({
    queryKey: ['players', id],
    queryFn: async () => must(await api.GET('/servers/{id}/players', { params: { path: { id } } })),
    refetchInterval: 60_000,
    // Nothing is loaded while the tab is hidden, so at once when it is seen.
    refetchOnWindowFocus: 'always',
  });
}

// PLAYERS_FRESH is how old the list may be when a player is asked for.
const PLAYERS_FRESH = 5_000;

// usePlayersToPick is the player list for the inputs: a number of the game
// may belong to somebody else soon (SRV-010). Out of date, it offers nobody;
// ask loads it again unless it came just now.
export function usePlayersToPick(id: string) {
  const players = usePlayers(id);
  return {
    players,
    stale: !!players.data?.stale || players.isRefetchError,
    ask: () => {
      if (Date.now() - players.dataUpdatedAt > PLAYERS_FRESH) void players.refetch();
    },
  };
}

export const allowedCommandsQuery = (id: string) =>
  queryOptions({
    queryKey: ['allowed-commands', id],
    queryFn: async () =>
      must(await api.GET('/servers/{id}/commands', { params: { path: { id } } })),
  });

export function useAllowedCommands(id: string, enabled: boolean) {
  return useQuery({ ...allowedCommandsQuery(id), enabled });
}

// roleHere is the role the server page shows and hides by on one server
// (ROLE-011): a server admin is admin only where the backend gives him
// free input, elsewhere he is a member of his assignment there. Display
// only; the backend checks every request.
export function roleHere(role: Role | undefined, freeInput: boolean | undefined): Role | undefined {
  if (role !== 'server_admin') return role;
  if (freeInput === undefined) return undefined;
  return freeInput ? 'server_admin' : 'member';
}

// useRoleHere is roleHere for the server of the page; undefined while
// it loads.
export function useRoleHere(serverId: string | undefined): Role | undefined {
  const { data: session } = useSession();
  const role = session ? roleOf(session) : undefined;
  const allowed = useAllowedCommands(serverId ?? '', role === 'server_admin' && !!serverId);
  return roleHere(role, allowed.data?.free_input);
}

// useHistory pages through the command history, newest first; own keeps
// the caller's commands only. What a role may see the backend decides
// (ROLE-009).
export function useHistory(id: string, own = false) {
  return useInfiniteQuery({
    queryKey: ['history', id, own],
    queryFn: async ({ pageParam }) =>
      must(
        await api.GET('/servers/{id}/history', {
          params: { path: { id }, query: { limit: 50, cursor: pageParam, own: own || undefined } },
        }),
      ),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor || undefined,
  });
}

export const favoritesKey = ['favorites'] as const;

// useFavorites holds the caller's favorite servers (CMD-001), kept in the
// backend so that they follow him to every device.
export function useFavorites(enabled = true) {
  return useQuery({
    queryKey: favoritesKey,
    queryFn: async () => must(await api.GET('/me/favorites')).server_ids,
    enabled,
  });
}

export function useSetFavorites() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (ids: string[]) =>
      must(await api.PUT('/me/favorites', { body: { server_ids: ids } })).server_ids,
    onSuccess: (ids) => qc.setQueryData(favoritesKey, ids),
  });
}

export function useProfiles() {
  return useQuery({
    queryKey: profilesKey,
    queryFn: async () => must(await api.GET('/profiles')).items,
    staleTime: 5 * 60_000,
  });
}

// useServerProfile reads the effective game profile of a server (UI-020).
// A 404 (server outside the scope) is an
// answer, not a fault: it is not asked again.
export function useServerProfile(id: string | undefined) {
  return useQuery({
    queryKey: [...serverProfileKey, id],
    queryFn: async () =>
      must(await api.GET('/servers/{id}/profile', { params: { path: { id: id ?? '' } } })),
    enabled: id !== undefined,
    staleTime: 5 * 60_000,
    retry: (count, e) => !(e instanceof ApiError && e.status === 404) && count < 3,
  });
}

// useAgents lists the agents; with an interval it asks again while the page
// is open, for what no live topic brings.
export function useAgents(enabled: boolean, refetchInterval?: number) {
  return useQuery({
    queryKey: agentsKey,
    queryFn: async () => must(await api.GET('/agents')).items,
    enabled,
    refetchInterval,
  });
}

export function useUsers(enabled: boolean) {
  return useQuery({
    queryKey: usersKey,
    queryFn: async () => must(await api.GET('/users', { params: { query: {} } })).items,
    enabled,
  });
}

interface StatusEvent {
  kind: 'status';
  server_id: string;
  status: Server['status'];
  since: string;
}

// applyOverview puts an event of servers.overview into the server list:
// a reachability change or new runtime data (Design 2.3). Anything else is
// ignored; the data is foreign to the browser only in shape, so it is
// checked before use.
export function applyOverview(qc: QueryClient, data: unknown) {
  if (!data || typeof data !== 'object') return;
  const ev = data as Partial<StatusEvent> & Partial<ServerRuntime>;
  if (typeof ev.server_id !== 'string') return;
  qc.setQueryData<Server[]>(serversKey, (list) =>
    list?.map((s) => {
      if (s.id !== ev.server_id) return s;
      if (ev.kind === 'status' && ev.status && ev.since) {
        return { ...s, status: ev.status, status_since: ev.since };
      }
      if (ev.kind === 'runtime') return { ...s, runtime: ev as ServerRuntime };
      return s;
    }),
  );
}
