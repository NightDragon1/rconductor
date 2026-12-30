// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { ForeignText } from '@/components/ForeignText';
import type { Player } from '@/lib/players';

// PlayerName shows a player with his ID, if the game tells one (SRV-010).
export function PlayerName({ p }: { p: Player }) {
  return (
    <>
      <ForeignText text={p.name} />
      {p.id && (
        <span className="ml-1.5 text-hint text-muted">
          <ForeignText text={p.id} />
        </span>
      )}
    </>
  );
}
