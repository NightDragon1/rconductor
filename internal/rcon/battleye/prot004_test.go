// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package battleye

import (
	"encoding/binary"
	"hash/crc32"
	"net"
	"testing"
)

// TestPROT004BattlEye: sign-in and one command, byte by byte as the
// published specification has them.
func TestPROT004BattlEye(t *testing.T) {
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(t.Context(), "udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()
	packet := func(payload string) string {
		sum := binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE([]byte("\xff"+payload)))
		return "BE" + string(sum) + "\xff" + payload
	}
	go func() {
		answers := map[string]string{
			packet("\x00Mk-pw"):       "\x00\x01",
			packet("\x01\x00players"): "\x01\x00Players on server:",
		}
		buf := make([]byte, 1500)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if a := answers[string(buf[:n])]; a != "" {
				_, _ = pc.WriteTo([]byte(packet(a)), addr)
			}
		}
	}()
	c, err := Adapter{}.Dial(t.Context(), pc.LocalAddr().String(), "Mk-pw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got, err := c.Execute(t.Context(), "players"); err != nil || got != "Players on server:" {
		t.Errorf("players = %q, %v", got, err)
	}
}
