// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package profiles

// Effective merges the profiles of a server, top first, into the rules
// that hold for it (SRV-008, D-074): for each field the topmost profile
// that sets it wins, a field no profile sets keeps its default (also the
// Source RCON end marker, so a specific profile keeps that of its game);
// wrappers and masking patterns are the union of all profiles, no profile
// lifts one. Protocol, dialect
// and default port come from the top profile; all profiles of a server
// have the same protocol and dialect. The catalog is merged by
// MergeCatalogs. An empty list gives nil.
func Effective(list []*Profile) *Profile {
	if len(list) == 0 {
		return nil
	}
	top := list[0]
	out := &Profile{
		Schema: top.Schema, ID: top.ID, Name: top.Name, Kind: top.Kind, Match: top.Match,
		Protocol: top.Protocol, HTTPAPI: top.HTTPAPI,
	}
	// owner is the topmost profile that sets f, nil if none does.
	owner := func(f string) *Profile {
		for _, p := range list {
			if p != nil && p.setsField(f) {
				return p
			}
		}
		return nil
	}
	if p := owner(FieldCaseSensitive); p != nil {
		out.Syntax.CaseSensitive = p.Syntax.CaseSensitive
	}
	if p := owner(FieldStripPrefix); p != nil {
		out.Syntax.StripPrefix = p.Syntax.StripPrefix
	}
	if p := owner(FieldMaxLength); p != nil {
		out.Syntax.MaxLength = p.Syntax.MaxLength
	}
	if p := owner(FieldPlayerPattern); p != nil {
		out.Syntax.PlayerPattern = p.Syntax.PlayerPattern
	}
	if p := owner(FieldGamePorts); p != nil {
		out.Ports.Game = append([]GamePort(nil), p.Ports.Game...)
	}
	if p := owner(FieldSteamConnect); p != nil {
		out.Ports.SteamConnect = p.Ports.SteamConnect
	}
	if p := owner(FieldPlayers); p != nil {
		out.Players = p.Players
	}
	if p := owner(FieldStop); p != nil {
		out.Stop = p.Stop
	}
	if p := owner(FieldVersion); p != nil {
		out.Version = p.Version
	}
	if p := owner(FieldFormatting); p != nil {
		out.Formatting = p.Formatting
	}
	if p := owner(FieldEndMarker); p != nil {
		out.SourceRCON = p.SourceRCON
	}
	if p := owner(FieldLogPattern); p != nil {
		out.Telnet = p.Telnet
	}
	if p := owner(FieldMessageCommand); p != nil {
		out.MessageCommand = p.MessageCommand
	}
	// Separators, like wrappers, hold from every profile; no profile lifts
	// one (D-076).
	sepSeen := map[string]bool{}
	for _, p := range list {
		if p == nil {
			continue
		}
		for _, sep := range p.Syntax.Separators {
			if sep != "" && !sepSeen[sep] {
				sepSeen[sep] = true
				out.Syntax.Separators = append(out.Syntax.Separators, sep)
			}
		}
	}
	// Masking patterns hold from every profile too (D-088 b).
	maskSeen := map[string]bool{}
	for _, p := range list {
		if p == nil {
			continue
		}
		for _, m := range p.LogMasks {
			if !maskSeen[m] {
				maskSeen[m] = true
				out.LogMasks = append(out.LogMasks, m)
			}
		}
	}
	seen := map[string]bool{}
	for _, p := range list {
		if p == nil {
			continue
		}
		for _, w := range p.Syntax.Wrappers {
			if n := NormalizePath(w); n != "" && !seen[n] {
				seen[n] = true
				out.Syntax.Wrappers = append(out.Syntax.Wrappers, w)
			}
		}
	}
	out.Status = top.Status
	out.defaults()
	out.Set = []string{}
	return out
}

// setsField is Sets; for a profile stored before the fields were
// recorded it judges by the values (legacySets).
func (p *Profile) setsField(f string) bool {
	if p.Set == nil {
		return p.legacySets(f)
	}
	return p.Sets(f)
}

// legacySets judges a profile stored before the fields were recorded by
// its values: a value that is not the default counts as set, so such rules
// never win a field with a default over a lower profile.
func (p *Profile) legacySets(f string) bool {
	switch f {
	case FieldCaseSensitive:
		return p.Syntax.CaseSensitive != nil && *p.Syntax.CaseSensitive
	case FieldStripPrefix:
		return p.Syntax.StripPrefix != nil && *p.Syntax.StripPrefix != "/"
	case FieldMaxLength:
		return p.Syntax.MaxLength != 0 && p.Syntax.MaxLength != DefaultMaxLength
	case FieldPlayerPattern:
		return p.Syntax.PlayerPattern != ""
	case FieldSeparators:
		return len(p.Syntax.Separators) > 0
	case FieldGamePorts:
		return len(p.Ports.Game) > 0
	case FieldSteamConnect:
		return p.Ports.SteamConnect
	case FieldPlayers:
		return p.Players != nil
	case FieldStop:
		return p.Stop != nil
	case FieldVersion:
		return p.Version != nil
	case FieldFormatting:
		return p.Formatting != ""
	case FieldEndMarker:
		return p.SourceRCON != nil && p.SourceRCON.EndMarker != ""
	case FieldLogPattern:
		return p.Telnet != nil && p.Telnet.LogPattern != ""
	case FieldMessageCommand:
		return p.MessageCommand != nil
	}
	return false
}

// MergeCatalogs is the catalog of a server: the union of the catalogs of
// its profiles, top first; with the same path the upper profile's entry
// wins (D-074).
func MergeCatalogs(catalogs [][]Command) []Command {
	var out []Command
	seen := map[string]bool{}
	for _, cat := range catalogs {
		for _, c := range cat {
			path := NormalizePath(c.Path)
			if seen[path] {
				continue
			}
			seen[path] = true
			out = append(out, c)
		}
	}
	return out
}
