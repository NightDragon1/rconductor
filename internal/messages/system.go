// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package messages

import (
	"context"
	"database/sql"
	"slices"

	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// SystemSender is the name a system message shows as its sender; it has
// no sender ID (D-140).
const SystemSender = "RCONductor"

// SystemTx writes a system message of the panel to the users in tx: the
// notices of the rights model 1.4 such as a leave (D-140). It goes only
// to the panel, never by mail, and counts against no limit of a sender.
// It returns the ID of the message, empty if there is no recipient.
func (s *Service) SystemTx(ctx context.Context, tx *sql.Tx, to []string, text string) (string, error) {
	to = slices.Compact(slices.Sorted(slices.Values(to)))
	if len(to) == 0 {
		return "", nil
	}
	id, err := store.NewID()
	if err != nil {
		return "", err
	}
	q := sqlitedb.New(tx)
	if err := q.InsertMessage(ctx, sqlitedb.InsertMessageParams{
		ID: id, SenderPseudonym: SystemSender, Audience: "users", Text: text, CreatedAt: store.Now(),
	}); err != nil {
		return "", err
	}
	for _, u := range to {
		if err := q.InsertMessageRecipient(ctx, sqlitedb.InsertMessageRecipientParams{MessageID: id, UserID: u}); err != nil {
			return "", err
		}
	}
	return id, nil
}

// Announce tells the open sockets of the recipients about a system
// message after its transaction committed.
func (s *Service) Announce(to []string, id string) {
	if id != "" {
		s.publish(to, "message", id, "")
	}
}
