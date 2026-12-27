// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
	"time"

	"github.com/NightDragon1/rconductor/internal/cache"
	"github.com/NightDragon1/rconductor/internal/connmgr"
)

// States of a server for every role in scope (SRV-009, D-366): of its
// container while the agent is connected, else the reachability over RCON.
const (
	StateRunning      = "running"
	StateStopped      = "stopped"
	StatePaused       = "paused"
	StateRestarting   = "restarting"
	StateDead         = "dead"
	StateRCONError    = "rcon_error"
	StateOnline       = "online"
	StateOffline      = "offline"
	StateAuthFailed   = "auth_failed"
	StateCertMismatch = "cert_mismatch"
)

// Reachability gives the status of a server over RCON and since when.
type Reachability func(serverID string) (connmgr.Status, time.Time)

// UseReachability sets the source of the RCON status; call it before the
// panel serves.
func (v *View) UseReachability(f Reachability) { v.reach = f }

// StatusChanged publishes the runtime of a server whose RCON status
// changed: the state depends on it also without a message of the agent.
func (v *View) StatusChanged(serverID string) { v.publishRuntime(context.Background(), serverID) }

// stateOf is the state of a server and since when it holds; the zero time
// means unknown. c is nil without an agent or a container.
func (v *View) stateOf(serverID string, c *cache.ContainerView) (string, time.Time) {
	var status connmgr.Status
	var since time.Time
	if v.reach != nil {
		status, since = v.reach(serverID)
	}
	if c != nil {
		switch c.State {
		case "running":
			if v.reach != nil && status != connmgr.Connected {
				return StateRCONError, since
			}
			return StateRunning, c.StartedAt
		case "created":
			return StateStopped, time.Time{} // it never ran
		case "exited", "removing":
			return StateStopped, c.FinishedAt
		case "paused":
			return StatePaused, c.StateSince
		case "restarting":
			return StateRestarting, c.StateSince
		case "dead":
			if !c.FinishedAt.IsZero() {
				return StateDead, c.FinishedAt
			}
			return StateDead, c.StateSince
		}
	}
	switch status {
	case connmgr.Connected:
		return StateOnline, since
	case connmgr.AuthFailed:
		return StateAuthFailed, since
	case connmgr.CertMismatch:
		return StateCertMismatch, since
	case connmgr.Offline:
		return StateOffline, since
	}
	return "", time.Time{}
}
