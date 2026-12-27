// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import type { Server } from '@/api/servers';
import type { Area, Zone } from '@/api/zones';
import { byZone } from './zones';

const server = (id: string, status: Server['status'] = 'connected'): Server => ({
  number: 1,
  version: 'v',
  id,
  name: id,
  groups: [],
  status,
  status_since: '2026-12-01T08:00:00Z',
});

const zone = (id: string, name: string, server_ids: string[], area_key = 'k1'): Zone => ({
  id,
  name,
  server_ids,
  area_key,
  is_unassigned: name === 'Unassigned',
  say_prefix: '',
  version: 'v',
});

const area = (key: string, ...names: string[]): Area => ({
  key,
  admins: names.map((n) => ({ id: n, pseudonym: n })),
  server_ids: [],
});

// UI-021, D-338: the cards by zone, never by its name.
describe('byZone', () => {
  it('sorts by name, keeps zones of one name apart and puts Unassigned last', () => {
    const groups = byZone(
      ['a', 'b', 'c', 'd', 'e'].map((id) => server(id)),
      [
        zone('z0', 'Unassigned', ['e']),
        zone('z1', 'Survival', ['a']),
        zone('z2', 'events', ['b', 'c'], 'k2'),
        zone('z3', 'events', ['d']),
      ],
      [area('k1', 'anna', 'ben'), area('k2', 'ben')],
      'en',
    );
    expect(groups.map((g) => [g.id, g.name, g.servers.map((s) => s.id), g.admins])).toEqual([
      ['z2', 'events', ['b', 'c'], ['ben']],
      ['z3', 'events', ['d'], ['anna', 'ben']],
      ['z1', 'Survival', ['a'], ['anna', 'ben']],
      ['z0', undefined, ['e'], ['anna', 'ben']],
    ]);
  });

  it('sorts in the order of the language', () => {
    // In Czech "ch" is a letter of its own, after h.
    const zones = [zone('1', 'Chata', ['a']), zone('2', 'Hora', ['b'])];
    const names = (lng: string) =>
      byZone([server('a'), server('b')], zones, [], lng).map((g) => g.name);
    expect(names('en')).toEqual(['Chata', 'Hora']);
    expect(names('cs')).toEqual(['Hora', 'Chata']);
  });

  it('leaves out a zone without a card and counts the status of the others', () => {
    const groups = byZone(
      [server('a'), server('b', 'offline')],
      [zone('z0', 'Unassigned', []), zone('z1', 'Core', ['a', 'b', 'gone'])],
      [],
      'en',
    );
    expect(groups).toHaveLength(1);
    expect(groups[0]?.counts).toEqual({ running: 1, stopped: 0, error: 1 });
  });

  it('keeps a server no zone names under Unassigned, so none is hidden', () => {
    const groups = byZone([server('a'), server('b')], [zone('z1', 'Core', ['a'])], [], 'en');
    expect(groups.map((g) => [g.name, g.servers.map((s) => s.id)])).toEqual([
      ['Core', ['a']],
      [undefined, ['b']],
    ]);
  });

  it('keeps 500 servers in 50 zones in order and fast', () => {
    const ids = Array.from({ length: 500 }, (_, i) => `s${i}`);
    const zones = Array.from({ length: 50 }, (_, z) =>
      zone(
        `z${z}`,
        `Zone ${String(z).padStart(2, '0')}`,
        ids.filter((_, i) => i % 50 === z),
      ),
    );
    const list = ids.map((id) => server(id));
    const t0 = performance.now();
    const groups = byZone(list, zones, [], 'en');
    expect(performance.now() - t0).toBeLessThan(100);
    expect(groups).toHaveLength(50);
    expect(groups[0]?.servers.map((s) => s.id).slice(0, 2)).toEqual(['s0', 's50']);
  });
});
