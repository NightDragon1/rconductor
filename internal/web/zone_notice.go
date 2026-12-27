// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/NightDragon1/rconductor/internal/zones"
)

// zoneMovedNotice tells the moderators and supporters of a zone, in the
// transaction of the move, that their zone went to other server admins
// (ROLE-012, D-140): a panel system message, never a mail. Invitations
// move with the zone through invite_zones (M-8).
func (s *apiServer) zoneMovedNotice(ctx context.Context, tx *sql.Tx, ev zones.ZoneMoved) error {
	q := s.store.Queries.WithTx(tx)
	to, err := q.ListZoneAssignmentUsers(ctx, ev.ZoneID)
	if err != nil || len(to) == 0 {
		return err
	}
	z, err := q.GetZone(ctx, ev.ZoneID)
	if err != nil {
		return err
	}
	_, err = s.messages.SystemTx(ctx, tx, to, "notice.zone_moved",
		fmt.Sprintf("The zone %s now belongs to other server admins.", z.Name), map[string]any{"zone": z.Name})
	return err
}
