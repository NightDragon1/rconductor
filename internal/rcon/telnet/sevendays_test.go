// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package telnet

import (
	"context"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// sevenDays reads and writes like a server of 7 Days to Die V 3.5.0: of
// what arrived it takes 64 bytes at a time and looks for more only when
// something new arrives. Zero bytes surround the texts of the sign-in, and
// one record of its log can be several lines, of which only the last ends
// with CR LF.
type sevenDays struct {
	password string
	mu       sync.Mutex
	lines    []string
}

const sevenDaysRead = 64

func (s *sevenDays) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	var mu sync.Mutex
	var arrived []byte
	news := make(chan struct{}, 1)
	go func() {
		defer close(news)
		buf := make([]byte, 4096)
		for {
			n, err := c.Read(buf)
			if err != nil {
				return
			}
			mu.Lock()
			arrived = append(arrived, buf[:n]...)
			mu.Unlock()
			select {
			case news <- struct{}{}:
			default:
			}
		}
	}()
	_, _ = io.WriteString(c, "Please enter password:\r\n\x00\x00")
	line, signedIn := "", false
	for range news {
		mu.Lock()
		n := min(len(arrived), sevenDaysRead)
		line += string(arrived[:n])
		arrived = arrived[n:]
		mu.Unlock()
		for {
			l, rest, ok := strings.Cut(line, "\r\n")
			if !ok {
				break
			}
			line = rest
			if !signedIn {
				if signedIn = l == s.password; !signedIn {
					_, _ = io.WriteString(c, "Password incorrect, please enter password:\r\n")
					continue
				}
				_, _ = io.WriteString(c, "\x00\x00Logon successful.\r\n\r\n\r\n\r\n*** Connected with 7DTD server.\r\n*** Server version: V 3.5.0 (b16) Compatibility Version: V 3.5.0\r\n\r\nPress 'help' to get a list of all commands. Press 'exit' to end session.\r\n\r\n")
				continue
			}
			s.answer(c, l)
		}
	}
}

func (s *sevenDays) answer(c net.Conn, line string) {
	if line == "" {
		return
	}
	const log = "2026-12-30T20:09:34 73.154 "
	if strings.HasPrefix(line, "rcd-") {
		_, _ = io.WriteString(c, "*** ERROR: unknown command '"+line+"'\r\n")
		return
	}
	s.mu.Lock()
	s.lines = append(s.lines, line)
	s.mu.Unlock()
	_, _ = io.WriteString(c, log+"INF Executing command '"+line+"' by Telnet from 192.0.2.7:47646\r\n")
	switch {
	case line == "ban remove nobody":
		_, _ = io.WriteString(c, log+"ERR Missing separator '_' in string: nobody\nFrom: UnityEngine.StackTraceUtility:ExtractStackTrace ()\n"+
			"PlatformUserIdentifierAbs:FromCombinedString (string,bool)\nSdtdConsole:Update ()\n\r\n\"nobody\" is not a valid user id.\r\n")
	case strings.HasPrefix(line, "ban add Steam_76561198000000001 "):
		_, _ = io.WriteString(c, "Steam_76561198000000001 banned until 2026-12-30 21:09:19, reason: a reason.\r\n")
	case strings.HasPrefix(line, "say "):
		_, _ = io.WriteString(c, log+"INF Chat (from '-non-player-', entity id '-1', to 'Global'): x\r\n")
	case line == "saveworld":
		_, _ = io.WriteString(c, log+"INF Saving 0 of chunks took 21ms\r\n"+log+"INF [DECO] written 75740, in 39ms\r\nWorld saved\r\n")
	}
}

// TestPROT005SevenDays: a line of more than 64 bytes, and one with the
// marker behind it, gets its answer at once, also with a long password; no
// line of a log record is in an answer.
func TestPROT005SevenDays(t *testing.T) {
	for _, password := range []string{"Mk-secret", "Mk-" + strings.Repeat("p", 200)} {
		synctest.Test(t, func(t *testing.T) {
			s := &sevenDays{password: password}
			a := Adapter{dial: func(context.Context, string, string) (net.Conn, error) {
				client, server := net.Pipe()
				go s.serve(server)
				return client, nil
			}}
			c, err := a.DialEndpoint(t.Context(), rcon.Endpoint{Addr: "192.0.2.1:8081", Secret: logging.Secret(password), LogPattern: logPattern})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close(); synctest.Wait() }()
			long := "say \"" + strings.Repeat("y", 990) + "\""
			commands := []string{}
			for _, tc := range []struct{ command, want string }{
				{`ban add Steam_76561198000000001 1 hours "a reason"`, "Steam_76561198000000001 banned until 2026-12-30 21:09:19, reason: a reason."},
				{long, ""},
				{"ban remove nobody", `"nobody" is not a valid user id.`},
				{"saveworld", "World saved"},
			} {
				ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
				got, err := c.Execute(ctx, tc.command)
				cancel()
				if err != nil || got != tc.want {
					t.Fatalf("%.60s = %q, %v, want %q", tc.command, got, err, tc.want)
				}
				commands = append(commands, tc.command)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if !slices.Equal(s.lines, commands) {
				t.Errorf("the server ran %.200q", s.lines)
			}
		})
	}
}
