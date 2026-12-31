// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/ops/backup"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/users"
)

// The actions at the backups in the audit log (NFR-022).
const (
	actionBackupList     = "backup.list"
	actionBackupCreate   = "backup.create"
	actionBackupDownload = "backup.download"
	actionBackupDelete   = "backup.delete"
)

// backupsAdmin lets only the RCON admin at the backups (NFR-022); a refused
// call is logged and audited like every refused action of the administration.
func (s *apiServer) backupsAdmin(ctx context.Context, action, name string) error {
	req := adminRequest(ctx)
	if req.Actor.Role == perm.RCONAdmin {
		return nil
	}
	perm.LogDenied(s.log, perm.Denial{RequestID: req.RequestID, SessionRef: req.SessionRef, User: req.Pseudonym,
		Role: req.Actor.Role, Reason: string(api.ReasonCodeForbidden), Action: action})
	_ = s.auditBackup(ctx, req, action, name, audit.ResultDenied, string(api.ReasonCodeForbidden))
	return &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden}
}

// auditBackup writes an entry and logs when that fails; what changes or gives
// out a backup does not go on then.
func (s *apiServer) auditBackup(ctx context.Context, req users.Request, action, name string, result audit.Result, reason string) error {
	_, err := audit.Write(ctx, s.store.DB, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: "backup", TargetID: name, Action: action, Result: result, Reason: reason,
	})
	if err != nil {
		s.log.Error("audit entry not written", slog.String("action", action), slog.Any("err", err))
	}
	return err
}

// backupFailed audits a failed action at a backup and returns the answer.
func (s *apiServer) backupFailed(ctx context.Context, action, name string, err error) error {
	p := &problem{status: http.StatusInternalServerError, reason: api.ReasonCodeActionFailed, code: "backup.failed", detail: "the backup failed"}
	switch {
	case errors.Is(err, backup.ErrNotFound):
		p = &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound}
	case errors.Is(err, backup.ErrRunning):
		p = &problem{status: http.StatusConflict, reason: api.ReasonCodeConflict, code: "backup.running", detail: err.Error()}
	case errors.Is(err, backup.ErrNoSpace):
		p = &problem{status: http.StatusInsufficientStorage, reason: api.ReasonCodeActionFailed, code: "backup.no_space", detail: backup.ErrNoSpace.Error()}
	}
	reason := string(p.reason)
	if p.code != "" {
		reason = p.code
	}
	_ = s.auditBackup(ctx, adminRequest(ctx), action, name, audit.ResultError, reason)
	return p
}

func apiBackup(e backup.Entry) api.Backup {
	kind := api.Auto
	switch e.Kind {
	case backup.KindPreMigrate:
		kind = api.PreMigrate
	case backup.KindManual:
		kind = api.Manual
	case backup.KindAuto:
	}
	return api.Backup{Name: e.Name, CreatedAt: e.At, Size: e.Size, Kind: kind}
}

func (s *apiServer) ListBackups(ctx context.Context, _ api.ListBackupsRequestObject) (api.ListBackupsResponseObject, error) {
	if err := s.backupsAdmin(ctx, actionBackupList, ""); err != nil {
		return nil, err
	}
	all, err := backup.List(s.backups.Dir)
	if err != nil {
		return nil, err
	}
	out := api.ListBackups200JSONResponse{Items: make([]api.Backup, 0, len(all))}
	for i := len(all) - 1; i >= 0; i-- { // the newest first
		out.Items = append(out.Items, apiBackup(all[i]))
	}
	return out, nil
}

// CreateBackup writes a backup; without its audit entry it does not stay.
func (s *apiServer) CreateBackup(ctx context.Context, _ api.CreateBackupRequestObject) (api.CreateBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, actionBackupCreate, ""); err != nil {
		return nil, err
	}
	e, err := s.backups.Manual(ctx)
	if err != nil {
		return nil, s.backupFailed(ctx, actionBackupCreate, "", err)
	}
	if err := s.auditBackup(ctx, adminRequest(ctx), actionBackupCreate, e.Name, audit.ResultOK, ""); err != nil {
		if rerr := s.backups.Delete(e.Name, nil); rerr != nil && !errors.Is(rerr, backup.ErrNotFound) {
			s.log.Error("backup without an audit entry not removed", slog.String("file", e.Name), slog.Any("err", rerr))
		}
		return nil, err
	}
	return api.CreateBackup201JSONResponse(apiBackup(e)), nil
}

// DownloadBackup streams a backup; it is audited before the first byte.
func (s *apiServer) DownloadBackup(ctx context.Context, req api.DownloadBackupRequestObject) (api.DownloadBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, actionBackupDownload, req.Name); err != nil {
		return nil, err
	}
	f, e, err := s.backups.Open(req.Name)
	if err != nil {
		return nil, s.backupFailed(ctx, actionBackupDownload, req.Name, err)
	}
	if err := s.auditBackup(ctx, adminRequest(ctx), actionBackupDownload, e.Name, audit.ResultOK, ""); err != nil {
		_ = f.Close()
		return nil, err
	}
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": e.Name})
	return api.DownloadBackup200ApplicationoctetStreamResponse{Body: f, ContentLength: e.Size,
		Headers: api.DownloadBackup200ResponseHeaders{ContentDisposition: &disposition}}, nil
}

// DeleteBackup deletes a backup; it is audited before the file goes, and a
// delete that then fails has a second entry.
func (s *apiServer) DeleteBackup(ctx context.Context, req api.DeleteBackupRequestObject) (api.DeleteBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, actionBackupDelete, req.Name); err != nil {
		return nil, err
	}
	var unaudited error
	err := s.backups.Delete(req.Name, func() error {
		unaudited = s.auditBackup(ctx, adminRequest(ctx), actionBackupDelete, req.Name, audit.ResultOK, "")
		return unaudited
	})
	if unaudited != nil {
		return nil, unaudited
	}
	if err != nil {
		return nil, s.backupFailed(ctx, actionBackupDelete, req.Name, err)
	}
	return api.DeleteBackup204Response{}, nil
}
