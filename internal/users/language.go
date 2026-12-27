// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"fmt"
	"slices"
)

// Languages are the languages of the interface and of mails (NFR-007).
var Languages = []string{"en", "de", "pl", "cs", "sk", "hu", "fr", "it", "es"}

func validLanguage(l string) error {
	if !slices.Contains(Languages, l) {
		return &InvalidError{Code: "user.language", Detail: "unknown language"}
	}
	return nil
}

// Language is the language of a user, empty until he has one.
func (s *Service) Language(ctx context.Context, id string) (string, error) {
	l, err := s.st.Queries.GetUserLanguage(ctx, id)
	if err != nil {
		return "", fmt.Errorf("load language: %w", err)
	}
	return l.String, nil
}
