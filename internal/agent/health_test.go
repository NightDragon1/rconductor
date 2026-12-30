// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agenthub"
)

// NFR-020: the pings of the panel keep an agent healthy that gets no orders.
func TestNFR020PingsAreSignsOfLife(t *testing.T) {
	p := newPanelOpts(t, agenthub.Options{Ping: 20 * time.Millisecond})
	dir := t.TempDir()
	cfg := agentCfg(t, dir)
	cfg.PairingToken, cfg.PanelAddr = p.token(), p.addr
	r := start(t, cfg)
	waitFor(t, "a sign of life", func() bool { return healthy(dir, time.Now()) })
	// An hour later only a ping can write the file again.
	var later atomic.Bool
	r.a.pulse.mu.Lock()
	r.a.pulse.now = func() time.Time { later.Store(true); return time.Now().Add(time.Hour) }
	r.a.pulse.mu.Unlock()
	waitFor(t, "a ping noted", func() bool { return later.Load() && healthy(dir, time.Now().Add(time.Hour)) })
}

// NFR-020: 90 s without a sign of life are unhealthy; the file is written at
// most every 10 s, and a failure is logged once while the agent works on.
func TestNFR020Pulse(t *testing.T) {
	dir := t.TempDir()
	logs := &lockedBuf{}
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	p := newPulse(dir, slog.New(slog.NewTextHandler(logs, nil)))
	p.now = func() time.Time { return now }
	if healthy(dir, now) {
		t.Error("healthy without a sign of life")
	}
	first := now
	p.beat()
	now = first.Add(9 * time.Second)
	p.beat()
	if !healthy(dir, first.Add(90*time.Second)) || healthy(dir, first.Add(91*time.Second)) {
		t.Error("want healthy up to 90 s after the first sign, the second being too early to be written")
	}
	now = first.Add(10 * time.Second)
	p.beat()
	if !healthy(dir, now.Add(90*time.Second)) {
		t.Error("the sign after 10 s was not written")
	}
	if err := os.WriteFile(filepath.Join(dir, HealthFile), []byte("soon"), 0o600); err != nil {
		t.Fatal(err)
	}
	if healthy(dir, now) {
		t.Error("healthy with a broken file")
	}

	p.path = filepath.Join(dir, "gone", HealthFile)
	for range 3 {
		now = now.Add(time.Minute)
		p.beat()
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, logs)
	}
}

// NFR-020: the command prints ok or unhealthy and nothing else.
func TestNFR020AgentHealth(t *testing.T) {
	cfg := agentCfg(t, t.TempDir())
	check := func(cfgErr error, code int, text string) {
		t.Helper()
		var out strings.Builder
		if got := Health(cfg, cfgErr, &out); got != code || out.String() != text {
			t.Errorf("%d %q, want %d %q", got, out.String(), code, text)
		}
	}
	check(nil, 1, "unhealthy\n")
	newPulse(cfg.SecretsDir, slog.New(slog.DiscardHandler)).beat()
	check(nil, 0, "ok\n")
	check(errors.New("RCD_PAIRING_TOKEN: secret"), 1, "unhealthy\n")
}
