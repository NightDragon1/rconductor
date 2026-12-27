// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import type { Server } from '@/api/servers';
import { cardStatus, loadOf, rconFailing, shownImage, sinceOf, summaryOf } from './status';

const base: Server = {
  number: 1,
  id: 's1',
  name: 'mc',
  groups: [],
  status: 'connected',
  status_since: '2026-11-03T10:00:00Z',
  version: 'v',
};

function withContainer(
  state: string,
  extra: Partial<NonNullable<NonNullable<Server['runtime']>['container']>> = {},
  status: Server['status'] = 'connected',
): Server {
  return {
    ...base,
    status,
    runtime: {
      kind: 'runtime',
      server_id: 's1',
      container: {
        name: 'mc',
        state,
        restart_count: 0,
        restart_loop: false,
        stale: false,
        agent_connected: true,
        ...extra,
      },
    },
  };
}

describe('cardStatus', () => {
  it('uses RCON alone without container data (UI-006)', () => {
    expect(cardStatus(base)).toBe('online');
    expect(cardStatus({ ...base, status: 'offline' })).toBe('offline');
    expect(cardStatus({ ...base, status: 'auth_failed' })).toBe('authFailed');
  });

  it('lets the container lead with agent data (UI-004)', () => {
    expect(cardStatus(withContainer('running'))).toBe('running');
    expect(cardStatus(withContainer('running', {}, 'offline'))).toBe('rconError');
    expect(cardStatus(withContainer('running', { restart_loop: true }))).toBe('restartLoop');
    expect(cardStatus(withContainer('exited', {}, 'offline'))).toBe('stopped');
    expect(cardStatus(withContainer('unknown', { stale: true }, 'offline'))).toBe('unknown');
  });

  it('counts only servers that should answer as RCON failures (UI-003)', () => {
    expect(rconFailing(withContainer('running', {}, 'auth_failed'))).toBe(true);
    expect(rconFailing({ ...base, status: 'offline' })).toBe(true);
    expect(rconFailing(withContainer('exited', {}, 'offline'))).toBe(false);
    expect(rconFailing(withContainer('running'))).toBe(false);
    expect(rconFailing(withContainer('running', { restart_loop: true }, 'offline'))).toBe(true);
  });

  it('counts RCON offline as a failure when the container state is unknown (UI-003)', () => {
    // No agent: the API sends no container part.
    expect(rconFailing({ ...base, status: 'offline' })).toBe(true);
    expect(rconFailing({ ...base, status: 'auth_failed' })).toBe(true);
    // The agent is gone: the state is unknown.
    expect(
      rconFailing(withContainer('unknown', { stale: true, agent_connected: false }, 'offline')),
    ).toBe(true);
    expect(rconFailing(withContainer('unknown', { stale: true, agent_connected: false }))).toBe(
      false,
    );
  });
});

describe('shownImage', () => {
  it('hides a bare digest (UI-004)', () => {
    expect(shownImage(withContainer('running', { image: 'sha256:abc' }))).toBeUndefined();
    expect(shownImage(withContainer('running', { image: 'itzg/minecraft-server' }))).toBe(
      'itzg/minecraft-server',
    );
    expect(shownImage(base)).toBeUndefined();
  });
});

// UI-021, UI-011: a running container with a healthcheck shows its result
// instead of running; without one, or from an agent that does not send it,
// running stays. Paused, restarting and dead keep their own name.
describe('container health and states', () => {
  it('shows the health of a running container', () => {
    expect(cardStatus(withContainer('running', { health: 'healthy' }))).toBe('healthy');
    expect(cardStatus(withContainer('running', { health: 'starting' }))).toBe('starting');
    expect(cardStatus(withContainer('running', { health: 'unhealthy' }))).toBe('unhealthy');
    expect(cardStatus(withContainer('running'))).toBe('running');
  });
  it('keeps restart loop and RCON error ahead of the health', () => {
    expect(cardStatus(withContainer('running', { health: 'healthy', restart_loop: true }))).toBe(
      'restartLoop',
    );
    expect(cardStatus(withContainer('running', { health: 'healthy' }, 'offline'))).toBe(
      'rconError',
    );
  });
  it('names paused, restarting and dead, and stops the rest', () => {
    expect(cardStatus(withContainer('paused'))).toBe('paused');
    expect(cardStatus(withContainer('restarting'))).toBe('restarting');
    expect(cardStatus(withContainer('dead'))).toBe('dead');
    expect(cardStatus(withContainer('exited', { health: 'unhealthy' }))).toBe('stopped');
    expect(cardStatus(withContainer('created'))).toBe('stopped');
  });
});

// FB-15: the card says since when its status holds. A fault counts from
// the status change, a running or starting container from its start;
// stopped cards and cards without container data have no matching time.
describe('sinceOf', () => {
  const started = '2026-12-01T08:00:00Z';
  it('takes the status change for a fault', () => {
    expect(sinceOf(withContainer('running', { started_at: started }, 'offline'))).toBe(
      base.status_since,
    );
    expect(sinceOf(withContainer('running', { restart_loop: true, started_at: started }))).toBe(
      base.status_since,
    );
    expect(sinceOf(withContainer('dead'))).toBe(base.status_since);
  });
  it('takes the container start for running and starting', () => {
    expect(sinceOf(withContainer('running', { started_at: started }))).toBe(started);
    expect(sinceOf(withContainer('running', { health: 'healthy', started_at: started }))).toBe(
      started,
    );
    expect(sinceOf(withContainer('running', { health: 'starting', started_at: started }))).toBe(
      started,
    );
  });
  it('has none for a stopped server or without container data', () => {
    expect(sinceOf(withContainer('exited', { started_at: started }))).toBeUndefined();
    expect(sinceOf(withContainer('unknown', { stale: true, started_at: started }))).toBeUndefined();
    expect(sinceOf(base)).toBeUndefined();
    expect(sinceOf({ ...base, status: 'offline' })).toBeUndefined();
  });
});

// CPU and RAM of a card: CPU in percent of what the container may use, the
// warning colour only as the panel reports a lasting overload (UI-030).
// Stopped and stale show no value; without a container part there is no
// load at all (UI-006).
describe('loadOf', () => {
  const gb = 2 ** 30;
  it('takes the CPU load and warns only as the panel says (UI-030)', () => {
    const c = { cpu_percent: 1140, cpu_load: 95, mem_bytes: 7.9 * gb, mem_limit: 8 * gb };
    expect(loadOf(withContainer('running', c))).toMatchObject({
      cpu: { value: 95, warn: false },
      ram: { value: 7.9 * gb, limit: 8 * gb, warn: false },
    });
    // The bars show the share of what the server may use (UI-029).
    expect(loadOf(withContainer('running', c))?.cpu.share).toBe(95);
    expect(loadOf(withContainer('running', c))?.ram.share).toBe(98.75);
    const over = { ...c, cpu_overloaded: true, mem_overloaded: true };
    expect(loadOf(withContainer('running', over))).toMatchObject({
      cpu: { value: 95, warn: true },
      ram: { value: 7.9 * gb, limit: 8 * gb, warn: true },
    });
  });
  it('keeps the plain CPU value of an agent before 1.5 without bar and warning', () => {
    const cpu = loadOf(withContainer('running', { cpu_percent: 240 }))?.cpu;
    expect(cpu).toMatchObject({ value: 240, warn: false });
    expect(cpu?.share).toBeUndefined();
  });
  it('has no limit for RAM where the container has none (D-360)', () => {
    const ram = loadOf(withContainer('running', { mem_bytes: 64 * gb, mem_limit: 0 }))?.ram;
    expect(ram).toMatchObject({ value: 64 * gb, warn: false });
    expect(ram?.limit).toBeUndefined();
    expect(ram?.share).toBeUndefined();
  });
  it('shows no value for a stopped server or stale values', () => {
    const none = { cpu: { warn: false }, ram: { warn: false } };
    const c = { cpu_load: 95, cpu_overloaded: true, mem_bytes: gb };
    expect(loadOf(withContainer('exited', c))).toEqual(none);
    expect(loadOf(withContainer('running', { ...c, stale: true }))).toEqual(none);
    expect(loadOf(withContainer('running'))).toEqual(none);
  });
  it('has no load without a container part', () => {
    expect(loadOf(base)).toBeUndefined();
  });
});

// SRV-009, UI-006, D-366: the panel gives every role the state of a server
// and since when it holds; admins see healthcheck and restart loop on top.
describe('state of the panel', () => {
  const since = '2026-12-14T07:00:00Z';
  type State = NonNullable<NonNullable<Server['runtime']>['state']>;
  const withState = (state: State, s: Server = base, state_since?: string): Server => ({
    ...s,
    runtime: { kind: 'runtime', server_id: 's1', ...s.runtime, state, state_since },
  });

  it.each([
    ['running', 'running', 'running'],
    ['stopped', 'stopped', 'stopped'],
    ['paused', 'paused', 'stopped'],
    ['restarting', 'restarting', 'stopped'],
    ['dead', 'dead', 'error'],
    ['rcon_error', 'rconError', 'error'],
    ['online', 'online', 'running'],
    ['offline', 'offline', 'error'],
    ['auth_failed', 'authFailed', 'error'],
    ['cert_mismatch', 'certMismatch', 'error'],
  ] as const)('%s shows as %s to a role without container data', (state, status, part) => {
    // RCON is down for a stopped server; the state decides, not RCON.
    const s = withState(state, { ...base, status: 'offline' }, since);
    expect(cardStatus(s)).toBe(status);
    expect(summaryOf(cardStatus(s))).toBe(part);
    expect(sinceOf(s)).toBe(since);
  });

  it('keeps healthcheck and restart loop for admins', () => {
    const c = (extra: object) => withContainer('running', extra);
    expect(cardStatus(withState('running', c({ health: 'starting' })))).toBe('starting');
    expect(cardStatus(withState('running', c({ health: 'unhealthy' })))).toBe('unhealthy');
    expect(cardStatus(withState('running', c({ restart_loop: true })))).toBe('restartLoop');
    expect(cardStatus(withState('rcon_error', c({ restart_loop: true })))).toBe('restartLoop');
    expect(cardStatus(withState('rcon_error', c({ health: 'healthy' })))).toBe('rconError');
  });

  it('shows the reachability while the agent is away, not an unknown state', () => {
    const c = withContainer('unknown', { stale: true, agent_connected: false, health: 'healthy' });
    expect(cardStatus(withState('online', c))).toBe('online');
    expect(cardStatus(withState('offline', c))).toBe('offline');
  });

  it('has no since where the panel gives none', () => {
    const c = withContainer('exited', { started_at: since });
    expect(sinceOf(withState('stopped', c))).toBeUndefined();
  });

  it('does not count a stopped server as an RCON failure for any role', () => {
    const down = { ...base, status: 'offline' as const };
    expect(rconFailing(withState('stopped', down))).toBe(false);
    expect(rconFailing(withState('rcon_error', down))).toBe(true);
    expect(rconFailing(withState('offline', down))).toBe(true);
  });
});
