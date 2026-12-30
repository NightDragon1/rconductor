// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package feed

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type event struct {
	server, kind string
	at           time.Time
	m            Messages
}

// recorder is the bus; with hold set, publishing waits for it.
type recorder struct {
	mu     sync.Mutex
	events []event
	hold   chan struct{}
}

func (r *recorder) PublishAgentData(serverID, kind string, data any) {
	if r.hold != nil {
		<-r.hold
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, event{serverID, kind, time.Now(), data.(Messages)})
}

func (r *recorder) all() []event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]event(nil), r.events...)
}

// marker masks the word hunter2 and names the server.
type marker struct{}

func (marker) ServerLines(_ context.Context, serverID string, lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.ReplaceAll(l, "hunter2", "***"+serverID)
	}
	return out
}

// start returns a feed that ends with the test.
func start(t *testing.T) (*Feed, *recorder) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r := &recorder{}
	return New(ctx, marker{}, r), r
}

// PROT-004: a message leaves masked and cleaned, one by one, numbered per
// server, in the form of the contract; the text itself stays text.
func TestPROT004MessagesMaskedAndNumbered(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, r := start(t)
		f.Message("s1", "login hunter2 <b>hi</b>\x00")
		f.Message("s2", "other")
		f.Message("s1", " \x1b ")
		synctest.Wait()
		time.Sleep(Interval)
		f.Message("s1", strings.Repeat("ä", 3000)+"hunter2")
		time.Sleep(time.Second)
		synctest.Wait()
		texts := map[string][]string{}
		for _, e := range r.all() {
			if e.kind != "feed" || e.m.Omitted != 0 || e.m.Run == "" || e.m.First != uint64(len(texts[e.server])+1) {
				t.Errorf("event %+v", e)
			}
			for _, l := range e.m.Lines {
				texts[e.server] = append(texts[e.server], l.Text)
			}
		}
		if got := texts["s1"]; len(got) != 2 || got[0] != "login ***s1 <b>hi</b>" || got[1] != strings.Repeat("ä", 2048) {
			t.Errorf("messages of s1: %.200q", got)
		}
		if got := texts["s2"]; len(got) != 1 || got[0] != "other" {
			t.Errorf("messages of s2: %q", got)
		}
		b, err := json.Marshal(Messages{Lines: []Line{{"a"}}, First: 3, Run: "r"})
		if want := `{"lines":[{"text":"a"}],"first":3,"run":"r","omitted":0}`; err != nil || string(b) != want {
			t.Errorf("%s, want %s", b, want)
		}
	})
}

// PROT-004, SEC-006: a flood is sent at most four times and with at most 50
// messages per second, in order; what did not fit is told as omitted right
// where it is missing, and nothing is lost without a count. Message returns
// at once although the browsers' side stands still.
func TestPROT004Flood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f, r := start(t)
		r.hold = make(chan struct{})
		const total = 2000
		begin := time.Now()
		for i := range 500 {
			f.Message("s1", fmt.Sprint(i+1))
		}
		if d := time.Since(begin); d != 0 {
			t.Fatalf("Message waited %v", d)
		}
		close(r.hold)
		for i := 500; i < total; i++ {
			time.Sleep(time.Millisecond)
			f.Message("s1", fmt.Sprint(i+1))
		}
		time.Sleep(10 * time.Second)
		synctest.Wait()
		events := r.all()
		next, sent, omitted := uint64(1), 0, uint64(0)
		for i, e := range events {
			next += e.m.Omitted
			omitted += e.m.Omitted
			if e.m.First != next {
				t.Fatalf("event %d starts at %d, want %d", i, e.m.First, next)
			}
			for _, l := range e.m.Lines {
				if l.Text != fmt.Sprint(next) {
					t.Fatalf("event %d: message %q has number %d", i, l.Text, next)
				}
				next++
				sent++
			}
			inSecond, lines := 0, 0
			for _, o := range events[i:] {
				if o.at.Sub(e.at) < time.Second {
					inSecond++
					lines += len(o.m.Lines)
				}
			}
			if inSecond > 4 || lines > 50 {
				t.Fatalf("%d events with %d messages within a second", inSecond, lines)
			}
		}
		if next != total+1 || uint64(sent)+omitted != total || omitted == 0 || sent < 64 {
			t.Errorf("next %d, sent %d, omitted %d of %d", next, sent, omitted, total)
		}
		// Over: the next message comes without a wait and without a gap.
		n := len(events)
		at := time.Now()
		f.Message("s1", "calm")
		synctest.Wait()
		if e := r.all(); len(e) != n+1 || e[n].m.Omitted != 0 || !e[n].at.Equal(at) {
			t.Errorf("after the flood: %+v", e[n:])
		}
	})
}

// A stopped panel sends nothing more.
func TestPROT004EndsWithThePanel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := &recorder{}
		f := New(ctx, marker{}, r)
		f.Message("s1", "a")
		synctest.Wait()
		f.Message("s1", "b")
		cancel()
		f.Message("s1", "c")
		synctest.Wait()
		time.Sleep(time.Minute)
		if e := r.all(); len(e) != 1 || len(e[0].m.Lines) != 1 {
			t.Errorf("events = %+v", e)
		}
	})
}
