// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/perm"
)

// backupsAdmin lets only the RCON admin at the backups (NFR-022).
func backupsAdmin(ctx context.Context) error {
	if p, ok := principal(ctx); !ok || perm.Role(p.Role) != perm.RCONAdmin {
		return &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden}
	}
	return nil
}

func (s *apiServer) ListBackups(ctx context.Context, _ api.ListBackupsRequestObject) (api.ListBackupsResponseObject, error) {
	if err := backupsAdmin(ctx); err != nil {
		return nil, err
	}
	return nil, notImplemented("listBackups")
}

func (s *apiServer) CreateBackup(ctx context.Context, _ api.CreateBackupRequestObject) (api.CreateBackupResponseObject, error) {
	if err := backupsAdmin(ctx); err != nil {
		return nil, err
	}
	return nil, notImplemented("createBackup")
}

func (s *apiServer) DownloadBackup(ctx context.Context, _ api.DownloadBackupRequestObject) (api.DownloadBackupResponseObject, error) {
	if err := backupsAdmin(ctx); err != nil {
		return nil, err
	}
	return nil, notImplemented("downloadBackup")
}

func (s *apiServer) DeleteBackup(ctx context.Context, _ api.DeleteBackupRequestObject) (api.DeleteBackupResponseObject, error) {
	if err := backupsAdmin(ctx); err != nil {
		return nil, err
	}
	return nil, notImplemented("deleteBackup")
}
