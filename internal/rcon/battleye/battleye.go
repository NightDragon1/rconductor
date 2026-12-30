// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package battleye is the protocol battleye (PROT-004): BattlEye RCon, a protocol over UDP (DayZ, Arma 3).
package battleye

import (
	"context"
	"errors"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "battleye"

// Adapter opens connections of the protocol.
type Adapter struct{}

var _ rcon.Adapter = Adapter{}

var errNotBuilt = errors.New("battleye: not built yet")

// Dial connects and authenticates; not built yet, no shipped profile names
// the protocol.
func (Adapter) Dial(context.Context, string, logging.Secret) (rcon.Conn, error) {
	return nil, errNotBuilt
}
