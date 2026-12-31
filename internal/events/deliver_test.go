// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package events

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/connmgr"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// deliverStore has the server s with the server admins kept and lost.
func deliverStore(t *testing.T) (st *store.Store, kept, lost string) {
	t.Helper()
	st = storetest.New(t)
	admin := storetest.CreateUser(t, st, storetest.User{Pseudonym: "a", Role: "rcon_admin"})
	kept = storetest.CreateUser(t, st, storetest.User{Pseudonym: "k"})
	lost = storetest.CreateUser(t, st, storetest.User{Pseudonym: "l"})
	for _, q := range []string{
		`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z', '', 'z', 't')`,
		`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES ('s', 's', 'z', 't', 't')`,
		`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s', '` + kept + `', '` + admin + `', 't'), ('s', '` + lost + `', '` + admin + `', 't')`,
	} {
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	return st, kept, lost
}

// publish sends one event of every topic of the server s.
func publish(h *Hub) {
	h.PublishAgentData("s", "feed", "f")
	h.PublishAgentData("s", "logs", "l")
	h.PublishMetrics("s", "m", "m")
	h.PublishStatus("s", connmgr.Connected, time.Time{})
}

// received returns the topics a client got events of since the last look.
func received(c *client) string {
	var got []string
	for len(c.out) > 0 {
		m := string(<-c.out)
		for _, kind := range serverTopics {
			if strings.Contains(m, `"type":"event","topic":"server.s.`+kind+`"`) {
				got = append(got, kind)
			}
		}
	}
	return strings.Join(got, " ")
}

var serverTopics = []string{"feed", "logs", "metrics", "status"}

// TestF183DeliverChecksRights (ROLE-011): every event of a server goes only
// to who may follow the topic now, also before the subscriptions were looked
// at again. The hub here never does that by itself.
func TestF183DeliverChecksRights(t *testing.T) {
	st, kept, lost := deliverStore(t)
	log := logging.New(io.Discard, "panel", config.Log{}).Module("events")
	c := perm.NewChecker(st, log)
	h := &Hub{perm: c, log: log, clients: map[*client]bool{}}
	join := func(user string) *client {
		cl := &client{out: make(chan []byte, 16), subs: map[string]*subscription{}, cancel: func() {}}
		cl.p.UserID, cl.p.SessionHash = user, "0123456789abcdef"
		for _, kind := range serverTopics {
			topic := "server.s." + kind
			cl.subs[topic] = &subscription{topic: topic, server: "s", kind: kind, ready: true}
		}
		h.clients[cl] = true
		return cl
	}
	const all = "feed logs metrics status"
	k, l := join(kept), join(lost)
	publish(h)
	if a, b := received(k), received(l); a != all || b != all {
		t.Fatalf("the server admins got %q and %q, want %q each", a, b, all)
	}

	if _, err := st.DB.Exec(`DELETE FROM server_admins WHERE user_id = ?`, lost); err != nil {
		t.Fatal(err)
	}
	c.Invalidate()
	publish(h)
	if got := received(k); got != all {
		t.Errorf("who kept the server got %q, want %q", got, all)
	}
	if got := received(l); got != "" {
		t.Errorf("who lost the server got %q", got)
	}

	// Rights that cannot be read are no rights.
	c.Invalidate()
	if err := st.DB.Close(); err != nil {
		t.Fatal(err)
	}
	publish(h)
	if got := received(k); got != "" {
		t.Errorf("without readable rights: %q", got)
	}
}

type currentLogs struct{}

func (currentLogs) Current(context.Context, string, string, bool) (any, bool) { return "first", true }
func (currentLogs) FollowLogs(context.Context, string) func()                 { return func() {} }

// onSubscribed calls f when the hub logs a new subscription.
type onSubscribed struct {
	slog.Handler
	f func()
}

func (o onSubscribed) Handle(ctx context.Context, r slog.Record) error {
	if r.Message == "subscribed" {
		o.f()
	}
	return o.Handler.Handle(ctx, r)
}
func (o onSubscribed) WithAttrs([]slog.Attr) slog.Handler { return o }
func (o onSubscribed) WithGroup(string) slog.Handler      { return o }

// TestF183FirstStateChecksRights (ROLE-011): the state a new subscription
// begins with follows the same rights, up to the moment it is sent.
func TestF183FirstStateChecksRights(t *testing.T) {
	for _, tc := range []struct {
		name  string
		after func(*testing.T, *store.Store, string)
		first bool
	}{
		{"kept", func(*testing.T, *store.Store, string) {}, true},
		{"server lost", func(t *testing.T, st *store.Store, user string) {
			if _, err := st.DB.Exec(`DELETE FROM server_admins WHERE user_id = ?`, user); err != nil {
				t.Error(err)
			}
		}, false},
		{"rights not readable", func(t *testing.T, st *store.Store, _ string) {
			if err := st.DB.Close(); err != nil {
				t.Error(err)
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, _, user := deliverStore(t)
			c := perm.NewChecker(st, logging.New(io.Discard, "panel", config.Log{}).Module("perm"))
			done := false
			h := &Hub{perm: c, clients: map[*client]bool{}, agentViews: currentLogs{},
				limits: func(context.Context) Limits { return Limits{SubsPerSocket: 9} },
				log: slog.New(onSubscribed{slog.NewTextHandler(io.Discard, nil), func() {
					tc.after(t, st, user)
					c.Invalidate()
					done = true
				}})}
			cl := &client{out: make(chan []byte, 16), subs: map[string]*subscription{}, cancel: func() {}}
			cl.p.UserID, cl.p.SessionHash = user, "0123456789abcdef"
			h.subscribe(context.Background(), cl, "server.s.logs")
			if !done {
				t.Fatal("not subscribed")
			}
			var got strings.Builder
			for len(cl.out) > 0 {
				got.Write(<-cl.out)
			}
			if first := strings.Contains(got.String(), `"data":"first"`); first != tc.first {
				t.Errorf("first state sent = %v, want %v: %s", first, tc.first, got.String())
			}
			if revoked := strings.Contains(got.String(), ReasonRevoked); revoked == tc.first {
				t.Errorf("subscription ended = %v: %s", revoked, got.String())
			}
		})
	}
}
