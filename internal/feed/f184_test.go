// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package feed

import (
	"context"
	"testing"
	"testing/synctest"

	"github.com/NightDragon1/rconductor/internal/logmask"
)

// listMasking masks with the built-in list.
type listMasking struct{}

func (listMasking) ServerLines(_ context.Context, _ string, lines []string) []string {
	return logmask.ListLines(lines)
}

// TestF184ColoredMessage: the value in a colored server message is masked,
// and nothing of the color sequences stays in the text.
func TestF184ColoredMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r := &recorder{}
		f := New(ctx, listMasking{}, r)
		f.Message("s1", "\x1b[36mpassword\x1b[0m=hunter2 next")
		synctest.Wait()
		if e := r.all(); len(e) != 1 || len(e[0].m.Lines) != 1 || e[0].m.Lines[0].Text != "password=••• next" {
			t.Errorf("events: %+v", e)
		}
	})
}
