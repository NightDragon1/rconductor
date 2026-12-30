// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/perm"
)

// backupsAdmin lets only the RCON admin at the backups (NFR-022); a refused
// call is logged and audited like every refused action of the administration.
func (s *apiServer) backupsAdmin(ctx context.Context, action, name string) error {
	req := adminRequest(ctx)
	if req.Actor.Role == perm.RCONAdmin {
		return nil
	}
	const reason = string(api.ReasonCodeForbidden)
	perm.LogDenied(s.log, perm.Denial{RequestID: req.RequestID, SessionRef: req.SessionRef, User: req.Pseudonym,
		Role: req.Actor.Role, Reason: reason, Action: action})
	if _, err := audit.Write(ctx, s.store.DB, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: "backup", TargetID: name, Action: action, Result: audit.ResultDenied, Reason: reason,
	}); err != nil {
		s.log.Error("audit entry not written", slog.String("action", action), slog.Any("err", err))
	}
	return &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden}
}

func (s *apiServer) ListBackups(ctx context.Context, _ api.ListBackupsRequestObject) (api.ListBackupsResponseObject, error) {
	if err := s.backupsAdmin(ctx, "backup.list", ""); err != nil {
		return nil, err
	}
	return nil, notImplemented("listBackups")
}

func (s *apiServer) CreateBackup(ctx context.Context, _ api.CreateBackupRequestObject) (api.CreateBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, "backup.create", ""); err != nil {
		return nil, err
	}
	return nil, notImplemented("createBackup")
}

func (s *apiServer) DownloadBackup(ctx context.Context, req api.DownloadBackupRequestObject) (api.DownloadBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, "backup.download", req.Name); err != nil {
		return nil, err
	}
	return nil, notImplemented("downloadBackup")
}

func (s *apiServer) DeleteBackup(ctx context.Context, req api.DeleteBackupRequestObject) (api.DeleteBackupResponseObject, error) {
	if err := s.backupsAdmin(ctx, "backup.delete", req.Name); err != nil {
		return nil, err
	}
	return nil, notImplemented("deleteBackup")
}
