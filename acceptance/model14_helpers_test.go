// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

// Helpers of the acceptance tests of 1.4 (rights model without server
// groups, Design 9). Each test builds its own servers, users, zones and
// lists with unique names, so the tests do not depend on each other.
//
// The build tag rcd14 keeps them out of the run until the model is built
// (D-143); the tag goes when the feature flag model.v2 goes.

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const memberPassword = "Acct-Member-Password-14!"

func uniq(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return prefix + "-" + hex.EncodeToString(b)
}

type idOnly struct {
	ID string `json:"id"`
}

var profileCache string

func rconProfile(t *testing.T, a *client) string {
	t.Helper()
	if profileCache != "" {
		return profileCache
	}
	var profiles struct {
		Items []struct {
			ID       string `json:"id"`
			Protocol string `json:"protocol"`
		} `json:"items"`
	}
	a.do(http.MethodGet, "/profiles", nil).want(t, "GET /profiles", http.StatusOK).decode(t, &profiles)
	for _, p := range profiles.Items {
		if p.Protocol == "source-rcon" {
			profileCache = p.ID
			return p.ID
		}
	}
	t.Fatal("no profile with protocol source-rcon")
	return ""
}

// servers adds n servers through the RCON admin and returns their IDs.
func servers(t *testing.T, a *client, prefix string, n int) []string {
	t.Helper()
	var ids []string
	for i := 0; i < n; i++ {
		var s idOnly
		a.do(http.MethodPost, "/servers", map[string]any{
			"name": uniq(prefix), "profile_ids": []string{rconProfile(t, a)},
			"host": "127.0.0.1", "port": 27015, "password": "acct-rcon-14",
		}).want(t, "add server", http.StatusCreated).decode(t, &s)
		ids = append(ids, s.ID)
	}
	return ids
}

// member creates an account without any role through an invitation of the
// RCON admin (role member, D-144) and logs it in.
func member(t *testing.T, a *client, prefix string) (*client, string) {
	t.Helper()
	name := uniq(prefix)
	r := a.do(http.MethodPost, "/invites", map[string]any{"role": "member"}).want(t, "invite member "+name, http.StatusCreated)
	var inv struct {
		Token string `json:"token"`
	}
	r.decode(t, &inv)
	u := newClient(t)
	var su idOnly
	u.do(http.MethodPost, "/invites/redeem", map[string]string{"token": inv.Token, "pseudonym": name, "password": memberPassword}).
		want(t, "redeem "+name, http.StatusCreated).decode(t, &su)
	u.login(name, memberPassword)
	return u, su.ID
}

type serverAdmins struct {
	Version string `json:"version"`
	Servers []struct {
		ServerID string   `json:"server_id"`
		AdminIDs []string `json:"admin_ids"`
	} `json:"servers"`
}

type previewDecision struct {
	ZoneID  string   `json:"zone_id"`
	Kind    string   `json:"kind"`
	Options []string `json:"options"`
	Default string   `json:"default"`
}

type preview struct {
	BaseVersion string `json:"base_version"`
	Effects     []struct {
		ZoneID string `json:"zone_id"`
		Kind   string `json:"kind"`
	} `json:"effects"`
	Decisions []previewDecision `json:"decisions"`
}

// adminChange is one entry of a change of the admin assignment: the new
// admin set of a server.
type adminChange struct {
	ServerID string   `json:"server_id"`
	AdminIDs []string `json:"admin_ids"`
}

// previewAdmins asks for the preview of a change (M-4) through c.
func previewAdmins(t *testing.T, c *client, change []adminChange) (preview, response) {
	t.Helper()
	r := c.do(http.MethodPost, "/server-admins/preview", map[string]any{"servers": change})
	var p preview
	if r.status == http.StatusOK {
		r.decode(t, &p)
	}
	return p, r
}

// setAdmins applies a change of the admin assignment through the RCON
// admin with the default of every decision the preview asks for, and
// returns the preview.
func setAdmins(t *testing.T, a *client, change []adminChange) preview {
	t.Helper()
	p, r := previewAdmins(t, a, change)
	r.want(t, "preview admins", http.StatusOK)
	decisions := []map[string]string{}
	for _, d := range p.Decisions {
		decisions = append(decisions, map[string]string{"zone_id": d.ZoneID, "choice": d.Default})
	}
	a.do(http.MethodPost, "/server-admins/apply", map[string]any{"servers": change, "decisions": decisions},
		"If-Match", etagOf(p.BaseVersion)).want(t, "apply admins", http.StatusOK)
	return p
}

func etagOf(v string) string { return `"` + v + `"` }

func each(ids []string, admins ...string) []adminChange {
	var out []adminChange
	for _, id := range ids {
		out = append(out, adminChange{ServerID: id, AdminIDs: admins})
	}
	return out
}

type zone struct {
	ID           string   `json:"id"`
	AreaKey      string   `json:"area_key"`
	Name         string   `json:"name"`
	IsUnassigned bool     `json:"is_unassigned"`
	SayPrefix    string   `json:"say_prefix"`
	Version      string   `json:"version"`
	ServerIDs    []string `json:"server_ids"`
}

func zones(t *testing.T, c *client) []zone {
	t.Helper()
	var l struct {
		Items []zone `json:"items"`
	}
	c.do(http.MethodGet, "/zones", nil).want(t, "GET /zones", http.StatusOK).decode(t, &l)
	return l.Items
}

// zoneOf returns the zone of a server as c sees it.
func zoneOf(t *testing.T, c *client, serverID string) zone {
	t.Helper()
	for _, z := range zones(t, c) {
		if slices.Contains(z.ServerIDs, serverID) {
			return z
		}
	}
	t.Fatalf("server %s is in no zone the caller sees", serverID)
	return zone{}
}

func getZone(t *testing.T, c *client, id string) (zone, string) {
	t.Helper()
	var z zone
	c.do(http.MethodGet, "/zones/"+id, nil).want(t, "GET zone", http.StatusOK).decode(t, &z)
	return z, z.Version
}

// newZone adds a zone in the area of the given server and moves the
// servers into it.
func newZone(t *testing.T, c *client, name string, serverIDs ...string) zone {
	t.Helper()
	area := zoneOf(t, c, serverIDs[0]).AreaKey
	var z zone
	c.do(http.MethodPost, "/zones", map[string]any{"area_key": area, "name": name}).want(t, "add zone "+name, http.StatusCreated).decode(t, &z)
	c.do(http.MethodPost, "/zones/"+z.ID+"/servers", map[string]any{"server_ids": serverIDs}).want(t, "move servers into "+name, http.StatusOK)
	z, _ = getZone(t, c, z.ID)
	return z
}

// areaKey is the canonical key of an admin set (Design 9.1): the sorted
// user IDs, joined by commas.
func areaKey(ids ...string) string {
	s := slices.Clone(ids)
	slices.Sort(s)
	return strings.Join(s, ",")
}

type entry struct {
	Path     string `json:"path"`
	Passable bool   `json:"passable"`
}

// list adds a command list in an area.
func list(t *testing.T, c *client, area string, entries ...entry) string {
	t.Helper()
	var l idOnly
	c.do(http.MethodPost, "/command-lists", map[string]any{"name": uniq("list"), "area_key": area, "entries": entries}).
		want(t, "add command list", http.StatusCreated).decode(t, &l)
	return l.ID
}

type assignment struct {
	ID                  string `json:"id"`
	UserID              string `json:"user_id"`
	ZoneID              string `json:"zone_id"`
	Role                string `json:"role"`
	CommandListID       string `json:"command_list_id"`
	MayManageSupporters bool   `json:"may_manage_supporters"`
	Status              string `json:"status"`
	Version             string `json:"version"`
}

func assign(c *client, body map[string]any) response {
	return c.do(http.MethodPost, "/assignments", body)
}

// mustAssign creates an assignment and returns it.
func mustAssign(t *testing.T, c *client, body map[string]any) assignment {
	t.Helper()
	var as assignment
	assign(c, body).want(t, "assign", http.StatusCreated).decode(t, &as)
	return as
}

// supportersOn switches supporters on globally (ROLE-006).
func supportersOn(t *testing.T, a *client) {
	t.Helper()
	_, etag := settings(t, a)
	a.do(http.MethodPatch, "/settings", map[string]any{"supporters.enabled": true}, "If-Match", etag).
		want(t, "supporters on", http.StatusOK)
}

// area is a small installation for one test: one server admin with n
// servers in one zone, a list with a passable and a locked command, and a
// moderator in the zone who may manage supporters.
type area struct {
	admin     *client
	adminID   string
	servers   []string
	zone      zone
	list      string
	mod       *client
	modID     string
	modAssign assignment
}

func newArea(t *testing.T, a *client, n int) area {
	t.Helper()
	supportersOn(t, a)
	var ar area
	ar.admin, ar.adminID = member(t, a, "sa")
	ar.servers = servers(t, a, "srv", n)
	setAdmins(t, a, each(ar.servers, ar.adminID))
	ar.zone = newZone(t, ar.admin, uniq("zone"), ar.servers...)
	ar.list = list(t, ar.admin, ar.zone.AreaKey, entry{"say", true}, entry{"kick", false})
	ar.mod, ar.modID = member(t, a, "mod")
	ar.modAssign = mustAssign(t, ar.admin, map[string]any{"user_id": ar.modID, "zone_id": ar.zone.ID, "role": "moderator",
		"command_list_id": ar.list, "may_manage_supporters": true})
	return ar
}

// createdInvite is the answer to POST /invites (InviteCreated).
type createdInvite struct {
	Invite struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"invite"`
	Token string `json:"token"`
}
