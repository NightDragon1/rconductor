// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package messages

import (
	"context"
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/users"
)

// TestF163RoleFromTheServersNotTheAccount: from the model 1.4 on every
// account but the RCON admin carries the role member (D-147). Sending and
// reading take the role from the servers (MSG-001, MSG-002): a server admin
// sends to the moderators of his scope, the moderator reads it, and a
// member without any role on a server sends nothing.
func TestF163RoleFromTheServersNotTheAccount(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	srv := storetest.CreateServer(t, s.st, "", "srv-f163")
	sa := storetest.CreateUser(t, s.st, storetest.User{Pseudonym: "sa-f163"})
	storetest.ServerAdmin(t, s.st, sa, srv)
	mod := storetest.CreateUser(t, s.st, storetest.User{Pseudonym: "mod-f163"})
	storetest.Assign(t, s.st, storetest.Assignment{User: mod, Servers: []string{srv}})
	plain := storetest.CreateUser(t, s.st, storetest.User{Pseudonym: "member-f163"})
	as := func(id string) users.Request {
		return users.Request{Actor: perm.Actor{ID: id, Role: users.RoleMember}, Pseudonym: id}
	}

	m, err := s.Send(ctx, as(sa), Input{Text: "to the moderators", Audience: AudienceScopeModerators})
	if err != nil {
		t.Fatalf("server admin with a member account sends: %v", err)
	}
	p, err := s.List(ctx, as(mod), 50, "", "")
	if err != nil {
		t.Fatalf("moderator with a member account lists: %v", err)
	}
	if len(p.Items) != 1 || p.Items[0].ID != m.ID {
		t.Fatalf("moderator sees %v, want the message %s", p.Items, m.ID)
	}
	if _, err := s.Get(ctx, as(mod), m.ID); err != nil {
		t.Fatalf("moderator reads: %v", err)
	}
	if _, err := s.Send(ctx, as(plain), Input{Text: "hi", Audience: AudienceScope}); !errors.Is(err, users.ErrForbidden) {
		t.Fatalf("member without a role sends: %v, want forbidden", err)
	}
	if p, err := s.List(ctx, as(plain), 50, "", ""); err != nil || len(p.Items) != 0 {
		t.Fatalf("member without a role lists %v, %v; want an empty page", p.Items, err)
	}
}
