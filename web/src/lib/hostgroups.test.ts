// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import type { Server } from '@/api/servers';
import { byAgent, hostCounts } from './hostgroups';

const now = new Date().toISOString();

function server(id: string, host?: { key: string; display_name?: string }, state?: string): Server {
  return {
    number: 1,
    version: 'v',
    id,
    name: id,
    groups: [],
    status: 'connected',
    status_since: now,
    host_group: host,
    runtime: state
      ? {
          kind: 'runtime',
          server_id: id,
          container: {
            name: id,
            state,
            restart_count: 0,
            restart_loop: false,
            stale: false,
            agent_connected: true,
          },
        }
      : undefined,
  } as Server;
}

describe('status summary of a group (UI-021)', () => {
  it('sums running, stopped and error', () => {
    const s = (id: string, state?: string, status: Server['status'] = 'connected') => ({
      ...server(id, { key: '1' }, state),
      status,
    });
    expect(
      hostCounts([
        s('run', 'running'),
        s('online'),
        s('stop', 'exited'),
        s('gone', 'unknown'),
        s('rcon', 'running', 'offline'),
        s('auth', undefined, 'auth_failed'),
      ] as Server[]),
    ).toEqual({ running: 2, stopped: 1, error: 3 });
  });

  it('counts the health and the named Docker states (UI-021, UI-011)', () => {
    const s = (id: string, state: string, health?: 'healthy' | 'starting' | 'unhealthy') => {
      const v = server(id, { key: '1' }, state);
      const c = v.runtime?.container;
      if (c) c.health = health;
      return v;
    };
    expect(
      hostCounts([
        s('ok', 'running', 'healthy'),
        s('boot', 'running', 'starting'),
        s('sick', 'running', 'unhealthy'),
        s('pause', 'paused'),
        s('again', 'restarting'),
        s('dead', 'dead'),
      ]),
    ).toEqual({ running: 2, stopped: 2, error: 2 });
  });
});

describe('hosts of the topology (UI-010, D-089)', () => {
  const on = (id: string, agent?: string, display?: string) =>
    ({
      ...server(id, display ? { key: 'k', display_name: display } : undefined),
      agent_id: agent,
    }) as Server;

  it('groups by agent, named hosts first by name, servers without agent apart', () => {
    const { hosts, rest } = byAgent([
      on('a', 'x'),
      on('b', 'y', 'Zulu'),
      on('c'),
      on('d', 'z', 'Alpha'),
      on('e', 'x'),
    ]);
    expect(hosts.map((h) => [h.agentId, h.displayName, h.servers.map((s) => s.id)])).toEqual([
      ['z', 'Alpha', ['d']],
      ['y', 'Zulu', ['b']],
      ['x', undefined, ['a', 'e']],
    ]);
    expect(rest.map((s) => s.id)).toEqual(['c']);
  });

  it('takes the name of the agent before the host group', () => {
    const { hosts } = byAgent([on('a', 'x', 'From group')], new Map([['x', 'From agent']]));
    expect(hosts[0]?.displayName).toBe('From agent');
  });
});
