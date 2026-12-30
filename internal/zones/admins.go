// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// The admin assignment of the servers (ROLE-012, Design 9.4): the RCON
// admin sets the admins of servers; areas and zones follow by M-1 to M-12.

// Decision kinds and choices of the preview (D-146, D-133).
const (
	KindPartial   = "partial"
	KindLastAdmin = "last_admin"

	ChoiceCopy       = "copy"
	ChoiceUnassigned = "unassigned"
	ChoiceAssignAll  = "assign_all"
	ChoiceKeep       = "keep"
	ChoiceDissolve   = "dissolve"
)

// ErrDecisionRequired is a missing or unknown decision of apply (422).
var ErrDecisionRequired = errors.New("decision_required")

// AdminSet is the admin set of one server.
type AdminSet struct {
	ServerID string
	AdminIDs []string
}

// Decision answers one decision of the preview.
type Decision struct{ ZoneID, Choice string }

// PendingDecision is a decision apply needs.
type PendingDecision struct {
	ZoneID, Kind string
	Options      []string
	Default      string
}

// Preview is what a change would do (M-4).
type Preview struct {
	BaseVersion int64
	Effects     []Effect
	Decisions   []PendingDecision
}

// Admins returns the version and the admin set of every live server; RCON
// admin only.
func (s *Service) Admins(ctx context.Context, a Actor) (int64, []AdminSet, error) {
	if !a.RCONAdmin {
		s.denied(ctx, a, "server_admins.read", "", "forbidden")
		return 0, nil, ErrForbidden
	}
	return adminSets(ctx, s.st.Queries)
}

func adminSets(ctx context.Context, q *sqlitedb.Queries) (int64, []AdminSet, error) {
	v, err := q.ServerAdminsVersion(ctx)
	if err != nil {
		return 0, nil, err
	}
	cur, err := currentAdmins(ctx, q)
	if err != nil {
		return 0, nil, err
	}
	out := []AdminSet{}
	for _, id := range slices.Sorted(maps.Keys(cur)) {
		out = append(out, AdminSet{ServerID: id, AdminIDs: cur[id]})
	}
	return v, out, nil
}

// currentAdmins maps every live server to its sorted admins.
func currentAdmins(ctx context.Context, q *sqlitedb.Queries) (map[string][]string, error) {
	srv, err := q.ListZonedServers(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListServerAdmins(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(srv))
	for _, r := range srv {
		out[r.ID] = []string{}
	}
	for _, r := range rows {
		if _, ok := out[r.ServerID]; ok {
			out[r.ServerID] = append(out[r.ServerID], r.UserID)
		}
	}
	return out, nil
}

// PreviewAdmins computes the effects of a change and the decisions it
// needs, without writing (M-4); a decision given counts, the others take
// their default. RCON admin only.
func (s *Service) PreviewAdmins(ctx context.Context, a Actor, changes []AdminSet, decisions []Decision) (Preview, error) {
	if !a.RCONAdmin {
		s.denied(ctx, a, "server_admins.preview", "", "forbidden")
		return Preview{}, ErrForbidden
	}
	// Written like apply and never committed: which invitations end is
	// the answer of the same query on the same state.
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return Preview{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	v, err := q.ServerAdminsVersion(ctx)
	if err != nil {
		return Preview{}, err
	}
	p, err := newPlan(ctx, q, changes, choices(decisions), true)
	if err != nil {
		return Preview{}, err
	}
	if err := p.write(ctx, q, a); err != nil {
		return Preview{}, err
	}
	stranded, err := q.ListStrandedInvites(ctx)
	if err != nil {
		return Preview{}, err
	}
	if n := len(stranded); n > 0 {
		p.effects = append(p.effects, Effect{Kind: "invites_withdrawn", Params: map[string]any{"count": n},
			Text: strconv.Itoa(n) + " open invitations are withdrawn"})
	}
	return Preview{BaseVersion: v, Effects: p.effects, Decisions: p.decisions}, nil
}

// choices maps the zones of decisions to their choice.
func choices(decisions []Decision) map[string]string {
	chosen := map[string]string{}
	for _, d := range decisions {
		chosen[d.ZoneID] = d.Choice
	}
	return chosen
}

// ApplyAdmins writes a change with all decisions, only on the version of
// the preview (409 otherwise); RCON admin only.
func (s *Service) ApplyAdmins(ctx context.Context, a Actor, changes []AdminSet, decisions []Decision, version *int64) (int64, []AdminSet, error) {
	if !a.RCONAdmin {
		s.denied(ctx, a, "server_admins.apply", "", "forbidden")
		return 0, nil, ErrForbidden
	}
	if version == nil {
		return 0, nil, ErrPrecondition
	}
	var v int64
	var sets []AdminSet
	err := s.write(ctx, func(q *sqlitedb.Queries, tx *sql.Tx) error {
		cur, err := q.ServerAdminsVersion(ctx)
		if err != nil {
			return err
		}
		if cur != *version {
			return ErrConflict
		}
		if err := s.apply(ctx, q, tx, a, changes, decisions, false); err != nil {
			return err
		}
		v, sets, err = adminSets(ctx, q)
		return err
	})
	return v, sets, err
}

// LeaveServerAdmin takes the actor out as admin of the servers, as a
// change of the admin assignment by himself (M-2, M-6 a), in tx: every
// decision takes its default, a zone that loses its last admin is kept.
func (s *Service) LeaveServerAdmin(ctx context.Context, tx *sql.Tx, a Actor, serverIDs []string) error {
	q := sqlitedb.New(tx)
	cur, err := currentAdmins(ctx, q)
	if err != nil {
		return err
	}
	var changes []AdminSet
	for _, id := range serverIDs {
		admins, ok := cur[id]
		if !ok || !slices.Contains(admins, a.UserID) {
			return ErrNotFound
		}
		changes = append(changes, AdminSet{ServerID: id, AdminIDs: slices.DeleteFunc(slices.Clone(admins), func(u string) bool { return u == a.UserID })})
	}
	return s.apply(ctx, q, tx, a, changes, nil, true)
}

// apply plans and writes a change in tx; with defaults every open decision
// takes its default.
func (s *Service) apply(ctx context.Context, q *sqlitedb.Queries, tx *sql.Tx, a Actor, changes []AdminSet, decisions []Decision, defaults bool) error {
	p, err := newPlan(ctx, q, changes, choices(decisions), defaults)
	if err != nil {
		return err
	}
	if err := p.write(ctx, q, a); err != nil {
		return err
	}
	if err := withdrawStranded(ctx, q, tx, a); err != nil {
		return err
	}
	if err := reconcileLists(ctx, q); err != nil {
		return err
	}
	for _, m := range p.moved {
		m.ActorID = a.UserID
		for _, f := range s.onMoved {
			if err := f(ctx, tx, m); err != nil {
				return err
			}
		}
	}
	return auditOK(ctx, tx, a, "server_admins.apply", "", map[string]any{"servers": changes, "decisions": decisions, "removed_assignments": p.removed})
}

// plan is a change of the admin assignment resolved into writes.
type plan struct {
	admins    map[string][]string // new admin set per changed server
	before    map[string][]string
	effects   []Effect
	decisions []PendingDecision
	// moves of servers into a zone ("" with area = Unassigned of area)
	serverTo map[string]target
	zoneArea map[string]string // zones that move as a whole (M-2)
	copies   []zoneCopy        // new zones (M-3 copy)
	dissolve []string          // zones dissolved (M-6 dissolve)
	removed  []string          // assignment IDs (M-12, M-6 dissolve)
	// ends are the last zones the removed assignments record (D-294,
	// D-298); one that keeps the last zone records none.
	ends  []sqlitedb.SetLastZoneParams
	moved []ZoneMoved
}

type target struct{ zone, area string }

type zoneCopy struct {
	from, area, name string
	servers          []string
	id               string
}

// newPlan resolves changes against the current state and collects the
// decisions; each needs a valid choice, or takes its default when defaults
// is set.
func newPlan(ctx context.Context, q *sqlitedb.Queries, changes []AdminSet, chosen map[string]string, defaults bool) (*plan, error) {
	cur, err := currentAdmins(ctx, q)
	if err != nil {
		return nil, err
	}
	p := &plan{admins: map[string][]string{}, before: cur, serverTo: map[string]target{}, zoneArea: map[string]string{}}
	next := maps.Clone(cur)
	for _, c := range changes {
		if _, ok := cur[c.ServerID]; !ok {
			return nil, ErrNotFound
		}
		if _, twice := p.admins[c.ServerID]; twice {
			return nil, &InvalidError{Code: "zone.server_twice", Detail: "servers: server " + c.ServerID + " is listed twice", Params: map[string]any{"id": c.ServerID}}
		}
		ids := slices.Compact(slices.Sorted(slices.Values(c.AdminIDs)))
		for _, id := range ids {
			if err := adminCandidate(ctx, q, id); err != nil {
				return nil, err
			}
		}
		p.admins[c.ServerID] = ids
		next[c.ServerID] = ids
	}

	zones, err := q.ListLiveZones(ctx)
	if err != nil {
		return nil, err
	}
	inZone := map[string]bool{}
	for _, z := range zones {
		servers, err := q.ListZoneServers(ctx, z.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range servers {
			inZone[id] = true
		}
		if len(servers) == 0 {
			continue
		}
		if err := p.zone(ctx, q, z, servers, next, chosen, defaults); err != nil {
			return nil, err
		}
	}
	// Servers without a zone go into the Unassigned zone of their area.
	for id := range next {
		if !inZone[id] {
			p.serverTo[id] = target{area: AreaKey(next[id])}
		}
	}
	// assign_all rewrites admin sets of whole zones: those servers count
	// as changed too.
	for id, admins := range next {
		if !slices.Equal(admins, cur[id]) {
			p.admins[id] = admins
		}
	}
	p.accessEffects()
	return p, nil
}

// adminCandidate: an admin is an active account without the RCON role.
func adminCandidate(ctx context.Context, q *sqlitedb.Queries, id string) error {
	u, err := q.GetRightsUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && (u.DeletedAt.Valid || u.DisabledAt.Valid || perm.Role(u.Role) == perm.RCONAdmin) {
		return &InvalidError{Code: "zone.admin_not_possible", Detail: "admin_ids: " + id + " cannot be a server admin", Params: map[string]any{"id": id}}
	}
	return err
}

// zone resolves one zone with servers (M-1 to M-3, M-6, M-12).
func (p *plan) zone(ctx context.Context, q *sqlitedb.Queries, z sqlitedb.Zone, servers []string, next map[string][]string, chosen map[string]string, defaults bool) error {
	groups := map[string][]string{}
	for _, id := range servers {
		k := AreaKey(next[id])
		groups[k] = append(groups[k], id)
	}
	if _, same := groups[z.AreaKey]; same && len(groups) == 1 {
		return nil
	}
	if z.IsUnassigned == 1 {
		// M-1: the servers go to the Unassigned zone of their new area.
		for k, ids := range groups {
			if k == z.AreaKey {
				continue
			}
			for _, id := range ids {
				p.serverTo[id] = target{area: k}
			}
			p.effects = append(p.effects, Effect{ZoneID: z.ID, Kind: "new_unassigned", ServerIDs: ids,
				Params: map[string]any{"count": len(ids)},
				Text:   strconv.Itoa(len(ids)) + " servers go to the Unassigned zone of their new admins"})
		}
		return nil
	}
	choice := func(kind string, options []string, def string) (string, error) {
		p.decisions = append(p.decisions, PendingDecision{ZoneID: z.ID, Kind: kind, Options: options, Default: def})
		c, ok := chosen[z.ID]
		if !ok && defaults {
			return def, nil
		}
		if !slices.Contains(options, c) {
			return "", fmt.Errorf("%w: zone %s needs one of %v", ErrDecisionRequired, z.ID, options)
		}
		return c, nil
	}
	if len(groups) > 1 {
		c, err := choice(KindPartial, []string{ChoiceCopy, ChoiceUnassigned, ChoiceAssignAll}, ChoiceCopy)
		if err != nil {
			return err
		}
		keep := keeper(groups, z.AreaKey)
		if c == ChoiceAssignAll {
			// Every server of the zone takes the new admin set of the
			// part that changed (the largest such part).
			delete(groups, z.AreaKey)
			k := keeper(groups, "")
			for _, id := range servers {
				next[id] = AdminsOf(k)
				if next[id] == nil {
					next[id] = []string{}
				}
			}
			// The decision is taken: no second one for the same zone.
			return p.wholeZone(ctx, q, z, k, nil, false)
		}
		p.effects = append(p.effects, Effect{ZoneID: z.ID, Kind: "zone_split", ServerIDs: servers,
			Params: map[string]any{"zone": z.Name, "count": len(groups)},
			Text:   "zone " + z.Name + " is split between " + strconv.Itoa(len(groups)) + " admin sets"})
		for k, ids := range groups {
			if k == keep {
				continue
			}
			if c == ChoiceUnassigned {
				for _, id := range ids {
					p.serverTo[id] = target{area: k}
				}
				continue
			}
			cp := zoneCopy{from: z.ID, area: k, name: z.Name, servers: ids}
			p.copies = append(p.copies, cp)
		}
		if keep != z.AreaKey {
			return p.wholeZone(ctx, q, z, keep, nil, false)
		}
		return nil
	}
	for k := range groups {
		return p.wholeZone(ctx, q, z, k, choice, true)
	}
	return nil
}

// keeper is the part of a split zone that keeps it: the part that stays
// in the zone's area, else the largest, ties by key.
func keeper(groups map[string][]string, area string) string {
	if _, ok := groups[area]; ok && area != "" {
		return area
	}
	keys := slices.Sorted(maps.Keys(groups))
	return slices.MaxFunc(keys, func(a, b string) int {
		return cmp.Or(cmp.Compare(len(groups[a]), len(groups[b])), cmp.Compare(b, a))
	})
}

// wholeZone moves a zone into area k (M-2), with M-6 when k has no admin
// and M-12 for its people who become admins.
func (p *plan) wholeZone(ctx context.Context, q *sqlitedb.Queries, z sqlitedb.Zone, k string,
	choice func(string, []string, string) (string, error), ask bool) error {
	if k == "" && ask {
		c, err := choice(KindLastAdmin, []string{ChoiceKeep, ChoiceDissolve}, ChoiceKeep)
		if err != nil {
			return err
		}
		p.effects = append(p.effects, Effect{ZoneID: z.ID, Kind: "last_admin", Params: map[string]any{"zone": z.Name}, Text: "zone " + z.Name + " loses its last admin"})
		if c == ChoiceDissolve {
			p.dissolve = append(p.dissolve, z.ID)
			servers, err := q.ListZoneServers(ctx, z.ID)
			if err != nil {
				return err
			}
			for _, id := range servers {
				p.serverTo[id] = target{area: ""}
			}
			as, err := q.ListZoneAssignmentRows(ctx, z.ID)
			if err != nil {
				return err
			}
			for _, x := range as {
				p.end(x, z.ID)
			}
			return nil
		}
	}
	p.zoneArea[z.ID] = k
	p.moved = append(p.moved, ZoneMoved{ZoneID: z.ID, FromArea: z.AreaKey, ToArea: k})
	p.effects = append(p.effects, Effect{ZoneID: z.ID, Kind: "zone_moves", Params: map[string]any{"zone": z.Name}, Text: "zone " + z.Name + " moves to its new admins as a whole"})
	as, err := q.ListZoneAssignmentRows(ctx, z.ID)
	if err != nil {
		return err
	}
	var promoted []string
	for _, x := range as {
		if slices.Contains(AdminsOf(k), x.UserID) {
			p.end(x, z.ID)
			promoted = append(promoted, x.UserID)
		}
	}
	if len(promoted) > 0 {
		p.effects = append(p.effects, Effect{ZoneID: z.ID, Kind: "promotion", UserIDs: promoted,
			Params: map[string]any{"count": len(promoted), "zone": z.Name},
			Text:   strconv.Itoa(len(promoted)) + " people of zone " + z.Name + " become its admins; their assignment ends"})
	}
	return nil
}

// end removes an assignment of zone with the structure change; its zone
// becomes the last zone of its user unless it keeps that (ROLE-017).
func (p *plan) end(x sqlitedb.ListZoneAssignmentRowsRow, zone string) {
	p.removed = append(p.removed, x.ID)
	if x.KeepLastZone == 0 {
		p.ends = append(p.ends, sqlitedb.SetLastZoneParams{ZoneID: sql.NullString{String: zone, Valid: true}, UserID: x.UserID})
	}
}

// accessEffects names the admins who gain or lose servers.
func (p *plan) accessEffects() {
	gained, lost := map[string][]string{}, map[string][]string{}
	for id, admins := range p.admins {
		for _, u := range admins {
			if !slices.Contains(p.before[id], u) {
				gained[u] = append(gained[u], id)
			}
		}
		for _, u := range p.before[id] {
			if !slices.Contains(admins, u) {
				lost[u] = append(lost[u], id)
			}
		}
	}
	for _, e := range []struct {
		kind, verb, code string
		m                map[string][]string
	}{
		{kind: "access_gained", verb: "gains", code: "effect.admin_gains", m: gained},
		{kind: "access_lost", verb: "loses", code: "effect.admin_loses", m: lost},
	} {
		for _, u := range slices.Sorted(maps.Keys(e.m)) {
			ids := slices.Sorted(slices.Values(e.m[u]))
			p.effects = append(p.effects, Effect{Kind: e.kind, UserIDs: []string{u}, ServerIDs: ids,
				Code: e.code, Params: map[string]any{"count": len(ids)},
				Text: "an admin " + e.verb + " " + strconv.Itoa(len(ids)) + " servers"})
		}
	}
}

// write stores the plan in the transaction of q.
func (p *plan) write(ctx context.Context, q *sqlitedb.Queries, a Actor) error {
	now := store.Now()
	for _, id := range slices.Sorted(maps.Keys(p.admins)) {
		if err := q.DeleteServerAdmins(ctx, id); err != nil {
			return err
		}
		for _, u := range p.admins[id] {
			if err := q.InsertServerAdmin(ctx, sqlitedb.InsertServerAdminParams{ServerID: id, UserID: u, AssignedBy: a.UserID, CreatedAt: now}); err != nil {
				return err
			}
		}
	}
	for _, id := range p.removed {
		if err := q.DeleteZoneAssignment(ctx, id); err != nil {
			return err
		}
	}
	for _, e := range p.ends {
		if err := q.SetLastZone(ctx, e); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.zoneArea)) {
		k := p.zoneArea[id]
		z, err := q.GetZone(ctx, id)
		if err != nil {
			return err
		}
		name, err := freeName(ctx, q, k, z.Name, id)
		if err != nil {
			return err
		}
		if err := q.SetZoneArea(ctx, sqlitedb.SetZoneAreaParams{AreaKey: k, Name: name, ID: id}); err != nil {
			return err
		}
	}
	for i := range p.copies {
		c := &p.copies[i]
		if err := c.write(ctx, q, a, now); err != nil {
			return err
		}
	}
	for _, id := range p.dissolve {
		if err := q.DeleteZone(ctx, sqlitedb.DeleteZoneParams{DeletedAt: sql.NullString{String: now, Valid: true}, ID: id}); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.serverTo)) {
		t := p.serverTo[id]
		zone := t.zone
		if zone == "" {
			var err error
			if zone, err = ensureUnassigned(ctx, q, t.area, a.UserID); err != nil {
				return err
			}
		}
		if err := q.SetServerZone(ctx, sqlitedb.SetServerZoneParams{ZoneID: zone, ID: id}); err != nil {
			return err
		}
	}
	return nil
}

// write adds the copy of a zone in its new area with the servers that
// changed and copies of the assignments, but not of new admins (M-3 a).
func (c *zoneCopy) write(ctx context.Context, q *sqlitedb.Queries, a Actor, now string) error {
	var err error
	if c.id, err = store.NewID(); err != nil {
		return err
	}
	name, err := freeName(ctx, q, c.area, c.name, c.id)
	if err != nil {
		return err
	}
	if err := q.InsertZone(ctx, sqlitedb.InsertZoneParams{ID: c.id, AreaKey: c.area, Name: name,
		CreatedBy: sql.NullString{String: a.UserID, Valid: true}, CreatedAt: now}); err != nil {
		return err
	}
	for _, id := range c.servers {
		if err := q.SetServerZone(ctx, sqlitedb.SetServerZoneParams{ZoneID: c.id, ID: id}); err != nil {
			return err
		}
	}
	as, err := q.ListZoneAssignmentRows(ctx, c.from)
	if err != nil {
		return err
	}
	for _, x := range as {
		if slices.Contains(AdminsOf(c.area), x.UserID) {
			continue
		}
		id, err := store.NewID()
		if err != nil {
			return err
		}
		if err := q.InsertAssignmentCopy(ctx, sqlitedb.InsertAssignmentCopyParams{ID: id, UserID: x.UserID, ZoneID: c.id,
			Role: x.Role, CommandListID: x.CommandListID, MayManageSupporters: x.MayManageSupporters, Status: x.Status,
			AssignedBy: a.UserID, CreatedAt: now, KeepLastZone: x.KeepLastZone}); err != nil {
			return err
		}
	}
	return nil
}

// withdrawStranded withdraws, as DELETE /invites/{id} does, the
// invitations that are not settled and name a dissolved zone (M-6) or,
// after a move, zones of more than one area (M-2, Design 9.3): nobody
// could manage or accept them any more. Each gets an audit entry.
func withdrawStranded(ctx context.Context, q *sqlitedb.Queries, tx *sql.Tx, a Actor) error {
	rows, err := q.ListStrandedInvites(ctx)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := q.DeleteInvite(ctx, r.ID); err != nil {
			return err
		}
		cause := "zones_in_several_areas"
		if r.Dissolved == 1 {
			cause = "zone_dissolved"
		}
		if _, err := audit.Write(ctx, tx, audit.Entry{
			Kind: audit.KindAdmin, ActorID: a.UserID, ActorRole: a.Role, SessionID: a.SessionID,
			TargetType: "invite", TargetID: r.ID, Action: "invite.delete", Result: audit.ResultOK,
			Payload: map[string]string{"cause": cause},
		}); err != nil {
			return err
		}
	}
	return nil
}

// listUse is one use of a list: an assignment, or an invitation that is
// not settled, in the area of its zone.
type listUse struct {
	invite bool
	id     string
}

// reconcileLists keeps the lists of assignments and of invitations that
// are not settled in the area of their zone (M-8, M-9): a list used only
// in one other area moves there; one used in several areas is copied into
// each other area.
func reconcileLists(ctx context.Context, q *sqlitedb.Queries) error {
	rows, err := q.ListAssignmentListAreas(ctx)
	if err != nil {
		return err
	}
	invites, err := q.ListInviteListAreas(ctx)
	if err != nil {
		return err
	}
	uses := map[string]map[string][]listUse{} // list → area → uses
	lists := map[string]sqlitedb.ListAssignmentListAreasRow{}
	add := func(r sqlitedb.ListAssignmentListAreasRow, u listUse) {
		if uses[r.CommandListID] == nil {
			uses[r.CommandListID] = map[string][]listUse{}
		}
		uses[r.CommandListID][r.AreaKey] = append(uses[r.CommandListID][r.AreaKey], u)
		lists[r.CommandListID] = r
	}
	for _, r := range rows {
		add(r, listUse{id: r.ID})
	}
	// An invitation names zones of one area: withdrawStranded ran before.
	for _, r := range invites {
		add(sqlitedb.ListAssignmentListAreasRow(r), listUse{invite: true, id: r.ID})
	}
	for _, id := range slices.Sorted(maps.Keys(uses)) {
		l, areas := lists[id], uses[id]
		home := l.ListArea.String
		if _, ok := areas[home]; ok && l.ListArea.Valid && len(areas) == 1 {
			continue
		}
		keys := slices.Sorted(maps.Keys(areas))
		if _, ok := areas[home]; !ok || !l.ListArea.Valid {
			// The list follows the first area; the others get copies.
			home = keys[0]
			if err := q.SetListArea(ctx, sqlitedb.SetListAreaParams{AreaKey: sql.NullString{String: home, Valid: true}, ID: id}); err != nil {
				return err
			}
		}
		for _, k := range keys {
			if k == home {
				continue
			}
			cp, err := copyList(ctx, q, l, k)
			if err != nil {
				return err
			}
			for _, u := range areas[k] {
				if err := setList(ctx, q, u, cp); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func setList(ctx context.Context, q *sqlitedb.Queries, u listUse, list string) error {
	if u.invite {
		return q.SetInviteList(ctx, sqlitedb.SetInviteListParams{CommandListID: sql.NullString{String: list, Valid: true}, ID: u.id})
	}
	return q.SetAssignmentList(ctx, sqlitedb.SetAssignmentListParams{CommandListID: list, ID: u.id})
}

func copyList(ctx context.Context, q *sqlitedb.Queries, l sqlitedb.ListAssignmentListAreasRow, area string) (string, error) {
	id, err := store.NewID()
	if err != nil {
		return "", err
	}
	name := l.ListName
	for i := 2; ; i++ {
		n, err := q.ListNameTaken(ctx, sqlitedb.ListNameTakenParams{OwnerID: l.OwnerID, Name: name})
		if err != nil {
			return "", err
		}
		if n == 0 {
			break
		}
		name = fmt.Sprintf("%s (%d)", l.ListName, i)
	}
	now := store.Now()
	if err := q.InsertListCopy(ctx, sqlitedb.InsertListCopyParams{ID: id, Name: name, OwnerID: l.OwnerID,
		AreaKey: sql.NullString{String: area, Valid: true}, CreatedAt: now, UpdatedAt: now}); err != nil {
		return "", err
	}
	entries, err := q.ListCommandListEntries(ctx, l.CommandListID)
	if err != nil {
		return "", err
	}
	for _, e := range entries {
		eid, err := store.NewID()
		if err != nil {
			return "", err
		}
		if err := q.InsertListEntryCopy(ctx, sqlitedb.InsertListEntryCopyParams{ID: eid, CommandListID: id, Path: e.Path, Passable: e.Passable}); err != nil {
			return "", err
		}
	}
	return id, nil
}
