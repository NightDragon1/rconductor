// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
)

// The health check of the container (NFR-020): the agent opens no port, so
// it notes the last sign of life of the panel in a file of the secrets
// directory, the only place it can write to, and "agent health" reads it.
const (
	// HealthFile holds nothing but a time.
	HealthFile = "health"
	// healthMaxAge covers three pings of the panel, one every 30 s.
	healthMaxAge = 90 * time.Second
	healthEvery  = 10 * time.Second
)

// pulse writes the signs of life, at most one per healthEvery.
type pulse struct {
	path string
	log  *slog.Logger
	now  func() time.Time

	mu     sync.Mutex
	last   time.Time
	failed bool
}

// newPulse removes the file of the run before.
func newPulse(secretsDir string, log *slog.Logger) *pulse {
	p := &pulse{path: filepath.Join(secretsDir, HealthFile), log: log, now: time.Now}
	_ = os.Remove(p.path)
	return p
}

// beat notes a sign of life. The agent works on when it cannot be written;
// that is logged once.
func (p *pulse) beat() {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if !p.last.IsZero() && now.Sub(p.last) < healthEvery {
		return
	}
	p.last = now
	err := p.write(now)
	if err != nil && !p.failed {
		p.failed = true
		p.log.Warn("health file not written; the health check of the container will report unhealthy", slog.Any("err", err))
	}
}

func (p *pulse) write(at time.Time) error {
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, []byte(at.UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}

// healthy tells whether the last sign of life is recent enough.
func healthy(secretsDir string, now time.Time) bool {
	b, err := os.ReadFile(filepath.Join(secretsDir, HealthFile)) //nolint:gosec // path from configuration
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	return err == nil && now.Sub(at).Abs() <= healthMaxAge
}

// Health is "agent health": it prints ok or unhealthy, nothing else, also
// for a configuration with an error, and returns the exit code.
func Health(cfg config.Agent, cfgErr error, w io.Writer) int {
	if cfgErr != nil || !healthy(cfg.SecretsDir, time.Now()) {
		_, _ = fmt.Fprintln(w, "unhealthy")
		return 1
	}
	_, _ = fmt.Fprintln(w, "ok")
	return 0
}
