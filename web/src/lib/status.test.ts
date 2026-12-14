// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import type { Server } from '@/api/servers';
import { cardStatus, loadOf, rconFailing, shownImage, sinceOf } from './status';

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

// FB-15, D-238: CPU in percent and RAM in GB; from 90 % (RAM against its
// limit) in the warning colour. Stopped and stale show no value; without a
// container part there is no load at all (UI-006).
describe('loadOf', () => {
  const gb = 2 ** 30;
  it('gives the values and warns from 90 %', () => {
    expect(
      loadOf(withContainer('running', { cpu_percent: 89.9, mem_bytes: 7 * gb, mem_limit: 8 * gb })),
    ).toEqual({
      cpu: { value: 89.9, warn: false },
      ram: { value: 7 * gb, limit: 8 * gb, warn: false },
    });
    expect(
      loadOf(withContainer('running', { cpu_percent: 90, mem_bytes: 7.2 * gb, mem_limit: 8 * gb })),
    ).toEqual({
      cpu: { value: 90, warn: true },
      ram: { value: 7.2 * gb, limit: 8 * gb, warn: true },
    });
  });
  it('warns for RAM only against a limit', () => {
    expect(loadOf(withContainer('running', { cpu_percent: 5, mem_bytes: 64 * gb }))?.ram).toEqual({
      value: 64 * gb,
      warn: false,
    });
  });
  it('shows no value for a stopped server or stale values', () => {
    const none = { cpu: { warn: false }, ram: { warn: false } };
    expect(loadOf(withContainer('exited', { cpu_percent: 95, mem_bytes: gb }))).toEqual(none);
    expect(loadOf(withContainer('running', { stale: true, cpu_percent: 95 }))).toEqual(none);
    expect(loadOf(withContainer('running'))).toEqual({
      cpu: { warn: false },
      ram: { warn: false },
    });
  });
  it('has no load without a container part', () => {
    expect(loadOf(base)).toBeUndefined();
  });
});
