// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { describe, expect, it } from 'vitest';
import { ownAreaLabel, ownAreaTitle } from './area';

const t = (k: string) => k;
const anna = { id: 'a', pseudonym: 'anna' };
const zones = [
  { area_key: 'a', name: 'Survival', is_unassigned: false },
  { area_key: 'a', name: 'Unassigned', is_unassigned: true },
  { area_key: 'b', name: 'PvP', is_unassigned: false },
];

// UI-021: hidden admins are not an area without an admin.
describe('the name of an area', () => {
  it('names the admins where the backend tells them', () => {
    expect(ownAreaLabel(t, { key: 'a', admins: [anna] }, zones)).toBe('anna');
    expect(ownAreaTitle(t, { key: 'a', admins: [anna] }, zones)).toBe('anna (Survival)');
  });

  it('names the zones where the admins are hidden', () => {
    expect(ownAreaLabel(t, { key: 'a', admins: [] }, zones)).toBe('Survival');
    expect(ownAreaTitle(t, { key: 'a', admins: [] }, zones)).toBe('Survival');
  });

  it('says "No admin" only for the servers without one', () => {
    expect(ownAreaLabel(t, { key: '', admins: [] }, zones)).toBe('zones.noAdmin');
  });
});
