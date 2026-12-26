// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// TestAssignmentCandidatesAPI covers GET /assignment-candidates over HTTP
// (ROLE-016 Rev 3): only id, pseudonym and has_avatar; a member 403; a
// short or long text 422; a zone the caller does not manage 404; over the
// limit 429 with Retry-After.
func TestAssignmentCandidatesAPI(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := []*http.Cookie{f.login(t, "Boss")}
	get := func(cookies []*http.Cookie, query string) (int, string, http.Header) {
		t.Helper()
		rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/assignment-candidates?" + query, cookies: cookies})
		return rec.Code, rec.Body.String(), rec.Header()
	}

	code, body, _ := get(admin, "q=mo")
	var list struct{ Items []map[string]any }
	if code != http.StatusOK || json.Unmarshal([]byte(body), &list) != nil || len(list.Items) != 1 {
		t.Fatalf("search = %d %s", code, body)
	}
	if keys := slices.Sorted(maps.Keys(list.Items[0])); !slices.Equal(keys, []string{"has_avatar", "id", "invite", "pseudonym"}) ||
		list.Items[0]["pseudonym"] != "Mod" || list.Items[0]["id"] != f.userID {
		t.Errorf("hit = %v", list.Items[0])
	}
	for _, c := range []struct {
		name, query string
		want        int
	}{
		{"one character", "q=m", http.StatusUnprocessableEntity},
		{"65 characters", "q=" + strings.Repeat("m", 65), http.StatusUnprocessableEntity},
		{"unknown zone", "q=mo&zone_id=00000000-0000-4000-8000-000000000001", http.StatusNotFound},
		{"no text", "", http.StatusBadRequest},
	} {
		if code, body, _ := get(admin, c.query); code != c.want {
			t.Errorf("%s = %d %s, want %d", c.name, code, body, c.want)
		}
	}
	if code, body, _ := get([]*http.Cookie{f.login(t, "Mod")}, "q=bo"); code != http.StatusForbidden {
		t.Errorf("member = %d %s", code, body)
	}

	if _, err := f.st.DB.ExecContext(context.Background(), `UPDATE settings SET value = '1' WHERE key = 'users.candidates_per_minute'`); err != nil {
		t.Fatal(err)
	}
	get(admin, "q=mo")
	code, body, h := get(admin, "q=mo")
	if code != http.StatusTooManyRequests || !strings.Contains(body, `"rate_limited"`) || h.Get("Retry-After") == "" {
		t.Errorf("over the limit = %d %s, Retry-After %q", code, body, h.Get("Retry-After"))
	}
}
