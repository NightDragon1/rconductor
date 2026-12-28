// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"context"
	"maps"
	"mime"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/users"
)

// NFR-007: the date of a mail follows the table of the design, for all
// languages; web/src/lib/datetime.test.ts holds the interface against the
// same table.
func TestNFR007MailDates(t *testing.T) {
	at := time.Date(2027, 9, 11, 15, 4, 0, 0, time.UTC)
	for _, c := range []struct{ language, date, months string }{
		{"en", "11 Sep 2027, 15:04", "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"},
		{"de", "11. Sept. 2027, 15:04", "Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez."},
		{"pl", "11 wrz 2027, 15:04", "sty lut mar kwi maj cze lip sie wrz paź lis gru"},
		{"cs", "11. 9. 2027, 15:04", "1. 2. 3. 4. 5. 6. 7. 8. 9. 10. 11. 12."},
		{"sk", "11. 9. 2027, 15:04", "1. 2. 3. 4. 5. 6. 7. 8. 9. 10. 11. 12."},
		{"hu", "2027. szept. 11., 15:04", "jan. febr. márc. ápr. máj. jún. júl. aug. szept. okt. nov. dec."},
		{"fr", "11 sept. 2027, 15:04", "janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc."},
		{"it", "11 set 2027, 15:04", "gen feb mar apr mag giu lug ago set ott nov dic"},
		{"es", "11 sept 2027, 15:04", "ene feb mar abr may jun jul ago sept oct nov dic"},
		{"xx", "11 Sep 2027, 15:04", "Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec"},
	} {
		if got := dateTime(at, c.language); got != c.date {
			t.Errorf("%s: %q, want %q", c.language, got, c.date)
		}
		for i, month := range strings.Fields(c.months) {
			got := dateTime(time.Date(2027, time.Month(i+1), 20, 9, 5, 0, 0, time.UTC), c.language)
			if !strings.Contains(got, " "+month+" ") || !strings.HasSuffix(got, ", 09:05") {
				t.Errorf("%s, month %d: %q, want %q", c.language, i+1, got, month)
			}
		}
	}
}

var placeholder = regexp.MustCompile(`\{\{.*?\}\}`)

// problems lists what a language file has other than the English one.
func problems(english, other map[string]mailText) []string {
	var out []string
	if a, b := slices.Sorted(maps.Keys(english)), slices.Sorted(maps.Keys(other)); !slices.Equal(a, b) {
		out = append(out, "keys "+strings.Join(b, " "))
	}
	for kind, e := range english {
		o := other[kind]
		if o.Subject == "" || strings.ContainsAny(o.Subject, "\r\n") {
			out = append(out, kind+": subject")
		}
		sorted := func(s string) []string { return slices.Sorted(slices.Values(placeholder.FindAllString(s, -1))) }
		if o.Body == "" || !slices.Equal(sorted(e.Subject+e.Body), sorted(o.Subject+o.Body)) {
			out = append(out, kind+": placeholders")
		}
	}
	return out
}

// NFR-023: every language file has the mails and placeholders of the
// English one, for a language of the panel.
func TestNFR023MailTexts(t *testing.T) {
	for _, kind := range []string{"test", "recovery", "deletion", "email_confirm"} {
		if texts["en"][kind].Subject == "" {
			t.Errorf("no English mail %q", kind)
		}
	}
	for language, other := range texts {
		if !slices.Contains(users.Languages, language) {
			t.Errorf("%s.json is no language of the panel", language)
		}
		for _, p := range problems(texts["en"], other) {
			t.Errorf("%s.json: %s", language, p)
		}
	}
	// The check itself finds a missing mail, placeholder and subject.
	for name, change := range map[string]func(map[string]mailText){
		"mail":        func(m map[string]mailText) { delete(m, "test") },
		"placeholder": func(m map[string]mailText) { m["recovery"] = mailText{"x", "no link"} },
		"subject":     func(m map[string]mailText) { m["test"] = mailText{"", "x"} },
	} {
		broken := maps.Clone(texts["en"])
		change(broken)
		if len(problems(texts["en"], broken)) == 0 {
			t.Errorf("a missing %s was not found", name)
		}
	}
}

// NFR-007: every mail goes out in the language of its recipient, English
// without one, and an unknown one falls back to English.
func TestNFR007MailLanguage(t *testing.T) {
	f := newFixture(t)
	german := map[string]mailText{}
	for kind, e := range texts["en"] {
		german[kind] = mailText{"DE " + e.Subject, "DE " + e.Body}
	}
	// The real files of both languages stay out of this test.
	real := maps.Clone(texts)
	texts["de"] = german
	delete(texts, "hu")
	t.Cleanup(func() { texts = real })
	ctx := context.Background()
	srv := startSMTP(t, f.cert, func(s *fakeSMTP) { s.starttls = true })
	f.set(t, srv, EncryptionSTARTTLS, true)
	var subject, body string
	id := f.admin.Actor.ID
	at := time.Date(2027, 9, 11, 15, 4, 0, 0, time.UTC)
	for _, c := range []struct{ language, prefix, date string }{
		{"", "", "11 Sep 2027, 15:04"},
		{"de", "DE ", "11. Sept. 2027, 15:04"},
		{"hu", "", "11 Sep 2027, 15:04"}, // no file in this test
	} {
		if c.language != "" {
			if _, err := f.svc.st.DB.ExecContext(ctx, `UPDATE users SET language = ? WHERE id = ?`, c.language, id); err != nil {
				t.Fatal(err)
			}
		}
		f.svc.UseSink(func(_, s, b string) { subject, body = s, b })
		f.svc.SendRecovery(ctx, id, "a@example.org", "https://panel/recover#t")
		if !strings.HasPrefix(subject, c.prefix+"RCONductor: reset") || !strings.HasPrefix(body, c.prefix+"Someone") || !strings.Contains(body, "\r\n\r\nhttps://panel/recover#t\r\n") {
			t.Errorf("%q recovery: %q %q", c.language, subject, body)
		}
		f.svc.SendDeletionNotice(ctx, id, "a@example.org", at)
		if !strings.HasPrefix(subject, c.prefix+"RCONductor: your") || !strings.Contains(body, "deleted on "+c.date+" UTC unless") {
			t.Errorf("%q deletion: %q %q", c.language, subject, body)
		}
		f.svc.SendEmailConfirm(ctx, id, "a@example.org", "kiwi", "https://panel/confirm-email#t", at.In(time.FixedZone("CET", 3600)))
		if !strings.HasPrefix(subject, c.prefix+"Confirm") || !strings.Contains(body, "until "+strings.Replace(c.date, "15:04", "16:04", 1)+" (CET) and") {
			t.Errorf("%q confirmation: %q %q", c.language, subject, body)
		}
		// The test mail is in the language of the admin who sends it.
		f.svc.UseSink(nil)
		if res, err := f.svc.Test(ctx, f.admin, "a@example.org"); err != nil || !res.OK {
			t.Fatalf("test mail = %+v, %v", res, err)
		}
		_, msgs, _ := srv.seen()
		if last := msgs[len(msgs)-1]; !strings.Contains(last, "Subject: "+c.prefix+"RCONductor test mail\r\n") || !strings.Contains(last, "\r\n\r\n"+c.prefix+"This is") {
			t.Errorf("%q test mail: %q", c.language, last)
		}
	}
}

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
