// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package backup writes consistent copies of the panel database to the
// backup directory (NFR-008). The master key lives in /secrets and is never
// part of a backup (SEC-005).
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
)

// Kind tells why a backup was made; each kind has its own retention.
type Kind string

// Backup kinds.
const (
	KindAuto       Kind = "auto"
	KindPreMigrate Kind = "pre-migrate"
	// KindManual is a backup of the RCON admin; it is never pruned (NFR-022).
	KindManual Kind = "manual"
)

// Errors a caller tells apart (NFR-022).
var (
	ErrRunning  = errors.New("a backup is running already")
	ErrNoSpace  = errors.New("no space left for the backup")
	ErrNotFound = errors.New("no such backup")
)

// Settings keys and their defaults (decision for M0, stored in settings).
const (
	SettingInterval         = "backup.interval"
	SettingKeepAuto         = "backup.keep_auto"
	SettingKeepPreMigration = "backup.keep_pre_migration"

	DefaultInterval         = 24 * time.Hour
	DefaultKeepAuto         = 7
	DefaultKeepPreMigration = 3

	// MinInterval guards against a misconfigured interval filling the disk.
	MinInterval = time.Hour
)

const tsLayout = "20060102T150405.000Z"

var nameRE = regexp.MustCompile(`^rconductor-(\d{8}T\d{6}\.\d{3}Z)-(auto|pre-migrate|manual)(-v\d+)?\.db$`)

// Policy holds the backup settings in effect.
type Policy struct {
	Interval         time.Duration
	KeepAuto         int
	KeepPreMigration int
}

// DefaultPolicy returns the defaults.
func DefaultPolicy() Policy {
	return Policy{Interval: DefaultInterval, KeepAuto: DefaultKeepAuto, KeepPreMigration: DefaultKeepPreMigration}
}

func (p Policy) keep(k Kind) int {
	if k == KindPreMigrate {
		return p.KeepPreMigration
	}
	return p.KeepAuto
}

// EnsureDefaults stores the default backup settings unless they exist.
func EnsureDefaults(ctx context.Context, s *store.Store) error {
	for key, v := range map[string]any{
		SettingInterval:         DefaultInterval.String(),
		SettingKeepAuto:         DefaultKeepAuto,
		SettingKeepPreMigration: DefaultKeepPreMigration,
	} {
		if _, err := s.EnsureDefault(ctx, key, v); err != nil {
			return err
		}
	}
	return nil
}

// LoadPolicy reads the backup settings. Missing or invalid values fall back
// to the defaults with a warning, so that a bad setting never stops backups.
func LoadPolicy(ctx context.Context, s *store.Store, log *slog.Logger) Policy {
	p := DefaultPolicy()
	var interval string
	if err := s.GuardedSetting(ctx, log, SettingInterval, &interval); err == nil {
		d, err := time.ParseDuration(interval)
		switch {
		case err != nil:
			log.Warn("invalid backup interval, using default", slog.String("value", interval))
		case d < MinInterval:
			log.Warn("backup interval below minimum, using minimum", slog.String("value", interval))
			p.Interval = MinInterval
		default:
			p.Interval = d
		}
	}
	for key, dst := range map[string]*int{SettingKeepAuto: &p.KeepAuto, SettingKeepPreMigration: &p.KeepPreMigration} {
		var n int
		if err := s.GuardedSetting(ctx, log, key, &n); err == nil {
			if n < 1 {
				log.Warn("backup retention below 1, using 1", slog.String("setting", key))
				n = 1
			}
			*dst = n
		}
	}
	return p
}

// Backuper writes backups of one database into one directory.
type Backuper struct {
	DB  *sql.DB
	Dir string
	Log *slog.Logger
	// Snapshot writes the copy of the database to path; replaced by tests.
	Snapshot func(ctx context.Context, path string) error
	now      func() time.Time

	// busy is held by the one run at a time: schedule, migration or admin.
	busy chan struct{}
	// writing is the name the running backup will have.
	mu      sync.Mutex
	writing string
}

// New returns a Backuper.
func New(db *sql.DB, dir string, log *slog.Logger) *Backuper {
	b := &Backuper{DB: db, Dir: dir, Log: log, now: time.Now, busy: make(chan struct{}, 1)}
	// VACUUM INTO writes a consistent, compacted snapshot without blocking
	// readers.
	b.Snapshot = func(ctx context.Context, path string) error {
		_, err := b.DB.ExecContext(ctx, "VACUUM INTO ?", path)
		return err
	}
	return b
}

// Run writes one backup of the given kind and prunes old backups of that
// kind down to the policy. fromVersion is only used in pre-migration names.
// It waits for a run in progress and logs backup.done or backup.failed.
func (b *Backuper) Run(ctx context.Context, kind Kind, fromVersion int64, p Policy) (string, error) {
	select {
	case b.busy <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-b.busy }()
	return b.run(ctx, kind, fromVersion, p)
}

// Manual writes a backup for the RCON admin (NFR-022). It ends with
// ErrRunning while another run is in progress, and goes on to its end when
// the caller goes away.
func (b *Backuper) Manual(ctx context.Context) (Entry, error) {
	select {
	case b.busy <- struct{}{}:
	default:
		return Entry{}, ErrRunning
	}
	defer func() { <-b.busy }()
	path, err := b.run(context.WithoutCancel(ctx), KindManual, 0, Policy{})
	if err != nil {
		return Entry{}, err
	}
	return b.find(filepath.Base(path))
}

func (b *Backuper) run(ctx context.Context, kind Kind, fromVersion int64, p Policy) (string, error) {
	start := b.now()
	path, err := b.write(ctx, kind, fromVersion, start)
	if err != nil {
		b.Log.Error("backup failed", logging.Event(logging.BackupFailed),
			slog.String("kind", string(kind)), slog.Any("err", err))
		return "", err
	}
	pruned := 0
	if kind != KindManual {
		if pruned, err = b.prune(kind, p.keep(kind)); err != nil {
			b.Log.Warn("pruning old backups failed", slog.String("kind", string(kind)), slog.Any("err", err))
		}
	}
	var size int64
	if fi, err := os.Stat(path); err == nil {
		size = fi.Size()
	}
	b.Log.Info("backup written", logging.Event(logging.BackupDone),
		slog.String("file", filepath.Base(path)), slog.String("kind", string(kind)),
		slog.Int64("bytes", size), slog.Int("pruned", pruned), logging.Duration(time.Since(start)))
	return path, nil
}

func (b *Backuper) write(ctx context.Context, kind Kind, fromVersion int64, at time.Time) (string, error) {
	if err := os.MkdirAll(b.Dir, 0o750); err != nil {
		return "", fmt.Errorf("create backup directory: %w", err)
	}
	name := "rconductor-" + at.UTC().Format(tsLayout) + "-" + string(kind)
	if kind == KindPreMigrate {
		name += fmt.Sprintf("-v%d", fromVersion)
	}
	final := filepath.Join(b.Dir, name+".db")
	partial := final + partialSuffix
	b.setWriting(name + ".db")
	defer b.setWriting("")
	_ = os.Remove(partial)

	// The rename makes the backup appear only when complete.
	if err := b.Snapshot(ctx, partial); err != nil {
		_ = os.Remove(partial)
		if noSpace(err) {
			err = fmt.Errorf("%w: %w", ErrNoSpace, err)
		}
		return "", fmt.Errorf("write snapshot: %w", err)
	}
	if err := os.Chmod(partial, 0o600); err != nil {
		_ = os.Remove(partial)
		return "", fmt.Errorf("set permissions: %w", err)
	}
	if err := os.Rename(partial, final); err != nil {
		_ = os.Remove(partial)
		return "", fmt.Errorf("finish backup: %w", err)
	}
	return final, nil
}

// partialSuffix marks a backup that is not complete.
const partialSuffix = ".partial"

func (b *Backuper) setWriting(name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.writing = name
}

// noSpace reports whether a write failed because the disk is full.
func noSpace(err error) bool {
	var se *sqlite.Error
	return errors.Is(err, syscall.ENOSPC) || errors.As(err, &se) && se.Code()&0xff == sqlite3.SQLITE_FULL
}

// RemovePartial deletes what a backup left behind that the end of the panel
// cut off; only for the start, before any backup runs.
func (b *Backuper) RemovePartial() {
	des, err := os.ReadDir(b.Dir)
	if err != nil {
		return // no directory yet: nothing left behind
	}
	for _, de := range des {
		name, ok := strings.CutSuffix(de.Name(), partialSuffix)
		if !ok || !nameRE.MatchString(name) || !de.Type().IsRegular() {
			continue
		}
		if err := os.Remove(filepath.Join(b.Dir, de.Name())); err != nil {
			b.Log.Warn("incomplete backup not removed", slog.String("file", de.Name()), slog.Any("err", err))
		}
	}
}

// find returns a backup of the list; a name is only ever compared with the
// list and never used as a path (NFR-022).
func (b *Backuper) find(name string) (Entry, error) {
	all, err := List(b.Dir)
	if err != nil {
		return Entry{}, err
	}
	for _, e := range all {
		if e.Name == name {
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

// Open opens a backup for reading; ErrNotFound if the list has no such name.
func (b *Backuper) Open(name string) (*os.File, Entry, error) {
	e, err := b.find(name)
	if err != nil {
		return nil, Entry{}, err
	}
	f, err := os.OpenInRoot(b.Dir, e.Name)
	if errors.Is(err, os.ErrNotExist) {
		err = ErrNotFound
	}
	return f, e, err
}

// Delete removes a backup; ErrRunning while it is being written,
// ErrNotFound if the list has no such name. before, if given, runs once the
// backup is found, and its error keeps the file.
func (b *Backuper) Delete(name string, before func() error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if name != "" && name == b.writing {
		return ErrRunning
	}
	e, err := b.find(name)
	if err != nil {
		return err
	}
	if before != nil {
		if err := before(); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(b.Dir, e.Name)); errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return nil
}

// Entry is one backup file.
type Entry struct {
	Name string
	Kind Kind
	At   time.Time
	Size int64
}

// List returns the backups in dir, oldest first. Unknown files are ignored.
func List(dir string) ([]Entry, error) {
	des, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, de := range des {
		m := nameRE.FindStringSubmatch(de.Name())
		if m == nil || !de.Type().IsRegular() {
			continue
		}
		at, err := time.Parse(tsLayout, m[1])
		if err != nil {
			continue
		}
		fi, err := de.Info()
		if err != nil {
			continue // gone meanwhile
		}
		out = append(out, Entry{Name: de.Name(), Kind: Kind(m[2]), At: at, Size: fi.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, nil
}

func (b *Backuper) prune(kind Kind, keep int) (int, error) {
	all, err := List(b.Dir)
	if err != nil {
		return 0, err
	}
	var same []Entry
	for _, e := range all {
		if e.Kind == kind {
			same = append(same, e)
		}
	}
	removed := 0
	var errs []error
	for i := 0; i < len(same)-keep; i++ {
		if err := os.Remove(filepath.Join(b.Dir, same[i].Name)); err != nil {
			errs = append(errs, err)
			continue
		}
		removed++
	}
	return removed, errors.Join(errs...)
}

// LastAuto returns the time of the newest automatic backup, or zero.
func LastAuto(dir string) time.Time {
	all, err := List(dir)
	if err != nil {
		return time.Time{}
	}
	for i := len(all) - 1; i >= 0; i-- {
		if all[i].Kind == KindAuto {
			return all[i].At
		}
	}
	return time.Time{}
}
