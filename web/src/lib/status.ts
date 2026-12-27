// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { components } from '@/api/schema';
import type { Server } from '@/api/servers';

export type CardStatus =
  | 'running'
  | 'healthy'
  | 'starting'
  | 'unhealthy'
  | 'paused'
  | 'restarting'
  | 'dead'
  | 'restartLoop'
  | 'rconError'
  | 'stopped'
  | 'unknown'
  | 'online'
  | 'offline'
  | 'authFailed'
  | 'certMismatch';

export type Tone = 'ok' | 'warn' | 'danger' | 'muted';

export const toneOf: Record<CardStatus, Tone> = {
  running: 'ok',
  healthy: 'ok',
  starting: 'warn',
  unhealthy: 'danger',
  paused: 'warn',
  restarting: 'warn',
  dead: 'danger',
  online: 'ok',
  restartLoop: 'warn',
  rconError: 'danger',
  offline: 'danger',
  authFailed: 'danger',
  certMismatch: 'danger',
  stopped: 'muted',
  unknown: 'muted',
};

// summaryOf puts a card status into the running, stopped or error part of
// a summary (UI-021): a healthy or still starting container runs, a paused
// or restarting one is stopped for now, unhealthy and dead are errors.
export function summaryOf(st: CardStatus): 'running' | 'stopped' | 'error' {
  if (st === 'running' || st === 'online' || st === 'healthy' || st === 'starting')
    return 'running';
  if (st === 'stopped' || st === 'paused' || st === 'restarting') return 'stopped';
  return 'error';
}

// isUp: the server runs and answers over RCON.
export const isUp = (s: Server) => toneOf[cardStatus(s)] === 'ok';

type State = NonNullable<NonNullable<Server['runtime']>['state']>;

const ofState: Record<State, CardStatus> = {
  running: 'running',
  stopped: 'stopped',
  paused: 'paused',
  restarting: 'restarting',
  dead: 'dead',
  rcon_error: 'rconError',
  online: 'online',
  offline: 'offline',
  auth_failed: 'authFailed',
  cert_mismatch: 'certMismatch',
};

// cardStatus is the status of a server card (UI-004). The panel gives every
// role the state (SRV-009, UI-006); for admins a restart loop leads while
// the container runs, and a running container with a healthcheck shows its
// result instead of running (UI-021, UI-011). Without a state it comes from
// the container and the RCON reachability.
export function cardStatus(s: Server): CardStatus {
  const state = s.runtime?.state;
  const c = s.runtime?.container;
  if (!state) return derivedStatus(s);
  if ((state === 'running' || state === 'rcon_error') && c?.restart_loop) return 'restartLoop';
  if (state === 'running' && c?.health) return c.health;
  return ofState[state];
}

// derivedStatus is the status while the panel sent no state.
function derivedStatus(s: Server): CardStatus {
  const c = s.runtime?.container;
  if (!c) {
    if (s.status === 'connected') return 'online';
    if (s.status === 'cert_mismatch') return 'certMismatch';
    return s.status === 'auth_failed' ? 'authFailed' : 'offline';
  }
  if (c.state === 'unknown') return 'unknown';
  if (c.state === 'paused' || c.state === 'restarting' || c.state === 'dead') return c.state;
  if (c.state !== 'running') return 'stopped';
  if (c.restart_loop) return 'restartLoop';
  if (s.status !== 'connected') return 'rconError';
  return c.health ?? 'running';
}

// rconFailing reports an RCON problem that the overview lists (UI-003): a
// server that should answer but does not, also in a restart loop. Without
// an agent, or while its agent is gone, nothing tells that the server is
// stopped, so RCON offline is an error. Only a container known to be
// stopped is not one.
export function rconFailing(s: Server): boolean {
  if (s.status === 'connected') return false;
  const state = s.runtime?.state;
  if (state) return !['stopped', 'paused', 'restarting', 'dead'].includes(state);
  const c = s.runtime?.container;
  return !c || c.state === 'running' || c.state === 'unknown';
}

// shownImage is the image of a card; a bare digest says nothing, so the
// card shows the game profile instead (UI-004).
export function shownImage(s: Server): string | undefined {
  const img = s.runtime?.container?.image;
  if (!img || img.startsWith('sha256:')) return undefined;
  return img;
}

// sinceOf is the instant a card's status holds since (SRV-009), as the panel
// gives it to every role; missing where it knows none. Without a state a
// fault counts from the status change, a running or starting container from
// its start, everything else has none (FB-15).
export function sinceOf(s: Server): string | undefined {
  if (s.runtime?.state) return s.runtime.state_since;
  const c = s.runtime?.container;
  if (!c) return undefined;
  const st = cardStatus(s);
  if (st === 'unknown') return undefined;
  const part = summaryOf(st);
  if (part === 'error') return s.status_since || undefined;
  if (part === 'running') return c.started_at || undefined;
  return undefined;
}

// LoadValue is one load value: share is what the bar shows in percent,
// missing where nothing bounds the value.
export type LoadValue = { value?: number; share?: number; warn: boolean };
export type Load = { cpu: LoadValue; ram: LoadValue & { limit?: number } };

// loadOf is the load of a card: CPU in percent of what the container may
// use (D-354), from an agent before 1.5 the plain value, and RAM in bytes.
// The panel tells a lasting overload (UI-030). A stopped server and stale
// values have no value; without a container part, which the API sends only
// to the RCON admin and the server admin in scope (UI-006), there is no
// load.
export function loadOf(s: Server): Load | undefined {
  const c = s.runtime?.container;
  if (!c) return undefined;
  if (c.state !== 'running' || c.stale) return noLoad;
  return {
    cpu: { value: c.cpu_load ?? c.cpu_percent, share: c.cpu_load, warn: !!c.cpu_overloaded },
    ram: ramOf(c.mem_bytes, c.mem_limit, c.mem_overloaded),
  };
}

const noLoad: Load = { cpu: { warn: false }, ram: { warn: false } };

// ramOf has a share only against a limit.
function ramOf(value?: number, max?: number, warn = false): Load['ram'] {
  const limit = max || undefined;
  const share = value !== undefined && limit ? Math.min(100, (value / limit) * 100) : undefined;
  return { value, limit, share, warn };
}

// hostLoadOf is the load of a host (AGT-018): CPU over all cores, RAM of
// all it has; without values, from an agent before 1.5, and with stale ones
// there is none.
export function hostLoadOf(h?: components['schemas']['HostLoad']): Load {
  if (!h || h.stale) return noLoad;
  return {
    cpu: { value: h.cpu_load, share: h.cpu_load, warn: !!h.cpu_overloaded },
    ram: ramOf(h.mem_bytes, h.mem_total, h.mem_overloaded),
  };
}

// ServerFacts are status, tone, since when and load of a server, derived
// once for its card on the overview and its node in the topology (FB-22).
export type ServerFacts = { status: CardStatus; tone: Tone; since?: string; load?: Load };

export function serverFacts(s: Server): ServerFacts {
  const status = cardStatus(s);
  return { status, tone: toneOf[status], since: sinceOf(s), load: loadOf(s) };
}
