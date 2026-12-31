// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import "strings"

// rustStatus is the player list of the Rust-like server: one line per
// player below the header with Steam id, name and ping, as the profile
// rust reads it (SRV-010).
const rustStatus = `hostname: E2E
version : 2638 secure (secure mode enabled, connected to Steam3)
map     : Procedural Map
players : 2 (5 max) (0 queued) (0 joining)

id                name        ping connected addr            owner violation kicks entityId
76561198000000007 "Jonas"     64   120.5s    10.0.0.7:28015        0.0       0     1001
76561198000000012 "Mira Holt" 38   3600.1s   10.0.0.12:28015       0.0       0     1002
`

// rustAnswer answers a command of the Rust-like server.
func rustAnswer(cmd string) string {
	if cmd == "status" {
		return rustStatus
	}
	if id, ok := strings.CutPrefix(cmd, "kick "); ok {
		return "Kicked: " + id
	}
	return ""
}
