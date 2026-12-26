// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package migrations

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/foreign"
	"github.com/NightDragon1/rconductor/internal/logging"
)

// 00027: the data of the old rights model moves into the model 1.4
// (ROLE-018, Design 9.2, M-10). One connection with foreign keys off, one
// explicit transaction (pattern of 00007): server admins from the admin
// scopes, per area one zone per access pattern, assignments with the
// effective list of each person, lists per area, the say prefix per zone,
// accounts as member; then users, servers and settings are built again in
// their final form (sqlite_final/model14.sql) with their indexes and
// triggers. Any error, also a failed foreign key check, rolls everything
// back: the database stays at 00026.

//go:embed sqlite_final/model14.sql
var model14Final string

var (
	faultMu      sync.Mutex
	model14Fault func(step string) error
)

// InjectModel14Fault makes 00027 call f after each step and fail with its
// error; restore removes it. Only for the abort test (Design 9.2).
func InjectModel14Fault(f func(step string) error) (restore func()) {
	faultMu.Lock()
	model14Fault = f
	faultMu.Unlock()
	return func() {
		faultMu.Lock()
		model14Fault = nil
		faultMu.Unlock()
	}
}

func model14Step(step string) error {
	faultMu.Lock()
	f := model14Fault
	faultMu.Unlock()
	if f == nil {
		return nil
	}
	return f(step)
}

// sayPrefixMax is sayconf.MaxPrefix; that package is out of reach here.
const sayPrefixMax = 16

func model14Up(ctx context.Context, db *sql.DB) error {
	return withoutForeignKeysTx(ctx, db, func(tx *sql.Tx) error {
		m := &model14{ctx: ctx, tx: tx, now: time.Now().UTC().Format(timeLayout), log: loggerFrom(ctx),
			report: m14Report{ServerGroups: []string{}, UserGroups: []string{}, PrefixConflict: []string{}, NewLists: []string{}, Countdown: []string{}}}
		return m.run()
	})
}

// withoutForeignKeysTx is withoutForeignKeys with Go code in the
// transaction.
func withoutForeignKeysTx(ctx context.Context, db *sql.DB, run func(*sql.Tx) error) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return err
	}
	defer func() {
		if _, ferr := conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON"); err == nil {
			err = ferr
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := run(tx); err != nil {
		return err
	}
	violations, err := fkViolations(ctx, tx)
	if err != nil {
		return err
	}
	if len(violations) > 0 {
		return fmt.Errorf("foreign key check failed: %v", violations)
	}
	return tx.Commit()
}

type model14 struct {
	ctx context.Context
	tx  *sql.Tx
	now string
	log *slog.Logger

	users    map[string]*m14User
	admins   map[string][]string             // server → admin IDs, sorted
	area     map[string]string               // server → area key
	servers  []string                        // active servers, sorted
	rights   map[string]map[string]*m14Right // server → user → right
	zoneOf   map[string]string               // server → zone
	zoneArea map[string]string               // zone → area key
	zoneName map[string]string
	lists    map[string]*m14List // original lists
	listArea map[string]string   // list → area key it serves
	report   m14Report
}

type m14User struct {
	id, pseudonym, role string
	supportersAllowed   bool
	active, emergency   bool
}

// m14Right is what a moderator or supporter may do on one server in the
// old model: the role, the entries (path → passable), the lists they came
// from and who granted them.
type m14Right struct {
	role    string
	entries map[string]bool
	sources []string
	by      string
}

type m14List struct {
	id, name, owner string
	deleted         bool
	entries         map[string]bool
}

type m14Report struct {
	ServerGroups   []string `json:"server_groups_dropped"`
	UserGroups     []string `json:"user_groups_dropped"`
	PrefixConflict []string `json:"say_prefix_conflicts"`
	NewLists       []string `json:"lists_created"`
	Countdown      []string `json:"users_in_countdown"`
	GroupSettings  int      `json:"server_group_settings_dropped"`
}

func (m *model14) run() error {
	steps := []struct {
		name string
		run  func() error
	}{
		{"check", m.checkEmpty},
		{"load", m.load},
		{"admins", m.serverAdmins},
		{"rights", m.oldRights},
		{"zones", m.zones},
		{"assignments", m.assignments},
		{"lists", m.unusedLists},
		{"users", m.accounts},
		{"history", m.history},
		{"rebuild", m.rebuild},
		{"report", m.writeReport},
	}
	for _, s := range steps {
		if err := s.run(); err != nil {
			return fmt.Errorf("00027 %s: %w", s.name, err)
		}
		if err := model14Step(s.name); err != nil {
			return fmt.Errorf("00027 %s: %w", s.name, err)
		}
	}
	return nil
}

func (m *model14) exec(q string, args ...any) error {
	_, err := m.tx.ExecContext(m.ctx, q, args...)
	return err
}

// rows runs q and calls scan for each row.
func (m *model14) rows(q string, scan func(*sql.Rows) error, args ...any) error {
	rs, err := m.tx.QueryContext(m.ctx, q, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rs.Close() }()
	for rs.Next() {
		if err := scan(rs); err != nil {
			return err
		}
	}
	return rs.Err()
}

func newID() (string, error) {
	id, err := uuid.NewV7()
	return id.String(), err
}

// checkEmpty: the tables of 00026 must still be empty; data in them means
// the database was used with a model this migration does not know.
func (m *model14) checkEmpty() error {
	var n int
	err := m.tx.QueryRowContext(m.ctx, `SELECT
		(SELECT count(*) FROM zones) + (SELECT count(*) FROM server_admins) +
		(SELECT count(*) FROM assignments) + (SELECT count(*) FROM invite_zones) +
		(SELECT count(*) FROM servers WHERE zone_id IS NOT NULL) +
		(SELECT count(*) FROM command_lists WHERE area_key IS NOT NULL)`).Scan(&n)
	if err != nil {
		return err
	}
	if n > 0 {
		return errors.New("the tables of the rights model 1.4 are not empty")
	}
	return nil
}

func (m *model14) load() error {
	m.users = map[string]*m14User{}
	err := m.rows(`SELECT id, pseudonym, role, supporters_allowed, disabled_at IS NULL, is_emergency FROM users WHERE deleted_at IS NULL`,
		func(r *sql.Rows) error {
			u := &m14User{}
			if err := r.Scan(&u.id, &u.pseudonym, &u.role, &u.supportersAllowed, &u.active, &u.emergency); err != nil {
				return err
			}
			m.users[u.id] = u
			return nil
		})
	if err != nil {
		return err
	}
	if err := m.rows(`SELECT id FROM servers WHERE deleted_at IS NULL ORDER BY id`, func(r *sql.Rows) error {
		var id string
		if err := r.Scan(&id); err != nil {
			return err
		}
		m.servers = append(m.servers, id)
		return nil
	}); err != nil {
		return err
	}
	m.lists = map[string]*m14List{}
	if err := m.rows(`SELECT id, name, owner_id, deleted_at IS NOT NULL FROM command_lists`, func(r *sql.Rows) error {
		l := &m14List{entries: map[string]bool{}}
		if err := r.Scan(&l.id, &l.name, &l.owner, &l.deleted); err != nil {
			return err
		}
		m.lists[l.id] = l
		return nil
	}); err != nil {
		return err
	}
	return m.rows(`SELECT command_list_id, path, passable FROM command_list_entries`, func(r *sql.Rows) error {
		var id, path string
		var passable bool
		if err := r.Scan(&id, &path, &passable); err != nil {
			return err
		}
		m.lists[id].entries[path] = passable
		return nil
	})
}

// serverAdmins resolves the admin scopes of server admins not deleted
// (group → servers) into server_admins.
func (m *model14) serverAdmins() error {
	if err := m.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at)
		SELECT s.id, a.user_id, a.assigned_by, ? FROM admin_scopes a
		JOIN users u ON u.id = a.user_id AND u.role = 'server_admin' AND u.deleted_at IS NULL
		JOIN servers s ON s.deleted_at IS NULL AND (s.id = a.server_id OR s.id IN (
			SELECT sgm.server_id FROM server_group_members sgm
			JOIN server_groups sg ON sg.id = sgm.server_group_id AND sg.deleted_at IS NULL
			WHERE sgm.server_group_id = a.server_group_id))
		ORDER BY a.created_at, a.id
		ON CONFLICT DO NOTHING`, m.now); err != nil {
		return err
	}
	m.admins = map[string][]string{}
	if err := m.rows(`SELECT server_id, user_id FROM server_admins ORDER BY server_id, user_id`, func(r *sql.Rows) error {
		var s, u string
		if err := r.Scan(&s, &u); err != nil {
			return err
		}
		m.admins[s] = append(m.admins[s], u)
		return nil
	}); err != nil {
		return err
	}
	m.area = map[string]string{}
	for _, s := range m.servers {
		m.area[s] = strings.Join(m.admins[s], ",")
	}
	return nil
}

// adminScope is the server set of an active RCON admin or server admin,
// the owner of a moderator group (Design 3.2); empty for anyone else.
func (m *model14) adminScope(id string) map[string]bool {
	out := map[string]bool{}
	u, ok := m.users[id]
	if !ok || !u.active {
		return out
	}
	for _, s := range m.servers {
		if u.role == "rcon_admin" || (u.role == "server_admin" && slices.Contains(m.admins[s], id)) {
			out[s] = true
		}
	}
	return out
}

// moderatorRights is the old checker's union of the lists of all moderator
// groups through which a moderator has a server, limited to the scope of
// each group's owner (ROLE-010).
func (m *model14) moderatorRights(userID string) (map[string]*m14Right, error) {
	type grant struct{ server, list, owner, by string }
	var grants []grant
	err := m.rows(`SELECT DISTINCT s.id, coalesce(g.command_list_id, ''), g.owner_id, gr.granted_by
		FROM grants gr
		JOIN user_groups g ON g.id = gr.user_group_id AND g.kind = 'moderator' AND g.deleted_at IS NULL
		JOIN user_group_members mb ON mb.user_group_id = g.id AND mb.user_id = ?1
		JOIN servers s ON s.deleted_at IS NULL AND (s.id = gr.server_id OR s.id IN (
			SELECT sgm.server_id FROM server_group_members sgm
			JOIN server_groups sg ON sg.id = sgm.server_group_id AND sg.deleted_at IS NULL
			WHERE sgm.server_group_id = gr.server_group_id))
		WHERE gr.user_id IS NULL OR gr.user_id = ?1
		ORDER BY gr.created_at, gr.id`, func(r *sql.Rows) error {
		var g grant
		if err := r.Scan(&g.server, &g.list, &g.owner, &g.by); err != nil {
			return err
		}
		grants = append(grants, g)
		return nil
	}, userID)
	if err != nil {
		return nil, err
	}
	scopes := map[string]map[string]bool{}
	out := map[string]*m14Right{}
	for _, g := range grants {
		if _, ok := scopes[g.owner]; !ok {
			scopes[g.owner] = m.adminScope(g.owner)
		}
		if !scopes[g.owner][g.server] {
			continue
		}
		r := out[g.server]
		if r == nil {
			r = &m14Right{role: "moderator", entries: map[string]bool{}, by: g.owner}
			out[g.server] = r
		}
		if !slices.Contains(r.sources, g.list) {
			r.sources = append(r.sources, g.list)
		}
		if l, ok := m.lists[g.list]; ok && !l.deleted {
			for p, passable := range l.entries {
				r.entries[p] = r.entries[p] || passable
			}
		}
	}
	return out, nil
}

// oldRights computes, per server, the rights of every moderator and
// supporter not deleted as the old checker gives them. The global switch
// supporters.enabled is left out: the model 1.4 applies it itself.
func (m *model14) oldRights() error {
	m.rights = map[string]map[string]*m14Right{}
	put := func(server, user string, r *m14Right) {
		if m.rights[server] == nil {
			m.rights[server] = map[string]*m14Right{}
		}
		m.rights[server][user] = r
	}
	mods := map[string]map[string]*m14Right{}
	for _, id := range sortedKeys(m.users) {
		if m.users[id].role != "moderator" {
			continue
		}
		r, err := m.moderatorRights(id)
		if err != nil {
			return err
		}
		mods[id] = r
		for s, right := range r {
			put(s, id, right)
		}
	}
	type sgrant struct{ supporter, moderator, server, by string }
	var sgs []sgrant
	if err := m.rows(`SELECT supporter_id, moderator_id, server_id, granted_by FROM supporter_grants ORDER BY created_at, id`, func(r *sql.Rows) error {
		var g sgrant
		if err := r.Scan(&g.supporter, &g.moderator, &g.server, &g.by); err != nil {
			return err
		}
		sgs = append(sgs, g)
		return nil
	}); err != nil {
		return err
	}
	for _, g := range sgs {
		sup, ok := m.users[g.supporter]
		if !ok || sup.role != "supporter" {
			continue
		}
		mod, ok := m.users[g.moderator]
		if !ok || !mod.active || mod.role != "moderator" || !mod.supportersAllowed {
			continue
		}
		mr, ok := mods[g.moderator][g.server]
		if !ok {
			continue // the server left the moderator's scope
		}
		r := m.rights[g.server][g.supporter]
		if r == nil {
			r = &m14Right{role: "supporter", entries: map[string]bool{}, by: g.by}
			put(g.server, g.supporter, r)
		}
		for p, passable := range mr.entries {
			if passable {
				r.entries[p] = true
			}
		}
		for _, src := range mr.sources {
			if !slices.Contains(r.sources, src) {
				r.sources = append(r.sources, src)
			}
		}
	}
	return nil
}

// pattern is the access pattern of a server: every (user, role, list) with
// a right on it, in one string.
func (m *model14) pattern(server string) string {
	var parts []string
	for _, u := range sortedKeys(m.rights[server]) {
		r := m.rights[server][u]
		parts = append(parts, u+"|"+r.role+"|"+entriesKey(r.entries))
	}
	return strings.Join(parts, "\n")
}

func entriesKey(e map[string]bool) string {
	var parts []string
	for _, p := range sortedKeys(e) {
		if e[p] {
			parts = append(parts, p+"=1")
		} else {
			parts = append(parts, p+"=0")
		}
	}
	return strings.Join(parts, ";")
}

// zones builds per area one zone per access pattern; servers without a
// moderator or supporter go to the Unassigned zone of their area. A zone
// takes the name of the server group whose servers in the area are
// exactly its servers, else "Zone n"; a name taken in the area gets a
// number (M-5). Deleted servers go to the Unassigned zone of the servers
// without admin.
func (m *model14) zones() error {
	groups, err := m.serverGroups()
	if err != nil {
		return err
	}
	prefixes, err := m.oldPrefixes()
	if err != nil {
		return err
	}
	type key struct{ area, pattern string }
	members := map[key][]string{}
	var order []key
	for _, s := range m.servers {
		k := key{m.area[s], m.pattern(s)}
		if _, ok := members[k]; !ok {
			order = append(order, k)
		}
		members[k] = append(members[k], s)
	}
	var deleted bool
	if err := m.tx.QueryRowContext(m.ctx, `SELECT EXISTS (SELECT 1 FROM servers WHERE deleted_at IS NOT NULL)`).Scan(&deleted); err != nil {
		return err
	}
	if deleted {
		if _, ok := members[key{"", ""}]; !ok {
			order = append(order, key{"", ""})
			members[key{"", ""}] = nil
		}
	}
	// Unassigned zones first, so that a group of that name gets a number.
	slices.SortStableFunc(order, func(a, b key) int {
		if (a.pattern == "") != (b.pattern == "") {
			if a.pattern == "" {
				return -1
			}
			return 1
		}
		return 0
	})
	taken := map[string]map[string]bool{}
	counter := map[string]int{}
	m.zoneOf, m.zoneArea, m.zoneName = map[string]string{}, map[string]string{}, map[string]string{}
	for _, k := range order {
		servers := members[k]
		if taken[k.area] == nil {
			taken[k.area] = map[string]bool{}
		}
		name := ""
		if k.pattern == "" {
			name = "Unassigned"
		} else {
			for _, g := range groups {
				var in []string
				for _, s := range g.servers {
					if m.area[s] == k.area && slices.Contains(m.servers, s) {
						in = append(in, s)
					}
				}
				if slices.Equal(in, servers) {
					name = g.name
					break
				}
			}
			if name == "" {
				for name == "" || taken[k.area][strings.ToLower(name)] {
					counter[k.area]++
					name = fmt.Sprintf("Zone %d", counter[k.area])
				}
			}
		}
		base := name
		for i := 2; taken[k.area][strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
		taken[k.area][strings.ToLower(name)] = true
		prefix, conflict := "", false
		for i, s := range servers {
			if i == 0 {
				prefix = prefixes[s]
			} else if prefixes[s] != prefix {
				conflict = true
			}
		}
		id, err := newID()
		if err != nil {
			return err
		}
		if conflict {
			prefix = ""
			m.report.PrefixConflict = append(m.report.PrefixConflict, id)
		}
		unassigned := 0
		if k.pattern == "" {
			unassigned = 1
		}
		if err := m.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, say_prefix, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			id, k.area, name, unassigned, prefix, m.now); err != nil {
			return err
		}
		m.zoneArea[id], m.zoneName[id] = k.area, name
		for _, s := range servers {
			m.zoneOf[s] = id
			if err := m.exec(`UPDATE servers SET zone_id = ? WHERE id = ?`, id, s); err != nil {
				return err
			}
		}
		if k == (key{"", ""}) {
			if err := m.exec(`UPDATE servers SET zone_id = ? WHERE deleted_at IS NOT NULL`, id); err != nil {
				return err
			}
		}
	}
	return nil
}

type m14Group struct {
	id, name string
	servers  []string
}

// serverGroups lists the groups not deleted by name, then ID, with their
// servers sorted; their names go into the report.
func (m *model14) serverGroups() ([]m14Group, error) {
	var out []m14Group
	idx := map[string]int{}
	err := m.rows(`SELECT g.id, g.name, coalesce(sgm.server_id, '') FROM server_groups g
		LEFT JOIN server_group_members sgm ON sgm.server_group_id = g.id
		WHERE g.deleted_at IS NULL ORDER BY g.name, g.id, sgm.server_id`, func(r *sql.Rows) error {
		var id, name, s string
		if err := r.Scan(&id, &name, &s); err != nil {
			return err
		}
		i, ok := idx[id]
		if !ok {
			i = len(out)
			idx[id] = i
			out = append(out, m14Group{id: id, name: name})
			m.report.ServerGroups = append(m.report.ServerGroups, name)
		}
		if s != "" {
			out[i].servers = append(out[i].servers, s)
		}
		return nil
	})
	return out, err
}

// oldPrefixes is the say prefix of each active server in the old model:
// that of the first of its groups, by name then ID, that has one (D-082).
func (m *model14) oldPrefixes() (map[string]string, error) {
	out := map[string]string{}
	err := m.rows(`SELECT sgm.server_id, st.value FROM server_group_members sgm
		JOIN server_groups g ON g.id = sgm.server_group_id AND g.deleted_at IS NULL
		JOIN settings st ON st.key = 'say_prefix' AND st.scope_type = 'server_group' AND st.scope_id = g.id
		ORDER BY sgm.server_id, g.name, g.id`, func(r *sql.Rows) error {
		var s, v string
		if err := r.Scan(&s, &v); err != nil {
			return err
		}
		if out[s] != "" {
			return nil
		}
		var p string
		if json.Unmarshal([]byte(v), &p) == nil {
			out[s] = cleanPrefix(p)
		}
		return nil
	})
	return out, err
}

// cleanPrefix is commands.cleanPart for the prefix.
func cleanPrefix(s string) string {
	s = foreign.Name(strings.ReplaceAll(s, "§", ""), utf8.RuneCountInString(s)+1)
	if utf8.RuneCountInString(s) > sayPrefixMax {
		s = strings.TrimSpace(string([]rune(s)[:sayPrefixMax]))
	}
	return s
}

// assignments gives every person one assignment per zone, with the list of
// his rights there: an original list where his rights equal it (a copy
// per further area, M-9), else a new list of his own.
func (m *model14) assignments() error {
	m.listArea = map[string]string{}
	done := map[[2]string]bool{}
	for _, s := range m.servers {
		zone := m.zoneOf[s]
		for _, u := range sortedKeys(m.rights[s]) {
			if done[[2]string{u, zone}] {
				continue
			}
			done[[2]string{u, zone}] = true
			r := m.rights[s][u]
			list, err := m.listFor(u, zone, r)
			if err != nil {
				return err
			}
			id, err := newID()
			if err != nil {
				return err
			}
			manage := 0
			if r.role == "moderator" && m.users[u].supportersAllowed {
				manage = 1
			}
			by := r.by
			if _, ok := m.users[by]; !ok {
				by = u
			}
			if err := m.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, status, assigned_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, 'active', ?, ?)`, id, u, zone, r.role, list, manage, by, m.now); err != nil {
				return err
			}
		}
	}
	return nil
}

func (m *model14) listFor(user, zone string, r *m14Right) (string, error) {
	area := m.zoneArea[zone]
	if len(r.sources) == 1 {
		if l, ok := m.lists[r.sources[0]]; ok && !l.deleted && entriesKey(l.entries) == entriesKey(r.entries) {
			return m.listIn(l, area)
		}
	}
	owner := ""
	for _, src := range r.sources {
		if l, ok := m.lists[src]; ok {
			owner = l.owner
			break
		}
	}
	if owner == "" {
		owner = r.by
	}
	if _, ok := m.users[owner]; !ok {
		owner = user
	}
	name := m.users[user].pseudonym + " (" + m.zoneName[zone] + ")"
	id, err := m.newList(owner, name, area, r.entries)
	if err != nil {
		return "", err
	}
	m.report.NewLists = append(m.report.NewLists, id)
	return id, nil
}

// listIn returns l in the area: l itself for its first area, a copy for
// any further one (M-9).
func (m *model14) listIn(l *m14List, area string) (string, error) {
	home, ok := m.listArea[l.id]
	if !ok {
		m.listArea[l.id] = area
		return l.id, m.exec(`UPDATE command_lists SET area_key = ? WHERE id = ?`, area, l.id)
	}
	if home == area {
		return l.id, nil
	}
	copyKey := l.id + "@" + area
	if id, ok := m.listArea[copyKey]; ok {
		return id, nil
	}
	id, err := m.newList(l.owner, l.name, area, l.entries)
	if err != nil {
		return "", err
	}
	m.listArea[copyKey] = id
	m.report.NewLists = append(m.report.NewLists, id)
	return id, nil
}

// newList writes a list; a name its owner has already gets a number.
func (m *model14) newList(owner, name, area string, entries map[string]bool) (string, error) {
	id, err := newID()
	if err != nil {
		return "", err
	}
	base := name
	for i := 2; ; i++ {
		var n int
		if err := m.tx.QueryRowContext(m.ctx, `SELECT count(*) FROM command_lists WHERE owner_id = ? AND name = ? COLLATE NOCASE AND deleted_at IS NULL`,
			owner, name).Scan(&n); err != nil {
			return "", err
		}
		if n == 0 {
			break
		}
		name = fmt.Sprintf("%s (%d)", base, i)
	}
	if err := m.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, name, owner, area, m.now, m.now); err != nil {
		return "", err
	}
	for _, p := range sortedKeys(entries) {
		eid, err := newID()
		if err != nil {
			return "", err
		}
		if err := m.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES (?, ?, ?, ?)`,
			eid, id, p, entries[p]); err != nil {
			return "", err
		}
	}
	m.lists[id] = &m14List{id: id, name: name, owner: owner, entries: entries}
	m.listArea[id] = area
	return id, nil
}

// unusedLists: a list no assignment uses goes to the area of its owner's
// first server as server admin, else to the servers without admin.
func (m *model14) unusedLists() error {
	for _, id := range sortedKeys(m.lists) {
		l := m.lists[id]
		if _, ok := m.listArea[id]; ok || l.deleted {
			continue
		}
		area := ""
		for _, s := range m.servers {
			if slices.Contains(m.admins[s], l.owner) {
				area = m.area[s]
				break
			}
		}
		if err := m.exec(`UPDATE command_lists SET area_key = ? WHERE id = ?`, area, id); err != nil {
			return err
		}
	}
	return nil
}

// accounts: every account but the RCON admin's becomes a member; a member
// that is neither server admin nor assigned starts the countdown (D-124).
func (m *model14) accounts() error {
	if err := m.exec(`UPDATE users SET unassigned_since = ? WHERE deleted_at IS NULL AND role <> 'rcon_admin' AND is_emergency = 0
		AND id NOT IN (SELECT user_id FROM server_admins) AND id NOT IN (SELECT user_id FROM assignments)`, m.now); err != nil {
		return err
	}
	return m.rows(`SELECT id FROM users WHERE unassigned_since IS NOT NULL ORDER BY id`, func(r *sql.Rows) error {
		var id string
		if err := r.Scan(&id); err != nil {
			return err
		}
		m.report.Countdown = append(m.report.Countdown, id)
		return nil
	})
}

// history keeps the role of commands of 1.0, stored without one: their
// visibility follows the role the author had then, users.role, which the
// rebuild turns into member (D-067).
func (m *model14) history() error {
	return m.exec(`UPDATE audit_log SET actor_role = (SELECT u.role FROM users u WHERE u.id = audit_log.actor_id)
		WHERE kind = 'command' AND coalesce(actor_role, '') = '' AND actor_id IN (SELECT id FROM users)`)
}

// rebuild builds users, servers and settings again in their final form
// and creates their indexes and triggers anew.
func (m *model14) rebuild() error {
	if err := m.rows(`SELECT name FROM user_groups WHERE deleted_at IS NULL AND kind = 'general' ORDER BY name, id`, func(r *sql.Rows) error {
		var n string
		if err := r.Scan(&n); err != nil {
			return err
		}
		m.report.UserGroups = append(m.report.UserGroups, n)
		return nil
	}); err != nil {
		return err
	}
	if err := m.tx.QueryRowContext(m.ctx, `SELECT count(*) FROM settings WHERE scope_type = 'server_group'`).Scan(&m.report.GroupSettings); err != nil {
		return err
	}
	var extras []string
	if err := m.rows(`SELECT sql FROM sqlite_master WHERE tbl_name IN ('users', 'servers', 'settings')
		AND type IN ('index', 'trigger') AND sql IS NOT NULL ORDER BY type, name`, func(r *sql.Rows) error {
		var q string
		if err := r.Scan(&q); err != nil {
			return err
		}
		extras = append(extras, q)
		return nil
	}); err != nil {
		return err
	}
	copies := map[string]string{
		"users": `INSERT INTO users_new SELECT id, pseudonym, real_name, contacts, avatar, avatar_type,
			CASE role WHEN 'rcon_admin' THEN 'rcon_admin' ELSE 'member' END, auth_source, password_hash, is_emergency,
			created_by, created_at, updated_at, last_login_at, disabled_at, deleted_at, must_change_password,
			totp_secret, totp_pending, totp_last_step, email, unassigned_since, deletion_mails_sent, last_zone_id,
			approve_supporter_invites, version FROM users`,
		"servers": `INSERT INTO servers_new SELECT id, name, created_at, updated_at, deleted_at, protocol, host, port, secret,
			agent_id, container_name, game_ports, version, tls_fingerprint, tls_not_after, number, zone_id FROM servers`,
		"settings": `INSERT INTO settings_new SELECT id, key, value, scope_type, scope_id, updated_at FROM settings
			WHERE scope_type <> 'server_group'`,
	}
	for _, stmt := range strings.Split(model14Final, ";\n") {
		stmt = strings.TrimSpace(stripComments(stmt))
		table, ok := strings.CutPrefix(stmt, "CREATE TABLE ")
		if !ok {
			continue
		}
		table, _, _ = strings.Cut(table, " ")
		if err := m.exec(strings.Replace(stmt, "CREATE TABLE "+table+" ", "CREATE TABLE "+table+"_new ", 1)); err != nil {
			return err
		}
		if err := m.exec(copies[table]); err != nil {
			return err
		}
		if err := m.exec(`DROP TABLE ` + table); err != nil {
			return err
		}
		if err := m.exec(`ALTER TABLE ` + table + `_new RENAME TO ` + table); err != nil {
			return err
		}
	}
	for _, q := range extras {
		if err := m.exec(q); err != nil {
			return err
		}
	}
	return nil
}

func stripComments(s string) string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// writeReport writes what changed into the audit log and the log (D-105);
// a new installation, with nothing of the old model, gets no report.
func (m *model14) writeReport() error {
	r := m.report
	if len(r.ServerGroups)+len(r.UserGroups)+len(r.PrefixConflict)+len(r.NewLists)+len(r.Countdown)+r.GroupSettings == 0 {
		return nil
	}
	payload, err := json.Marshal(m.report)
	if err != nil {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	if err := m.exec(`INSERT INTO audit_log (id, ts, kind, target_type, action, payload, result)
		VALUES (?, ?, 'admin', 'model', 'model.migrated', ?, 'ok')`, id, m.now, string(payload)); err != nil {
		return err
	}
	m.log.Warn("rights model 1.4: server groups and user groups replaced by zones",
		logging.Event(logging.DBModel14Report),
		slog.Int("server_groups_dropped", len(m.report.ServerGroups)),
		slog.Int("user_groups_dropped", len(m.report.UserGroups)),
		slog.Int("say_prefix_conflicts", len(m.report.PrefixConflict)),
		slog.Int("lists_created", len(m.report.NewLists)),
		slog.Int("users_in_countdown", len(m.report.Countdown)),
		slog.Int("server_group_settings_dropped", m.report.GroupSettings))
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
