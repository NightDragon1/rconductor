// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// TestF174WritesReadThroughTheirTransaction (Design 9.1, ROLE-014,
// ROLE-015, M-9): the checks a write repeats under its lock read through
// its transaction. With two connections, parallel assignments, invitations
// and list changes all finish, none waits for a second connection until
// the busy timeout.
func TestF174WritesReadThroughTheirTransaction(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	f.st.DB.SetMaxOpenConns(2)
	sa := f.as("sa")
	const n = 4
	people, lists, versions := make([]string, n), make([]string, n), make([]*int64, n)
	for i := range n {
		people[i] = storetest.CreateUser(t, f.st, storetest.User{Pseudonym: fmt.Sprintf("p%d", i), Role: "member"})
		lists[i] = fmt.Sprintf("pl%d", i)
		f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES (?1, ?1, ?2, ?2, 't', 't')`, lists[i], f.ids["sa"])
		versions[i] = f.version("command_lists", lists[i])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	errs := make(chan error, 3*n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			_, err := f.svc.CreateAssignment(ctx, sa, AssignmentInput{UserID: people[i], ZoneID: f.ids["z1"], Role: perm.Moderator, CommandListID: "l1"})
			errs <- err
		})
		wg.Go(func() {
			name := lists[i] + "-renamed"
			_, err := f.svc.UpdateCommandList(ctx, sa, lists[i], &name, nil, versions[i])
			errs <- err
		})
		wg.Go(func() {
			_, _, err := iv.CreateInZones(ctx, sa, ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{f.ids["z1"]}, CommandListID: "l1"})
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("parallel write: %v", err)
		}
	}
	if got := f.count(`SELECT count(*) FROM assignments WHERE zone_id = ? AND command_list_id = 'l1' AND user_id <> ?`, f.ids["z1"], f.ids["m"]); got != n {
		t.Errorf("assignments = %d, want %d", got, n)
	}
	if got := f.count(`SELECT count(*) FROM command_lists WHERE name LIKE 'pl%-renamed'`); got != n {
		t.Errorf("renamed lists = %d, want %d", got, n)
	}
	if got := f.count(`SELECT count(*) FROM invites WHERE created_by = ? AND command_list_id = 'l1'`, f.ids["sa"]); got != n {
		t.Errorf("invitations = %d, want %d", got, n)
	}
}

// TestF175ListInUseStaysUntilTheWrite (D-156, M-9): an assignment or an
// invitation made with a list between the check of a delete and its write
// keeps the list: the delete answers 422 and the list stays.
func TestF175ListInUseStaysUntilTheWrite(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	za := f.as("za")
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES
		('use1', 'use1', ?1, ?1, 't', 't'), ('use2', 'use2', ?1, ?1, 't', 't')`, f.ids["za"])
	for _, c := range []struct {
		list string
		use  func() error
	}{
		{"use1", func() error {
			_, err := f.svc.CreateAssignment(ctx, za, AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "use1"})
			return err
		}},
		{"use2", func() error {
			_, _, err := iv.CreateInZones(ctx, za, ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "use2"})
			return err
		}},
	} {
		var useErr error
		f.svc.beforeTx = func() { useErr = c.use() }
		err := f.svc.DeleteCommandList(ctx, za, c.list)
		f.svc.beforeTx = nil
		if useErr != nil {
			t.Fatalf("%s: use in between: %v", c.list, useErr)
		}
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("%s: delete = %v, want invalid", c.list, err)
		}
		if f.count(`SELECT count(*) FROM command_lists WHERE id = ? AND deleted_at IS NULL`, c.list) != 1 {
			t.Errorf("%s: a list in use was deleted", c.list)
		}
	}
}

// TestF173InvitesOfADeletedZone (ROLE-015, ROLE-013): an invitation into
// a zone deleted since is none of another server admin's: his list leaves
// it out without an error, approve and withdraw answer 404.
func TestF173InvitesOfADeletedZone(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	inv, _, err := iv.CreateInZones(ctx, f.as("sa"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{f.ids["z1"]}, CommandListID: "l1"})
	if err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE zones SET deleted_at = 't' WHERE id = ?`, f.ids["z1"])
	sa2 := f.as("sa2")
	list, err := iv.ListZoneInvites(ctx, sa2)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	for _, l := range list {
		if l.ID == inv.ID {
			t.Error("the invitation of a deleted zone is listed for another server admin")
		}
	}
	if _, err := iv.ApproveInvite(ctx, sa2, inv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("approve: %v, want not found", err)
	}
	if err := iv.Delete(ctx, sa2, inv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("withdraw: %v, want not found", err)
	}
}

// goneServerZones reports a server of the area as gone when its admin
// leaves, as the structure does for one deleted since it was read.
type goneServerZones struct{ fakeZones }

func (goneServerZones) LeaveServerAdmin(context.Context, *sql.Tx, zones.Actor, []string) error {
	return zones.ErrNotFound
}

// TestF173LeaveAnAreaWithAServerGone (M-2, M-6 a): a server of the area
// deleted between the read and the leave answers 404, not an error.
func TestF173LeaveAnAreaWithAServerGone(t *testing.T) {
	f := newZoneFixture(t)
	f.svc.UseStructure(goneServerZones{fakeZones{f.st}})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := f.svc.LeaveAssignment(ctx, f.as("za"), "area:"+f.ids["za"], f.notices); !errors.Is(err, ErrNotFound) {
		t.Fatalf("leave: %v, want not found", err)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action = 'server_admin.leave' AND result = 'denied'`) != 1 {
		t.Error("the refused leave is not audited")
	}
}
