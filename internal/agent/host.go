// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

func hostname() string {
	h, err := os.Hostname()
	if err != nil || h == "" {
		return "agent"
	}
	return h
}

// hostLoad reads the load of the machine the agent runs on from /proc,
// which shows the host also inside a container (AGT-018).
type hostLoad struct {
	proc string
	// local is set when the Docker daemon is known to run on this machine;
	// the values of any other machine would be wrong.
	local bool
	mu    sync.Mutex
	// same is set once the daemon proved to run on this machine.
	same bool
	// last is the CPU reading before, for the difference.
	last cpuTimes
	// cores are the cores of the daemon's host, 0 while it did not say.
	cores atomic.Int64
}

// cpuTimes are the times of all cores since the start of the machine.
type cpuTimes struct{ busy, total uint64 }

var errProc = errors.New("not the expected format")

// parseCPU reads the times of all cores from /proc/stat and counts the
// cores. Time stolen by a hypervisor counts as busy; guest time is part of
// user time already.
func parseCPU(stat string) (t cpuTimes, cores int, err error) {
	for line := range strings.Lines(stat) {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		if f[0] != "cpu" {
			cores++
			continue
		}
		for i, v := range f[1:min(len(f), 9)] {
			n, err := strconv.ParseUint(v, 10, 64)
			if err != nil {
				return cpuTimes{}, 0, errProc
			}
			t.total += n
			if i != 3 && i != 4 { // idle and iowait
				t.busy += n
			}
		}
	}
	if t.total == 0 {
		return cpuTimes{}, 0, errProc
	}
	return t, cores, nil
}

// percentSince is the CPU in use between two readings, 0 to 100 over all
// cores; false when no time passed or the counters went back.
func (t cpuTimes) percentSince(last cpuTimes) (float64, bool) {
	if last.total == 0 || t.total <= last.total || t.busy < last.busy {
		return 0, false
	}
	return min(100, float64(t.busy-last.busy)/float64(t.total-last.total)*100), true
}

// parseMemory reads the memory in use and in all from /proc/meminfo, in
// bytes: what is not available to a new program is in use.
func parseMemory(meminfo string) (used, total int64, err error) {
	kb := map[string]int64{}
	for line := range strings.Lines(meminfo) {
		f := strings.Fields(line)
		if len(f) != 3 || (f[0] != "MemTotal:" && f[0] != "MemAvailable:") {
			continue
		}
		n, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || n < 0 || n > 1<<50 {
			return 0, 0, errProc
		}
		kb[f[0]] = n
	}
	total, avail := kb["MemTotal:"]<<10, kb["MemAvailable:"]<<10
	if _, ok := kb["MemAvailable:"]; !ok || total == 0 || avail > total {
		return 0, 0, errProc
	}
	return total - avail, total, nil
}

func (h *hostLoad) read(name string) string {
	b, err := os.ReadFile(filepath.Join(h.proc, name)) //nolint:gosec // a fixed path under /proc, or a test file
	if err != nil {
		return ""
	}
	return string(b)
}

// hostMetric is the load of the host since the call before; nil when the
// daemon runs on another machine and at the first call.
func (d *Docker) hostMetric(ctx context.Context) *agentproto.HostMetric {
	h := &d.host
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.local && !h.same {
		// Over TCP, such as through a socket proxy, the daemon is the one
		// of this machine when it knows the agent's own container.
		if _, err := d.resolveSelf(ctx); err != nil {
			return nil
		}
		h.same = true
	}
	now, _, err := parseCPU(h.read("stat"))
	used, total, merr := parseMemory(h.read("meminfo"))
	if err = errors.Join(err, merr); err != nil {
		d.log.Debug("host load not read", slog.Any("err", err))
		return nil
	}
	cpu, ok := now.percentSince(h.last)
	h.last = now
	if !ok {
		return nil
	}
	return &agentproto.HostMetric{CPUPercent: cpu, MemBytes: used, MemTotal: total}
}

// hostCores are the cores of the daemon's host as it told them; a socket
// proxy may refuse that, then those of this machine if it is the same.
func (d *Docker) hostCores() float64 {
	if n := d.host.cores.Load(); n > 0 {
		return float64(n)
	}
	if !d.host.local && d.selfID == "" {
		return 0
	}
	_, cores, err := parseCPU(d.host.read("stat"))
	if err != nil {
		return 0
	}
	return float64(cores)
}
