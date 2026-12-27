// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package mail

import (
	"context"
	"embed"
	"encoding/json"
	"log/slog"
	"path"
	"strings"
)

// Every mail is fixed but for its placeholders (NFR-017, D-215). Each
// language has a file with the subject and body of every mail (NFR-007).
//
//go:embed texts/*.json
var textFiles embed.FS

// defaultLanguage is that of a user without one, and the fallback for a
// language without a file (D-326).
const defaultLanguage = "en"

// The mails of the panel, by their key in the language files.
const (
	mailTest         = "test"
	mailRecovery     = "recovery"
	mailDeletion     = "deletion"
	mailEmailConfirm = "email_confirm"
)

type mailText struct{ Subject, Body string }

var texts = loadTexts()

func loadTexts() map[string]map[string]mailText {
	out := map[string]map[string]mailText{}
	files, err := textFiles.ReadDir("texts")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		raw, err := textFiles.ReadFile(path.Join("texts", f.Name()))
		if err != nil {
			panic(err)
		}
		var t map[string]mailText
		if err := json.Unmarshal(raw, &t); err != nil {
			panic(f.Name() + ": " + err.Error())
		}
		out[strings.TrimSuffix(f.Name(), ".json")] = t
	}
	return out
}

// render is a mail in a language with a file; values are pairs of placeholder and
// value, a placeholder in a value stays as it is.
func render(language, kind string, values ...string) (subject, body string) {
	t := texts[language][kind]
	pairs := []string{"\n", "\r\n"}
	for i := 0; i+1 < len(values); i += 2 {
		pairs = append(pairs, "{{"+values[i]+"}}", values[i+1])
	}
	return t.Subject, strings.NewReplacer(pairs...).Replace(t.Body)
}

// languageOf is the language of the mails to a user, one with a file.
func (s *Service) languageOf(ctx context.Context, userID string) string {
	l, err := s.st.Queries.GetUserLanguage(ctx, userID)
	if err != nil {
		s.log.Error("language of a mail not read, using English", slog.String("user_id", userID), slog.Any("err", err))
	}
	if _, ok := texts[l.String]; !ok {
		return defaultLanguage
	}
	return l.String
}
