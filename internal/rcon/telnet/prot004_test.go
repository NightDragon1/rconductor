// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package telnet

import (
	"bufio"
	"io"
	"net"
	"regexp"
	"testing"
)

// TestPROT004Telnet: sign-in and one command with the texts of 7 Days to
// Die as gorcon/telnet and the bots for the game know them; the answer ends
// at the error line that names the unknown command behind it.
func TestPROT004Telnet(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		r := bufio.NewReader(c)
		_, _ = io.WriteString(c, "Please enter password:\r\n")
		if p, _ := r.ReadString('\n'); p != "Mk-pw\r\n" {
			t.Errorf("password line %q", p)
		}
		_, _ = io.WriteString(c, "Logon successful.\r\n\r\nPress 'help' to get a list of all commands. Press 'exit' to end session.\r\n")
		unknown := regexp.MustCompile(`^rcd-[0-9a-f]{16}\r\n$`)
		for {
			l, err := r.ReadString('\n')
			switch {
			case err != nil:
				return
			case l == "listplayers\r\n":
				_, _ = io.WriteString(c, "Total of 0 in the game\r\n")
			case unknown.MatchString(l):
				_, _ = io.WriteString(c, "*** ERROR: unknown command '"+l[:20]+"'\r\n")
			default:
				t.Errorf("the server got %q", l)
			}
		}
	}()
	c, err := Adapter{}.Dial(t.Context(), ln.Addr().String(), "Mk-pw")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got, err := c.Execute(t.Context(), "listplayers"); err != nil || got != "Total of 0 in the game" {
		t.Errorf("listplayers = %q, %v", got, err)
	}
}
