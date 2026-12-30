// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package webrcon is the protocol webrcon (PROT-004): WebRCON, commands and messages as JSON over a WebSocket (Rust).
package webrcon

import (
	"context"
	"errors"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "webrcon"

// Adapter opens connections of the protocol.
type Adapter struct{}

var _ rcon.Adapter = Adapter{}

var errNotBuilt = errors.New("webrcon: not built yet")

// Dial connects and authenticates; not built yet, no shipped profile names
// the protocol.
func (Adapter) Dial(context.Context, string, logging.Secret) (rcon.Conn, error) {
	return nil, errNotBuilt
}
