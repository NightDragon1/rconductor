// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// NFR-020: /healthz answers this host with 200 while the database answers,
// else with 503, both without content; for anyone else it does not exist.
func TestNFR020Healthz(t *testing.T) {
	st := storetest.New(t)
	h := NewHandler(Options{Store: st})
	ask := func(method, client, local string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/healthz", nil)
		r.RemoteAddr = client
		if local != "" {
			at, err := net.ResolveTCPAddr("tcp", local)
			if err != nil {
				t.Fatal(err)
			}
			r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(at)))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, c := range []struct {
		name, method, client, local string
		want                        int
	}{
		{"loopback", http.MethodGet, "127.0.0.1:4000", "127.0.0.1:8080", http.StatusOK},
		{"loopback v6", http.MethodGet, "[::1]:4000", "[::1]:8080", http.StatusOK},
		{"the one address of the panel", http.MethodGet, "192.0.2.5:4000", "192.0.2.5:8080", http.StatusOK},
		{"another host", http.MethodGet, "192.0.2.7:4000", "192.0.2.5:8080", http.StatusNotFound},
		{"another host, address unknown", http.MethodGet, "192.0.2.7:4000", "", http.StatusNotFound},
		{"no reading", http.MethodPost, "127.0.0.1:4000", "127.0.0.1:8080", http.StatusNotFound},
	} {
		w := ask(c.method, c.client, c.local)
		if w.Code != c.want || c.want == http.StatusOK && w.Body.Len() != 0 {
			t.Errorf("%s: %d %q, want %d", c.name, w.Code, w.Body, c.want)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	if w := ask(http.MethodGet, "127.0.0.1:4000", ""); w.Code != http.StatusServiceUnavailable || w.Body.Len() != 0 {
		t.Errorf("without database: %d %q, want 503", w.Code, w.Body)
	}
}
