// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"mime"
	"strings"
	"testing"
	"time"
)

// NFR-007: a subject beyond ASCII is encoded after RFC 2047 and reads the
// same again; the header stays ASCII.
func TestNFR007Subject(t *testing.T) {
	want := "Bestätigen Sie Ihre Adresse – Megerősítés, ještě jednou: žluťoučký kůň úpěl"
	header, _, _ := strings.Cut(string(message("a@example.org", "b@example.org", want, "x", time.Unix(0, 0))), "\r\n\r\n")
	if strings.ContainsFunc(header, func(r rune) bool { return r > 126 }) {
		t.Errorf("header beyond ASCII: %q", header)
	}
	_, line, _ := strings.Cut(header, "\r\nSubject: ")
	line, _, _ = strings.Cut(line, "\r\n")
	if got, err := new(mime.WordDecoder).DecodeHeader(line); err != nil || got != want {
		t.Errorf("subject = %q, %v", got, err)
	}
}
