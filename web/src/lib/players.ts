// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { components } from '@/api/schema';
import { stripCodes } from '@/lib/serverpage';

type PlayerList = components['schemas']['PlayerList'];

// playerCount is what the interface shows of a player list (PROT-003): the
// count (from the backend, or the number of names), the limit if the game
// tells it, and whether the game gives no names although players are on.
export function playerCount(p: PlayerList | undefined): {
  count: number;
  max?: number;
  noNames: boolean;
} {
  const names = p?.players.length ?? 0;
  const count = p?.count ?? names;
  return { count, max: p?.max, noNames: !!p?.available && names === 0 && count > 0 };
}

// Player is one entry to pick from: name is shown, value goes into the
// command (SRV-010, D-412).
export interface Player {
  name: string;
  value: string;
  id?: string;
  ping?: number;
}

// playersOf reads the player list for picking. A panel or game without
// entries gives names only, then the name is what goes in; color codes are
// no part of a name (SEC-006); an ID goes in as it is.
export function playersOf(p: PlayerList | undefined): Player[] {
  return (
    p?.entries?.map((e) => {
      const name = stripCodes(e.name);
      return { ...e, name, value: e.value === e.name ? name : e.value };
    }) ?? (p?.players ?? []).map(stripCodes).map((name) => ({ name, value: name }))
  );
}

// suggestable tells whether a player name is offered in the template form:
// a name with a space, a quote or a command separator would turn into more
// than one argument or another command, so it is not offered (CMD-004).
export function suggestable(name: string): boolean {
  return name !== '' && !/[\s;|&"'`\\]/.test(name);
}
