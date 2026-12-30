// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package telnet is the protocol telnet (PROT-004): the console of a game over Telnet (7 Days to Die).
package telnet

import (
	"context"
	"errors"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "telnet"

// Adapter opens connections of the protocol.
type Adapter struct{}

var _ rcon.Adapter = Adapter{}

var errNotBuilt = errors.New("telnet: not built yet")

// Dial connects and authenticates; not built yet, no shipped profile names
// the protocol.
func (Adapter) Dial(context.Context, string, logging.Secret) (rcon.Conn, error) {
	return nil, errNotBuilt
}
