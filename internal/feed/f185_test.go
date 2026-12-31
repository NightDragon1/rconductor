// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package feed

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/logmask"
)

// patternMasking masks with one pattern of a profile and counts its calls.
type patternMasking struct{ calls *int }

func (p patternMasking) ServerLines(_ context.Context, _ string, lines []string) []string {
	*p.calls++
	m := (*logmask.Masker)(nil).WithPatterns([]*regexp.Regexp{regexp.MustCompile(`^(pin )\d+`)})
	out, _ := m.Lines(lines, logmask.Budget{})
	return out
}

// TestF185MessageOfSeveralLines: a message of several lines is masked in
// each of them, in one call, and stays one message with one number and the
// bound of a message.
func TestF185MessageOfSeveralLines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r, calls := &recorder{}, 0
		f := New(ctx, patternMasking{&calls}, r)
		f.Message("s1", "status\npin 1234\npin 5678")
		f.Message("s1", "pin 1")
		f.Message("s1", strings.Repeat("a\n", MaxMessage))
		time.Sleep(time.Second)
		synctest.Wait()
		var texts []string
		for _, e := range r.all() {
			if e.m.First != uint64(len(texts)+1) || e.m.Omitted != 0 {
				t.Errorf("event %+v", e)
			}
			for _, l := range e.m.Lines {
				texts = append(texts, l.Text)
			}
		}
		if len(texts) != 3 || !slices.Equal(texts[:2], []string{"status\npin •••\npin •••", "pin •••"}) || texts[2] != strings.Repeat("a\n", MaxMessage/2) {
			t.Errorf("messages: %.200q", texts)
		}
		if calls != len(r.all()) {
			t.Errorf("%d calls for %d events", calls, len(r.all()))
		}
	})
}
