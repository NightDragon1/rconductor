// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
)

// healthTimeout is below the 5 s Docker gives the check and above the 2 s
// the panel gives its database.
const healthTimeout = 4 * time.Second

// Health is "panel health" (NFR-020): it asks the running panel on this host
// and prints ok or unhealthy, nothing else, also for a configuration with an
// error; it returns the exit code.
func Health(ctx context.Context, cfg config.Panel, cfgErr error, w io.Writer) int {
	if cfgErr != nil || !askHealth(ctx, cfg.HTTPAddr) {
		_, _ = fmt.Fprintln(w, "unhealthy")
		return 1
	}
	_, _ = fmt.Fprintln(w, "ok")
	return 0
}

func askHealth(ctx context.Context, listen string) bool {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	// A panel on all addresses answers on the loopback one.
	if ip, err := netip.ParseAddr(host); host == "" || err == nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+net.JoinHostPort(host, port)+"/healthz", nil)
	if err != nil {
		return false
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}
