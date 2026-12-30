// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/ops/keys"
)

type apiBackup struct {
	Name, Kind string
	CreatedAt  string `json:"created_at"`
	Size       int64
}

// freshBackup writes a backup as the RCON admin and returns its name.
func (f *rightsFixture) freshBackup() string {
	f.t.Helper()
	var b apiBackup
	f.as(rA).must(http.MethodPost, "/backups", nil, &b, http.StatusCreated)
	return b.Name
}

// get returns status, headers and body of a call without a request body.
func (c *client) get(method, path string) (int, http.Header, []byte) {
	c.t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+"/api/v1"+path, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Origin", c.base)
	req.Header.Set("X-RCD-Request", "1")
	req.AddCookie(c.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatal(err)
	}
	return resp.StatusCode, resp.Header, body
}

// TestNFR022Backups covers NFR-022 over the API: the start removes what an
// interrupted backup left; the RCON admin lists, writes, downloads and
// deletes; the file is a whole database without the master key; a name that
// is not in the list reaches nothing; every action is audited.
func TestNFR022Backups(t *testing.T) {
	root := t.TempDir()
	cfg := testConfig(t, root)
	if err := os.MkdirAll(cfg.BackupDir, 0o750); err != nil {
		t.Fatal(err)
	}
	// Young enough that no scheduled backup is due during the test.
	autoAt := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	beforeAt := autoAt.Add(time.Hour)
	auto := "rconductor-" + autoAt.Format("20060102T150405") + ".000Z-auto.db"
	before := "rconductor-" + beforeAt.Format("20060102T150405") + ".000Z-pre-migrate-v33.db"
	left := "rconductor-" + beforeAt.Format("20060102T150405") + ".000Z-auto.db.partial"
	for name, content := range map[string]string{auto: "12345", before: "1234567", left: "1", "notes.partial": "mine", "notes.db": "mine"} {
		if err := os.WriteFile(filepath.Join(cfg.BackupDir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out, console syncBuffer
	addr, stop := startPanel(t, cfg, &out, &console)
	t.Cleanup(func() { _ = stop() })
	exists := func(name string) bool {
		_, err := os.Stat(filepath.Join(cfg.BackupDir, name))
		return err == nil
	}
	if exists(left) || !exists("notes.partial") || !exists("notes.db") {
		t.Errorf("after the start: left over %v, own files %v %v", exists(left), exists("notes.partial"), exists("notes.db"))
	}
	m := regexp.MustCompile(`password: (\S+)`).FindStringSubmatch(console.String())
	admin := login(t, "http://"+addr, "admin", m[1])
	admin.must(http.MethodPost, "/me/password", map[string]string{"current_password": m[1], "new_password": matrixPassword}, nil, http.StatusNoContent)

	var made apiBackup
	admin.must(http.MethodPost, "/backups", nil, &made, http.StatusCreated)
	var list struct{ Items []apiBackup }
	admin.must(http.MethodGet, "/backups", nil, &list, http.StatusOK)
	want := []apiBackup{made, {before, "pre_migrate", beforeAt.Format(time.RFC3339), 7}, {auto, "auto", autoAt.Format(time.RFC3339), 5}}
	if !slices.Equal(list.Items, want) || made.Kind != "manual" || made.Size == 0 {
		t.Errorf("list = %+v, want %+v", list.Items, want)
	}

	status, header, file := admin.get(http.MethodGet, "/backups/"+made.Name+"/file")
	if status != http.StatusOK || int64(len(file)) != made.Size || header.Get("Content-Disposition") != "attachment; filename="+made.Name {
		t.Errorf("download = %d, %d bytes, %q", status, len(file), header.Get("Content-Disposition"))
	}
	key, err := os.ReadFile(filepath.Join(cfg.SecretsDir, keys.FileName))
	if err != nil || len(key) < 32 || bytes.Contains(file, bytes.TrimSpace(key)) {
		t.Errorf("master key: %d bytes, %v; in the backup: %v", len(key), err, bytes.Contains(file, bytes.TrimSpace(key)))
	}
	copied := filepath.Join(root, "copy.db")
	if err := os.WriteFile(copied, file, 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", copied)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var check, user string
	if err := db.QueryRowContext(context.Background(), `PRAGMA integrity_check`).Scan(&check); err != nil || check != "ok" {
		t.Errorf("integrity of the download: %q %v", check, err)
	}
	if err := db.QueryRowContext(context.Background(), `SELECT pseudonym FROM users`).Scan(&user); err != nil || user != "admin" {
		t.Errorf("user in the download: %q %v", user, err)
	}

	for _, name := range []string{"notes.db", left, "unknown.db", "../data/rconductor.db", "../secrets/" + keys.FileName, "./" + auto, filepath.Join(cfg.BackupDir, auto)} {
		p := "/backups/" + url.PathEscape(name)
		for _, c := range []struct{ method, path string }{{http.MethodGet, p + "/file"}, {http.MethodDelete, p}} {
			if status, _, body := admin.get(c.method, c.path); status != http.StatusNotFound {
				t.Errorf("%s %s = %d %.80s, want 404", c.method, c.path, status, body)
			}
		}
	}
	if !exists(auto) || !exists("notes.db") {
		t.Error("a refused name deleted a file")
	}
	admin.must(http.MethodDelete, "/backups/"+made.Name, nil, nil, http.StatusNoContent)
	if exists(made.Name) {
		t.Error("the deleted backup is still there")
	}
	admin.must(http.MethodDelete, "/backups/"+made.Name, nil, nil, http.StatusNotFound)

	_, _, body := admin.get(http.MethodGet, "/audit?kind=admin&limit=200")
	var page struct {
		Items []struct {
			Action, Result string
			TargetID       string `json:"target_id"`
		}
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range page.Items {
		if strings.HasPrefix(e.Action, "backup.") && e.TargetID == made.Name {
			got[e.Action+" "+e.Result]++
		}
	}
	for _, w := range []string{"backup.create ok", "backup.download ok", "backup.delete ok", "backup.delete error"} {
		if got[w] != 1 {
			t.Errorf("audit entries %q = %d, want 1 (%v)", w, got[w], got)
		}
	}
}
