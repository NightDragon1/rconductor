// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { useQuery } from '@tanstack/react-query';
import { api, ApiError, must, type Session } from './client';

export const sessionKey = ['session'] as const;

// fetchSession returns the session, or null without one (401).
export async function fetchSession(): Promise<Session | null> {
  const r = await api.GET('/auth/session');
  if (r.response.status === 401) {
    return null;
  }
  return must(r);
}

export function useSession() {
  return useQuery({ queryKey: sessionKey, queryFn: fetchSession, staleTime: 60_000, retry: false });
}

// useHidden tells which values the panel hides from server admins (UI-032):
// it sends the switches only to them. Hidden is not the same as unknown, so
// the interface leaves the value out instead of showing a dash.
export function useHidden(): { cpu: boolean; mem: boolean } {
  const ui = useSession().data?.ui;
  return { cpu: ui?.display_cpu === false, mem: ui?.display_mem === false };
}

export function isUnauthenticated(e: unknown): boolean {
  return e instanceof ApiError && e.status === 401;
}
