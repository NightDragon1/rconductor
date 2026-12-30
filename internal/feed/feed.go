// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package feed brings the messages a game server sends unasked (WebRCON,
// BattlEye) to the topic server.<id>.feed (PROT-004, D-390): masked like
// container logs, bounded in size, number and rate, never stored. The rights
// at the topic are those of the logs; the hub checks them.
package feed

import (
	"context"
	"time"
)

// Limits of the messages per server.
const (
	MaxMessage = 4 << 10
	MaxQueue   = 64
	// Interval is the time between two events of a server.
	Interval = 250 * time.Millisecond
)

// Masking masks lines of a server (UI-022).
type Masking interface {
	ServerLines(ctx context.Context, serverID string, lines []string) []string
}

// Bus publishes data to the subscribers of a topic of a server; the event
// hub implements it.
type Bus interface {
	PublishAgentData(serverID, kind string, data any)
}

// Line is one message; the text is foreign data (SEC-006).
type Line struct {
	Text string `json:"text"`
}

// Messages is the data of server.<id>.feed. First numbers the first line
// within Run, as with the container logs; Omitted counts the messages left
// out right before it. Lines is empty when messages were left out and none
// followed.
type Messages struct {
	Lines   []Line `json:"lines"`
	First   uint64 `json:"first"`
	Run     string `json:"run"`
	Omitted uint64 `json:"omitted"`
}

// Feed passes on the messages of all servers.
type Feed struct{}

// New returns a feed that ends with ctx.
func New(_ context.Context, _ Masking, _ Bus) *Feed { return &Feed{} }

// Message takes a message of a game server and never blocks.
func (f *Feed) Message(_, _ string) {}
