// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package messages

import (
	"context"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/users"
)

// TestSystemMessage (D-140): a system message has no sender, goes to each
// recipient once and only to them, and counts against no sender limit.
func TestSystemMessage(t *testing.T) {
	s := newService(t)
	ctx := context.Background()
	a := request(t, s, perm.ServerAdmin)
	b := request(t, s, perm.Moderator)
	other := request(t, s, perm.Supporter)
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.SystemTx(ctx, tx, []string{a.Actor.ID, b.Actor.ID, a.Actor.ID}, "notice.moderator_left", "x left the zone Z as moderator.",
		map[string]any{"name": "x", "zone": "Z"})
	if err != nil || id == "" {
		t.Fatalf("system message = %q, %v", id, err)
	}
	if none, err := s.SystemTx(ctx, tx, nil, "notice.none", "nobody", nil); err != nil || none != "" {
		t.Fatalf("without recipients = %q, %v", none, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		req  users.Request
		want int
	}{{a, 1}, {b, 1}, {other, 0}} {
		page, err := s.List(ctx, r.req, 10, "", "")
		if err != nil || len(page.Items) != r.want {
			t.Errorf("%s sees %+v, %v; want %d", r.req.Pseudonym, page, err, r.want)
		}
		// D-339: the text is English, code and values name it.
		for _, m := range page.Items {
			if m.Code != "notice.moderator_left" || m.Text != "x left the zone Z as moderator." || len(m.Params) != 2 || m.Params["name"] != "x" || m.Params["zone"] != "Z" {
				t.Errorf("%s sees %+v", r.req.Pseudonym, m)
			}
		}
	}
	var n, sends int
	if err := s.st.DB.QueryRow(`SELECT count(*) FROM message_recipients WHERE message_id = ?`, id).Scan(&n); err != nil || n != 2 {
		t.Fatalf("recipients = %d, %v", n, err)
	}
	if err := s.st.DB.QueryRow(`SELECT count(*) FROM messages WHERE id = ? AND sender_id IS NULL AND sender_pseudonym = ?`, id, SystemSender).Scan(&n); err != nil || n != 1 {
		t.Fatalf("sender = %d, %v", n, err)
	}
	if err := s.st.DB.QueryRow(`SELECT count(*) FROM message_sends`).Scan(&sends); err != nil || sends != 0 {
		t.Fatalf("sends counted: %d, %v", sends, err)
	}
}
