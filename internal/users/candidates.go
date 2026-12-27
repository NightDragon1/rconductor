// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// The search "Existing user" (ROLE-014, ROLE-016 Rev 3, D-264): field
// lengths of the contract and the most hits of one search.
const (
	MaxCandidates     = 20
	minCandidateQuery = 2
	maxCandidateQuery = 64
	maxCandidateZones = 50
	// maxCandidateWindows bounds the table of searchers; past it the
	// windows whose minute ended go.
	maxCandidateWindows = 1024
)

// Candidate is an account the caller may assign: nothing else of it.
// Invite marks one he could not see before: he invites it instead of
// assigning it (F-RC4-1, D-281).
type Candidate struct {
	ID, Pseudonym string
	HasAvatar     bool
	Invite        bool
}

// RateLimitedError refuses a search over users.candidates_per_minute;
// RetryAfter is the time until the caller's minute ends.
type RateLimitedError struct{ RetryAfter time.Duration }

func (e *RateLimitedError) Error() string { return "too many searches, try again later" }

type candidateWindow struct {
	start time.Time
	count int
}

// candidateLimit counts the searches of each user in his current minute.
type candidateLimit struct {
	mu sync.Mutex
	w  map[string]*candidateWindow
}

// candidateWait counts a search of user and returns zero, or the time
// until he may search again.
func (s *Service) candidateWait(ctx context.Context, user string) time.Duration {
	limit := DefaultCandidatesPerMinute
	var v int
	if err := s.st.GuardedSetting(ctx, s.log, SettingCandidatesPerMinute, &v); err == nil {
		limit = max(v, MinCandidatesPerMinute)
	}
	now := s.Now()
	c := &s.candidates
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.w == nil {
		c.w = map[string]*candidateWindow{}
	}
	w := c.w[user]
	if w == nil || now.Sub(w.start) >= time.Minute {
		if w == nil && len(c.w) >= maxCandidateWindows {
			for k, old := range c.w {
				if now.Sub(old.start) >= time.Minute {
					delete(c.w, k)
				}
			}
		}
		w = &candidateWindow{start: now}
		c.w[user] = w
	}
	if w.count >= limit {
		return w.start.Add(time.Minute).Sub(now)
	}
	w.count++
	return 0
}

// isServerAdmin reports whether the caller is server admin of an area.
func (s *Service) isServerAdmin(ctx context.Context, req Request) (bool, error) {
	if req.Actor.Role == perm.RCONAdmin {
		return false, nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, s.st.Queries, actorOf(req))
	return len(areas) > 0, err
}

// AssignmentCandidates searches the accounts the caller may assign
// (ROLE-016 Rev 3): RCON admin and server admins only (ErrForbidden); at
// most users.candidates_per_minute searches per user and minute
// (*RateLimitedError); the text 2 to 64 characters, at most 50 zones,
// each one the caller manages (ErrNotFound). Never the caller, RCON
// admins, the emergency account, locked accounts, the server admins of the
// area of a given zone or users assigned in one; at most MaxCandidates.
func (s *Service) AssignmentCandidates(ctx context.Context, req Request, text string, zoneIDs []string) ([]Candidate, error) {
	const action = "assignment.candidates"
	if req.Actor.Role != perm.RCONAdmin {
		sa, err := s.isServerAdmin(ctx, req)
		if err != nil {
			return nil, err
		}
		if !sa {
			s.deniedOn(ctx, req, action, "user", "", "forbidden", nil)
			return nil, ErrForbidden
		}
	}
	if wait := s.candidateWait(ctx, req.Actor.ID); wait > 0 {
		return nil, &RateLimitedError{RetryAfter: wait}
	}
	if n := utf8.RuneCountInString(text); n < minCandidateQuery || n > maxCandidateQuery {
		return nil, &InvalidError{Code: "candidate.query_length", Detail: "q must have 2 to 64 characters", Params: map[string]any{"min": minCandidateQuery, "max": maxCandidateQuery}}
	}
	if len(zoneIDs) > maxCandidateZones {
		return nil, &InvalidError{Code: "candidate.zone_count", Detail: "at most 50 zones", Params: map[string]any{"max": maxCandidateZones}}
	}
	q := s.st.Queries
	skip := map[string]bool{req.Actor.ID: true}
	inZones := map[string]bool{}
	for _, id := range zoneIDs {
		z, err := s.zones.ZoneByIDIn(ctx, q, id)
		if err != nil && !errors.Is(err, zones.ErrNotFound) {
			return nil, err
		}
		manages := false
		if err == nil {
			if manages, err = s.zones.CanManageZoneIn(ctx, q, actorOf(req), z.ID); err != nil {
				return nil, err
			}
		}
		if !manages {
			s.deniedOn(ctx, req, action, "zone", id, "not_found", nil)
			return nil, ErrNotFound
		}
		for _, a := range zones.AdminsOf(z.AreaKey) {
			skip[a] = true
		}
		inZones[z.ID] = true
	}
	if len(inZones) > 0 {
		rows, err := q.ListZoneAssignments(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if inZones[r.ZoneID] {
				skip[r.UserID] = true
			}
		}
	}
	rows, err := q.SearchAssignmentCandidates(ctx, "%"+text+"%")
	if err != nil {
		return nil, err
	}
	v, err := s.viewerOf(ctx, q, req)
	if err != nil {
		return nil, err
	}
	lower := strings.ToLower(text)
	out := []Candidate{}
	for _, r := range rows {
		if skip[r.ID] || !strings.Contains(strings.ToLower(r.Pseudonym), lower) {
			continue
		}
		c := Candidate{ID: r.ID, Pseudonym: r.Pseudonym, HasAvatar: r.HasAvatar == 1}
		if !v.all {
			u, err := q.GetUser(ctx, r.ID)
			if err != nil {
				return nil, err
			}
			seen, err := s.seenBefore(ctx, q, v, u)
			if err != nil {
				return nil, err
			}
			c.Invite = !seen
		}
		out = append(out, c)
		if len(out) == MaxCandidates {
			break
		}
	}
	return out, nil
}

// candidateFor reports whether a server admin may see the picture of id:
// an account the search may list for him without a zone (ROLE-016 Rev 3).
func (s *Service) candidateFor(ctx context.Context, req Request, id string) (bool, error) {
	if id == req.Actor.ID {
		return false, nil
	}
	sa, err := s.isServerAdmin(ctx, req)
	if err != nil || !sa {
		return false, err
	}
	u, err := s.st.Queries.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return active(u.Role, u.IsEmergency, u.DisabledAt.Valid), nil
}

// active reports whether an account may be assigned by a server admin:
// no RCON admin, not the emergency account, not locked.
func active(role string, emergency int64, disabled bool) bool {
	return perm.Role(role) != perm.RCONAdmin && emergency == 0 && !disabled
}
