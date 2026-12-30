// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// NFR-020: "panel health" asks the panel of the same configuration, also one
// that listens on all addresses, and prints ok or unhealthy, nothing else.
func TestNFR020PanelHealth(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	cfg.HTTPAddr = ":0"
	var out, console syncBuffer
	addr, stop := startPanel(t, cfg, &out, &console)
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	check := func(listen string, cfgErr error, code int, text string) {
		t.Helper()
		asked := cfg
		asked.HTTPAddr = listen
		var b strings.Builder
		if got := Health(context.Background(), asked, cfgErr, &b); got != code || b.String() != text {
			t.Errorf("%s: %d %q, want %d %q", listen, got, b.String(), code, text)
		}
	}
	check(":"+port, nil, 0, "ok\n")
	check("0.0.0.0:"+port, nil, 0, "ok\n")
	check("127.0.0.1:"+port, nil, 0, "ok\n")
	check(":"+port, errors.New("RCD_DB_URL: secret"), 1, "unhealthy\n")
	if strings.Contains(out.String(), "/healthz") {
		t.Error("the health check is in the log")
	}
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	check(":"+port, nil, 1, "unhealthy\n")
	// A panel that answers but has lost its database.
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer broken.Close()
	check(broken.Listener.Addr().String(), nil, 1, "unhealthy\n")
}
