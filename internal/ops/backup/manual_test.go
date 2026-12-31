// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/logtest"
)

func newManual(t *testing.T) (*Backuper, *syncBuffer) {
	t.Helper()
	root := t.TempDir()
	s := migratedStore(t, filepath.Join(root, "data"))
	logs := &syncBuffer{}
	return New(s.DB, filepath.Join(root, "backups"), newLogger(logs)), logs
}

func kinds(t *testing.T, b *Backuper) []Kind {
	t.Helper()
	all, err := List(b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []Kind
	for _, e := range all {
		out = append(out, e.Kind)
	}
	return out
}

// held is a snapshot that waits: started tells that it runs, release lets
// it finish.
func held(b *Backuper) (started chan string, release chan struct{}) {
	started, release = make(chan string, 1), make(chan struct{})
	write := b.Snapshot
	b.Snapshot = func(ctx context.Context, path string) error {
		started <- path
		<-release
		return write(ctx, path)
	}
	return started, release
}

// NFR-022: one backup at a time. While one runs, a manual one is refused and
// a scheduled one waits and is made afterwards; the running one is not in
// the list, and deleting it is refused. It ends although the caller is gone.
func TestNFR022OneAtATime(t *testing.T) {
	b, _ := newManual(t)
	started, release := held(b)
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		e   Entry
		err error
	}
	manual := make(chan result, 1)
	go func() {
		e, err := b.Manual(ctx)
		manual <- result{e, err}
	}()
	name := filepath.Base(<-started)
	name = name[:len(name)-len(partialSuffix)]
	cancel()
	if _, err := b.Manual(context.Background()); !errors.Is(err, ErrRunning) {
		t.Errorf("second manual backup: %v, want ErrRunning", err)
	}
	if err := b.Delete(name, nil); !errors.Is(err, ErrRunning) {
		t.Errorf("delete of the running backup: %v, want ErrRunning", err)
	}
	if got := kinds(t, b); len(got) != 0 {
		t.Errorf("list while the first runs: %v", got)
	}
	// A stopped wait makes no backup.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err := b.Run(stopped, KindAuto, 0, DefaultPolicy()); !errors.Is(err, context.Canceled) {
		t.Errorf("run with an ended context: %v", err)
	}
	auto := make(chan error, 1)
	go func() {
		_, err := b.Run(context.Background(), KindAuto, 0, DefaultPolicy())
		auto <- err
	}()
	close(release)
	if r := <-manual; r.err != nil || r.e.Name != name || r.e.Kind != KindManual || r.e.Size == 0 {
		t.Errorf("manual backup after the caller left: %+v", r)
	}
	if err := <-auto; err != nil {
		t.Errorf("waiting backup: %v", err)
	}
	if got := kinds(t, b); !slices.Equal(got, []Kind{KindManual, KindAuto}) {
		t.Errorf("backups = %v", got)
	}
	if err := b.Delete(name, nil); err != nil {
		t.Errorf("delete afterwards: %v", err)
	}
}

// NFR-022: a full disk is told as such and leaves no half file. The error
// is the one SQLite gives when a database cannot grow.
func TestNFR022NoSpace(t *testing.T) {
	b, logs := newManual(t)
	b.Snapshot = func(ctx context.Context, path string) error {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			return err
		}
		defer func() { _ = db.Close() }()
		db.SetMaxOpenConns(1)
		if _, err := db.ExecContext(ctx, `PRAGMA max_page_count = 4; CREATE TABLE t (b BLOB)`); err != nil {
			return err
		}
		_, err = db.ExecContext(ctx, `INSERT INTO t VALUES (zeroblob(1000000))`)
		return err
	}
	if _, err := b.Manual(context.Background()); !errors.Is(err, ErrNoSpace) {
		t.Errorf("full disk: %v, want ErrNoSpace", err)
	}
	logtest.Wait(t, logs, `"event":"backup.failed"`)
	if des, err := os.ReadDir(b.Dir); err != nil || len(des) != 0 {
		t.Errorf("left behind: %v %v", des, err)
	}
	b.Snapshot = func(context.Context, string) error { return errors.New("broken") }
	if _, err := b.Manual(context.Background()); err == nil || errors.Is(err, ErrNoSpace) || errors.Is(err, ErrRunning) {
		t.Errorf("another failure: %v", err)
	}
}

// NFR-022: the panel never removes a manual backup by itself, and a manual
// one counts for no other kind.
func TestNFR022ManualIsKept(t *testing.T) {
	b, _ := newManual(t)
	one := Policy{Interval: time.Hour, KeepAuto: 1, KeepPreMigration: 1}
	for range 3 {
		if _, err := b.Manual(context.Background()); err != nil {
			t.Fatal(err)
		}
		if _, err := b.Run(context.Background(), KindAuto, 0, one); err != nil {
			t.Fatal(err)
		}
	}
	n := map[Kind]int{}
	for _, k := range kinds(t, b) {
		n[k]++
	}
	if n[KindManual] != 3 || n[KindAuto] != 1 {
		t.Errorf("backups = %v, want 3 manual and 1 auto", n)
	}
}
