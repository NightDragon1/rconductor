// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// switchBus is what open pages get; onRuntime runs with the number of each
// runtime event, while the panel still sends.
type switchBus struct {
	runtimeBus
	sent      int
	told      int
	onRuntime func(n int)
}

func (b *switchBus) PublishRuntime(id string, rcon, admin, reduced any) {
	b.runtimeBus.PublishRuntime(id, rcon, admin, reduced)
	b.sent++
	if b.onRuntime != nil {
		b.onRuntime(b.sent)
	}
}

func (b *switchBus) PublishDisplay() { b.told++ }

// TestDisplaySwitchedBack covers UI-032: a switch that goes there and back
// before the panel looks leaves no open page at the value in between, which
// it got from the panel's own round, from an agent message or over REST.
func TestDisplaySwitchedBack(t *testing.T) {
	ctx := context.Background()
	setup := func(t *testing.T) (*insightFixture, *switchBus, func(bool)) {
		f := newInsightFixture(t)
		bus := &switchBus{runtimeBus: runtimeBus{last: map[string][]string{}}}
		f.view.bus = bus
		f.data.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{
			{ID: "1", Name: "mc", State: "running"}, {ID: "2", Name: "mc2", State: "running"}}})
		sample(f)
		f.view.WatchDisplay(ctx, bus)
		bus.sent = 0
		return f, bus, func(on bool) {
			t.Helper()
			raw, _ := json.Marshal(on)
			if err := f.view.st.Queries.SetGlobalSetting(ctx, sqlitedb.SetGlobalSettingParams{
				Value: string(raw), UpdatedAt: store.Now(), Key: SettingDisplayCPU}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// shows checks the last event of both servers.
	shows := func(t *testing.T, bus *switchBus, want bool) {
		t.Helper()
		for _, id := range []string{"s1", "s2"} {
			all := bus.last[id]
			var rt Runtime
			if len(all) == 0 || json.Unmarshal([]byte(all[len(all)-1]), &rt) != nil || rt.Container == nil {
				t.Fatalf("%s: events %v", id, all)
			}
			if got := rt.Container.CPUPercent != nil; got != want {
				t.Errorf("%s: the open page shows the CPU = %v, stored is %v", id, got, want)
			}
		}
	}

	t.Run("own round", func(t *testing.T) {
		f, bus, set := setup(t)
		bus.onRuntime = func(n int) {
			switch n {
			case 1:
				set(true)
			case 2:
				set(false)
			}
		}
		set(false)
		// One call for each of the three changes.
		for range 3 {
			f.view.DisplayChanged()
		}
		if bus.sent < 2 {
			t.Fatalf("%d events, the switch did not go back", bus.sent)
		}
		shows(t, bus, false)
	})
	t.Run("agent message", func(t *testing.T) {
		f, bus, set := setup(t)
		set(false)
		sample(f)
		shows(t, bus, false)
		set(true)
		for range 2 {
			f.view.DisplayChanged()
		}
		shows(t, bus, true)
	})
	t.Run("page loaded over REST", func(t *testing.T) {
		f, bus, set := setup(t)
		set(false)
		if f.view.Display(ctx).CPU {
			t.Fatal("the switch is not off")
		}
		set(true)
		for range 2 {
			f.view.DisplayChanged()
		}
		if bus.told != 1 {
			t.Errorf("server admins told %d times to load again, want 1", bus.told)
		}
	})
	t.Run("nothing changed", func(t *testing.T) {
		f, bus, _ := setup(t)
		f.view.DisplayChanged()
		if bus.sent != 0 || bus.told != 0 {
			t.Errorf("%d events, told %d times, want none", bus.sent, bus.told)
		}
	})
}

// sample is a metrics message of the agent for both servers.
func sample(f *insightFixture) {
	f.data.Metrics("a1", agentproto.Metrics{Containers: []agentproto.Metric{{Name: "mc", CPUPercent: 5}, {Name: "mc2", CPUPercent: 6}}})
}
