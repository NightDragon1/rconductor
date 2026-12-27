// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"fmt"
	"strings"
	"time"
)

// datePattern is the date of a language: the names of the months, or
// their numbers, and the order of day (%[1]d), month (%[2]s) and year
// (%[3]d).
type datePattern struct{ months, format string }

// Patterns and month abbreviations after CLDR 48, the same table as in
// web/src/lib/datetime.ts (NFR-007).
var datePatterns = map[string]datePattern{
	"en": {"Jan Feb Mar Apr May Jun Jul Aug Sep Oct Nov Dec", "%[1]d %[2]s %[3]d"},
	"de": {"Jan. Feb. März Apr. Mai Juni Juli Aug. Sept. Okt. Nov. Dez.", "%[1]d. %[2]s %[3]d"},
	"pl": {"sty lut mar kwi maj cze lip sie wrz paź lis gru", "%[1]d %[2]s %[3]d"},
	"cs": {"1 2 3 4 5 6 7 8 9 10 11 12", "%[1]d. %[2]s. %[3]d"},
	"sk": {"1 2 3 4 5 6 7 8 9 10 11 12", "%[1]d. %[2]s. %[3]d"},
	"hu": {"jan. febr. márc. ápr. máj. jún. júl. aug. szept. okt. nov. dec.", "%[3]d. %[2]s %[1]d."},
	"fr": {"janv. févr. mars avr. mai juin juil. août sept. oct. nov. déc.", "%[1]d %[2]s %[3]d"},
	"it": {"gen feb mar apr mag giu lug ago set ott nov dic", "%[1]d %[2]s %[3]d"},
	"es": {"ene feb mar abr may jun jul ago sept oct nov dic", "%[1]d %[2]s %[3]d"},
}

// dateTime is t in its time zone in the given language, English for an
// unknown one: "15 Dec 2026, 19:25".
func dateTime(t time.Time, language string) string {
	p, ok := datePatterns[language]
	if !ok {
		p = datePatterns[defaultLanguage]
	}
	month := strings.Fields(p.months)[t.Month()-1]
	return fmt.Sprintf(p.format, t.Day(), month, t.Year()) + t.Format(", 15:04")
}
