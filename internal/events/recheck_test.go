// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package events

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestRecheckClientWithdraws (ROLE-011, D-129): the check of one socket,
// which runs before each of its messages, ends a subscription to a server
// the user lost, with the session untouched.
func TestRecheckClientWithdraws(t *testing.T) {
	st := storetest.New(t)
	ctx := context.Background()
	log := logging.New(io.Discard, "panel", config.Log{}).Module("events")
	c := perm.NewChecker(st, log)
	c.UseModelV2()
	admin := storetest.CreateUser(t, st, storetest.User{Pseudonym: "a", Role: "rcon_admin"})
	mod := storetest.CreateUser(t, st, storetest.User{Pseudonym: "m", Role: "supporter"})
	for _, q := range []string{
		`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z', '', 'z', 't')`,
		`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES ('s', 's', 'z', 't', 't')`,
		`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES ('l', 'l', '` + admin + `', 't', 't')`,
		`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('as', '` + mod + `', 'z', 'moderator', 'l', '` + admin + `', 't')`,
	} {
		if _, err := st.DB.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	h := &Hub{perm: c, log: log, clients: map[*client]bool{}}
	cl := &client{out: make(chan []byte, 4), subs: map[string]*subscription{}}
	cl.p.UserID, cl.p.SessionHash = mod, "0123456789abcdef"
	cl.subs["server.s.console"] = &subscription{topic: "server.s.console", server: "s", kind: "console", ready: true}
	h.recheckClient(ctx, cl)
	if len(cl.subs) != 1 || len(cl.out) != 0 {
		t.Fatal("a subscription within the rights was withdrawn")
	}
	if _, err := st.DB.ExecContext(ctx, `DELETE FROM assignments WHERE id = 'as'`); err != nil {
		t.Fatal(err)
	}
	c.Invalidate()
	h.recheckClient(ctx, cl)
	if len(cl.subs) != 0 {
		t.Fatal("subscription kept after the assignment was removed")
	}
	if got := string(<-cl.out); !strings.Contains(got, `"topic":"server.s.console"`) || !strings.Contains(got, ReasonRevoked) {
		t.Errorf("message = %s", got)
	}
}
