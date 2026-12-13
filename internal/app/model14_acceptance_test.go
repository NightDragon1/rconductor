// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package app

import (
	"context"
	"net"
	"os"
	"os/exec"
	"regexp"
	"testing"
	"time"
)

// TestModel14BlackBox runs the black-box acceptance tests of 1.4
// (acceptance/, tag rcd14) against a panel with the rights model 1.4
// switched on through the test constructor (D-143), while the flag
// model.v2 exists. RCD_ACCEPTANCE_RUN narrows them (go test -run).
func TestModel14BlackBox(t *testing.T) {
	if os.Getenv("RCD_MODEL14_BLACKBOX") != "1" {
		t.Skip("set RCD_MODEL14_BLACKBOX=1 to run the black-box tests of 1.4 against the flag")
	}
	root := t.TempDir()
	cfg := testConfig(t, root)
	var out, console syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	errc := make(chan error, 1)
	go func() {
		errc <- RunPanel(ctx, cfg, &out, PanelOptions{
			Ready: func(a net.Addr) { ready <- a.String() }, Console: &console, HashParams: &fastHash, ModelV2: true,
		})
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-errc:
		cancel()
		t.Fatalf("panel did not start: %v\n%s", err, out.String())
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatal("panel not ready in time")
	}
	t.Cleanup(func() { cancel(); <-errc })
	pw := regexp.MustCompile(`password: (\S+)`).FindStringSubmatch(console.String())[1]
	args := []string{"test", "-count=1", "-tags", "rcd14", "./..."}
	if run := os.Getenv("RCD_ACCEPTANCE_RUN"); run != "" {
		args = append(args, "-run", run)
	}
	cmd := exec.Command("go", args...)
	cmd.Dir = "../../acceptance"
	cmd.Env = append(os.Environ(), "RCD_ACCEPTANCE_URL=http://"+addr, "RCD_ACCEPTANCE_ADMIN_PASSWORD="+pw)
	b, err := cmd.CombinedOutput()
	t.Logf("%s", b)
	if err != nil {
		t.Fatalf("acceptance tests of 1.4: %v", err)
	}
}
