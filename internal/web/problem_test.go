// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
)

// NFR-007: a refused request carries the code and the values of its text
// beside reason and detail; without a code both fields are missing.
func TestNFR007ProblemCode(t *testing.T) {
	answer := func(err error) map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		(&apiServer{}).writeError(w, httptest.NewRequest(http.MethodGet, "/", nil), err)
		var got map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := answer(fmt.Errorf("wrapped: %w", &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeInvalid,
		code: "user.name_too_long", detail: "a name has at most 64 characters", params: map[string]any{"max": 64}}))
	params, _ := got["params"].(map[string]any)
	if got["code"] != "user.name_too_long" || params["max"] != float64(64) ||
		got["reason"] != "invalid" || got["detail"] != "a name has at most 64 characters" {
		t.Errorf("answer = %v", got)
	}
	got = answer(errUnauthenticated())
	for _, k := range []string{"code", "params"} {
		if v, ok := got[k]; ok {
			t.Errorf("%s = %v without a code", k, v)
		}
	}
}
