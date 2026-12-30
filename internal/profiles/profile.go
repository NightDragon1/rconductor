// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package profiles reads and checks game profiles (Design 7, CAT-001,
// CAT-005). A profile describes protocol, ports, command syntax, patterns
// and the command catalog of one game; the catalog is orientation only and
// allows or forbids nothing (CAT-002).
package profiles

import (
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"

	"github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/parser"
	"github.com/goccy/go-yaml/token"

	"github.com/NightDragon1/rconductor/internal/pattern"
	"github.com/NightDragon1/rconductor/internal/rcon/battleye"
	"github.com/NightDragon1/rconductor/internal/rcon/httpapi"
	"github.com/NightDragon1/rconductor/internal/rcon/source"
	"github.com/NightDragon1/rconductor/internal/rcon/telnet"
	"github.com/NightDragon1/rconductor/internal/rcon/webrcon"
)

// SchemaVersion is the profile schema this release reads.
const SchemaVersion = 1

// Limits of a profile file and its fields.
const (
	MaxFileSize      = 256 << 10
	maxNameLen       = 64
	maxCatalog       = 500
	maxParams        = 8
	maxPathLen       = 256
	maxDescription   = 256
	maxVersionLen    = 64
	maxSources       = 20
	maxSourceLen     = 512
	DefaultMaxLength = 1000
	maxMaxLength     = 10000
	// maxAliases and maxDepth are limits of the file format like its size:
	// a profile needs few aliases and little nesting, and a small file must
	// not keep the import busy.
	maxAliases = 100
	maxDepth   = 64
)

// Limits of the masking patterns of a profile (D-088 b). They bound the
// size of the RE2 programs; the time of a line also grows with its
// matches. Measured on hard 8 KiB lines: a pattern near MaxLogMaskInsts
// about 4 to 5 ms, a profile at MaxLogMaskProfileInst about 9 ms, the
// built-in list of internal/logmask (about 350 instructions) about 7 ms;
// but a pattern of 16 instructions whose short matches each start a search
// to the end of the line about 130 ms. The fitness function in tools/fitness
// times the shipped profiles on such lines.
const (
	MaxLogMasks           = 8
	MaxLogMaskLen         = 256
	MaxLogMaskInsts       = 128
	MaxLogMaskProfileInst = 256
)

// Protocols are the adapters of this release (PROT-001); others follow
// later.
var Protocols = []string{sourceRCON, httpapi.Protocol, webrcon.Protocol, battleye.Protocol, telnet.Protocol}

// Unencrypted reports whether the connection of a protocol is not encrypted,
// so that the password can be read on the network (D-415): all but the
// HTTPS APIs. api is the http_api block of the profile, if any.
func Unencrypted(protocol string, api *HTTPAPI) bool {
	return protocol != httpapi.Protocol || api != nil && httpapi.Unencrypted(api.Dialect)
}

// ServerMessages reports whether a protocol brings messages the game server
// sends unasked (PROT-004, D-390).
func ServerMessages(protocol string) bool {
	return protocol == webrcon.Protocol || protocol == battleye.Protocol
}

// sourceRCON is the protocol name of the Source RCON adapter.
const sourceRCON = "source-rcon"

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Kinds of a profile (CAT-007): generic for a game as such, specific for
// a modpack or plugin that ranks above it. A profile without kind is
// generic; profiles inherit nothing from each other.
const (
	KindGeneric  = "generic"
	KindSpecific = "specific"
)

// KindOf is the kind of a profile, generic if none is set; for profiles
// stored before the field existed too.
func KindOf(p *Profile) string {
	if p == nil || p.Kind == "" {
		return KindGeneric
	}
	return p.Kind
}

// Profile is a checked game profile.
type Profile struct {
	Schema     int         `yaml:"schema" json:"-"`
	ID         string      `yaml:"id" json:"-"`
	Name       string      `yaml:"name" json:"-"`
	Kind       string      `yaml:"kind" json:"kind,omitempty"`
	Match      Match       `yaml:"match" json:"match"`
	Protocol   Protocol    `yaml:"protocol" json:"-"`
	HTTPAPI    *HTTPAPI    `yaml:"http_api" json:"http_api,omitempty"`
	SourceRCON *SourceRCON `yaml:"source_rcon" json:"source_rcon,omitempty"`
	Telnet     *Telnet     `yaml:"telnet" json:"telnet,omitempty"`
	Ports      Ports       `yaml:"ports" json:"ports"`
	Syntax     Syntax      `yaml:"syntax" json:"syntax"`
	Players    *Players    `yaml:"players" json:"players,omitempty"`
	Stop       *Stop       `yaml:"stop" json:"stop,omitempty"`
	Version    *Version    `yaml:"version" json:"version,omitempty"`
	Formatting string      `yaml:"formatting" json:"formatting,omitempty"`
	// MessageCommand names the command whose text goes to the players with
	// the sender and the prefix of the server group (CMD-020, D-081).
	MessageCommand *MessageCommand `yaml:"message_command" json:"message_command,omitempty"`
	// LogMasks are RE2 patterns of secrets in the container log of the
	// game (UI-022, D-088 b); group 1 and any group 2 stay, the rest of a
	// match is masked. They hold from every profile of a server.
	LogMasks []string  `yaml:"log_masks" json:"log_masks,omitempty"`
	Catalog  []Command `yaml:"catalog" json:"-"`
	// ResearchedVersion, Sources and Status describe where the profile
	// comes from (D-072): the game version the commands were researched
	// for, the sources, and whether a run with a real server confirmed it.
	ResearchedVersion string   `yaml:"researched_version" json:"-"`
	Sources           []string `yaml:"sources" json:"-"`
	Status            string   `yaml:"status" json:"-"`
	// Set lists the fields the file sets itself, before the defaults are
	// filled in (D-074): with several profiles on a server the topmost
	// profile that sets a field wins.
	// Stored always, also empty: a missing list marks rules stored before
	// the fields were recorded.
	Set []string `yaml:"-" json:"set"`
}

// Fields a profile can set; Effective merges them one by one (D-074).
const (
	FieldCaseSensitive  = "syntax.case_sensitive"
	FieldStripPrefix    = "syntax.strip_prefix"
	FieldMaxLength      = "syntax.max_length"
	FieldPlayerPattern  = "syntax.player_pattern"
	FieldSeparators     = "syntax.separators"
	FieldGamePorts      = "ports.game"
	FieldSteamConnect   = "ports.steam_connect"
	FieldPlayers        = "players"
	FieldStop           = "stop"
	FieldVersion        = "version"
	FieldFormatting     = "formatting"
	FieldEndMarker      = "source_rcon.end_marker"
	FieldMessageCommand = "message_command"
	FieldLogPattern     = "telnet.log_pattern"
)

// mergedFields are the fields Effective merges one by one (D-074); each is
// also its YAML path.
var mergedFields = []string{
	FieldCaseSensitive, FieldStripPrefix, FieldMaxLength, FieldPlayerPattern, FieldSeparators,
	FieldGamePorts, FieldSteamConnect, FieldPlayers, FieldStop, FieldVersion, FieldFormatting,
	FieldEndMarker, FieldMessageCommand, FieldLogPattern,
}

// setFields lists the fields the file writes itself, by the keys in the
// YAML, so false, 0, "" and [] count as set (D-074).
func setFields(file *ast.File) []string {
	present := presentKeys(file)
	out := []string{}
	for _, f := range mergedFields {
		if present[f] {
			out = append(out, f)
		}
	}
	return out
}

// Sets reports whether the profile sets field itself.
func (p *Profile) Sets(field string) bool { return slices.Contains(p.Set, field) }

// Statuses of a profile (D-072): tested after a run with a real server,
// untested otherwise; a profile without status is untested.
const (
	StatusTested   = "tested"
	StatusUntested = "untested"
)

// Match preselects the profile for container images.
type Match struct {
	Images []string `yaml:"images" json:"images,omitempty"`
}

// HTTPAPI chooses the dialect of a game with an HTTPS API (PROT-003,
// D-071); the dialects are in the code, a profile describes no requests.
type HTTPAPI struct {
	Dialect string `yaml:"dialect" json:"dialect"`
}

// SourceRCON chooses how the end of a Source RCON response is found
// (PROT-001): empty_response, the default, none for servers that refuse the
// empty marker packet and answer every command in one packet, or
// empty_command for servers that answer an empty command instead (PROT-005).
type SourceRCON struct {
	EndMarker string `yaml:"end_marker" json:"end_marker"`
}

// Telnet tells the lines of the server log from the answers, which come on
// the same connection (PROT-004): lines that fit LogPattern (RE2) are left
// out of an answer.
type Telnet struct {
	LogPattern string `yaml:"log_pattern" json:"log_pattern"`
}

// Protocol names the adapter and its default port.
type Protocol struct {
	Type        string `yaml:"type"`
	DefaultPort int    `yaml:"default_port"`
}

// Ports lists the game ports (SRV-005); SteamConnect offers a
// steam://connect link to a published game port (UI-005, 1.1).
type Ports struct {
	Game         []GamePort `yaml:"game" json:"game"`
	SteamConnect bool       `yaml:"steam_connect" json:"steam_connect,omitempty"`
}

// GamePort is one game port.
type GamePort struct {
	Port  int    `yaml:"port" json:"port"`
	Proto string `yaml:"proto" json:"proto"`
	Name  string `yaml:"name" json:"name"`
}

// Syntax are the command rules of the game (CAT-005). Missing values get
// the defaults: case-insensitive, leading "/" removed, 1000 characters.
type Syntax struct {
	CaseSensitive *bool    `yaml:"case_sensitive" json:"case_sensitive"`
	StripPrefix   *string  `yaml:"strip_prefix" json:"strip_prefix"`
	MaxLength     int      `yaml:"max_length" json:"max_length"`
	Wrappers      []string `yaml:"wrappers" json:"wrappers"`
	// PlayerPattern is an RE2 pattern a player parameter must match as a
	// whole, e.g. ^[A-Za-z0-9_]{1,16}$ (revision 2.4 candidate 19).
	PlayerPattern string `yaml:"player_pattern" json:"player_pattern,omitempty"`
	// Separators end one command and start another in the game's console,
	// e.g. ";" on Source engine servers. A list entry could not see what
	// follows one, so they are refused for moderators and supporters.
	Separators []string `yaml:"separators" json:"separators,omitempty"`
}

// Players tells how to read the player list. Without Mode the first line
// that fits Pattern holds all names, split at Separator. With PlayersLines
// each fitting line is one player (SRV-010): Pattern has the named group
// name and may have id and ping; EmptyPattern fits the answer of an empty
// server.
type Players struct {
	Command      string `yaml:"command" json:"command"`
	Mode         string `yaml:"mode" json:"mode,omitempty"`
	Pattern      string `yaml:"pattern" json:"pattern"`
	EmptyPattern string `yaml:"empty_pattern" json:"empty_pattern,omitempty"`
	Separator    string `yaml:"separator" json:"separator"`
	// Insert is what selecting a player puts into a command: InsertName, the
	// default, or InsertID (D-412).
	Insert string `yaml:"insert" json:"insert,omitempty"`
	// NoSpaces says that the game reads a name in a command up to its first
	// space: a name with one is shown, but nothing is put into a command.
	NoSpaces bool `yaml:"no_spaces" json:"no_spaces,omitempty"`
}

// PlayersLines is the value of players.mode for one player per line.
const PlayersLines = "lines"

// Values of players.insert.
const (
	InsertName = "name"
	InsertID   = "id"
)

// checkPlayers checks the players block (SRV-006, SRV-010, D-412).
func checkPlayers(pl *Players, bad func(format string, args ...any)) {
	if strings.TrimSpace(pl.Command) == "" || hasControl(pl.Command) || len(pl.Command) > maxPathLen {
		bad("players.command is required with players, printable, at most %d characters", maxPathLen)
	}
	if pl.Mode != "" && pl.Mode != PlayersLines {
		bad("players.mode must be %s or missing", PlayersLines)
	}
	if pl.Insert != "" && pl.Insert != InsertName && pl.Insert != InsertID {
		bad("players.insert must be %s or %s", InsertName, InsertID)
	}
	if pl.NoSpaces && pl.Insert == InsertID {
		bad("players.no_spaces is only for players.insert %s", InsertName)
	}
	if pl.EmptyPattern != "" {
		if pl.Mode != PlayersLines {
			bad("players.empty_pattern is only for players.mode %s", PlayersLines)
		}
		if _, err := pattern.Compile(pl.EmptyPattern, 0); err != nil {
			bad("players.empty_pattern: %v", err)
		}
	}
	if _, err := pattern.Compile(pl.Pattern, 1); err != nil {
		bad("players.pattern: %v", err)
		return
	}
	groups := regexp.MustCompile(pl.Pattern).SubexpNames() // compiled above
	if pl.Mode == PlayersLines && !slices.Contains(groups, "name") {
		bad("players.pattern needs the named group name with players.mode %s", PlayersLines)
	}
	if pl.Insert == InsertID && (pl.Mode != PlayersLines || !slices.Contains(groups, "id")) {
		bad("players.insert %s needs players.mode %s and the named group id in players.pattern", InsertID, PlayersLines)
	}
}

// Stop is the command for a restart without agent (AGT-009).
type Stop struct {
	Command string `yaml:"command" json:"command"`
}

// Version is the log pattern of the game version (AGT-006, 1.1).
type Version struct {
	Pattern string `yaml:"pattern" json:"pattern"`
}

// Command is a catalog entry (Design 7.3).
type Command struct {
	Path        string  `yaml:"path" json:"path"`
	Description string  `yaml:"description" json:"description"`
	Params      []Param `yaml:"params" json:"params"`
}

// Parameter types (D-041).
const (
	ParamPlayer = "player"
	ParamText   = "text"
	ParamChoice = "choice"
	ParamNumber = "number"
)

// Param is a parameter of a catalog command.
type Param struct {
	Name     string   `yaml:"name" json:"name"`
	Type     string   `yaml:"type" json:"type"`
	Optional bool     `yaml:"optional" json:"optional,omitempty"`
	Values   []string `yaml:"values" json:"values,omitempty"`
	Min      *int     `yaml:"min" json:"min,omitempty"`
	Max      *int     `yaml:"max" json:"max,omitempty"`
}

// Error lists all problems of a rejected profile.
type Error struct{ Problems []string }

func (e *Error) Error() string { return "invalid profile: " + strings.Join(e.Problems, "; ") }

// Parse reads and checks a profile file. Unknown fields are refused, so a
// typo never goes unnoticed; all problems are reported together.
func Parse(data []byte) (*Profile, error) {
	p, _, err := parse(data)
	return p, err
}

// parse is Parse that also returns the syntax tree, if the file has one, for
// the lines of profile check; the file is parsed once.
func parse(data []byte) (*Profile, *ast.File, error) {
	if len(data) > MaxFileSize {
		return nil, nil, &Error{Problems: []string{fmt.Sprintf("file larger than %d bytes", MaxFileSize)}}
	}
	if prob := checkShape(lexer.Tokenize(string(data))); prob != "" {
		return nil, nil, &Error{Problems: []string{prob}}
	}
	file, err := parser.ParseBytes(data, 0)
	if err != nil {
		return nil, nil, &Error{Problems: []string{yaml.FormatError(err, false, false)}}
	}
	if prob := checkAliases(file); prob != "" {
		return nil, file, &Error{Problems: []string{prob}}
	}
	if probs := checkNulls(file); len(probs) > 0 {
		return nil, file, &Error{Problems: probs}
	}
	if probs := checkKeys(file); len(probs) > 0 {
		return nil, file, &Error{Problems: probs}
	}
	var p Profile
	if len(file.Docs) > 0 && file.Docs[0].Body != nil {
		if err := yaml.NodeToValue(file.Docs[0].Body, &p, yaml.DisallowUnknownField()); err != nil {
			return nil, file, &Error{Problems: []string{yaml.FormatError(err, false, false)}}
		}
	}
	p.Set = setFields(file)
	if probs := p.check(); len(probs) > 0 {
		return nil, file, &Error{Problems: probs}
	}
	p.defaults()
	return &p, file, nil
}

// at is the position of a token as the YAML errors write it.
func at(tk *token.Token) string { return fmt.Sprintf("[%d:%d]", tk.Position.Line, tk.Position.Column) }

// checkShape refuses too many aliases and too deep nesting on the token
// stream, before anything is built from it. The depth counts
// open flow brackets and the indentation of block keys and list entries.
func checkShape(tokens token.Tokens) string {
	aliases, flow := 0, 0
	var indents []int
	for i, tk := range tokens {
		switch tk.Type {
		case token.AliasType:
			if aliases++; aliases > maxAliases {
				return fmt.Sprintf("%s more than %d aliases", at(tk), maxAliases)
			}
		case token.SequenceStartType, token.MappingStartType:
			flow++
		case token.SequenceEndType, token.MappingEndType:
			flow = max(flow-1, 0)
		}
		key := i+1 < len(tokens) && tokens[i+1].Type == token.MappingValueType
		if flow == 0 && (key || tk.Type == token.SequenceEntryType) {
			for len(indents) > 0 && indents[len(indents)-1] >= tk.Position.Column {
				indents = indents[:len(indents)-1]
			}
			indents = append(indents, tk.Position.Column)
		}
		if len(indents)+flow > maxDepth {
			return fmt.Sprintf("%s nesting deeper than %d levels", at(tk), maxDepth)
		}
	}
	return ""
}

// checkNulls refuses null values, also a key without a value: a field is
// either written with a value or left out; an empty value is written as
// [] or "" (D-074).
func checkNulls(file *ast.File) []string {
	var probs []string
	for _, doc := range file.Docs {
		if doc == nil || doc.Body == nil {
			continue
		}
		for _, n := range ast.Filter(ast.NullType, doc.Body) {
			probs = append(probs, fmt.Sprintf("%s null not allowed; write [] or \"\" for an empty value", at(n.GetToken())))
		}
	}
	return probs
}

// checkAliases refuses an alias inside an anchored value: anchors that
// repeat other anchors grow exponentially when decoded, even with few
// aliases.
func checkAliases(file *ast.File) string {
	for _, doc := range file.Docs {
		if doc == nil || doc.Body == nil {
			continue
		}
		for _, n := range ast.Filter(ast.AnchorType, doc.Body) {
			a, ok := n.(*ast.AnchorNode)
			if !ok || a.Value == nil {
				continue
			}
			if inner := ast.Filter(ast.AliasType, a.Value); len(inner) > 0 {
				return fmt.Sprintf("%s an anchored value must not contain aliases", at(inner[0].GetToken()))
			}
		}
	}
	return ""
}

// NormalizePath joins the tokens of a command path with single spaces.
func NormalizePath(path string) string { return strings.Join(strings.Fields(path), " ") }

func (p *Profile) defaults() {
	p.Kind = KindOf(p)
	if p.Status == "" {
		p.Status = StatusUntested
	}
	if p.Sources == nil {
		p.Sources = []string{}
	}
	if p.Syntax.CaseSensitive == nil {
		f := false
		p.Syntax.CaseSensitive = &f
	}
	if p.Syntax.StripPrefix == nil {
		s := "/"
		p.Syntax.StripPrefix = &s
	}
	if p.Syntax.MaxLength == 0 {
		p.Syntax.MaxLength = DefaultMaxLength
	}
	if p.Syntax.Wrappers == nil {
		p.Syntax.Wrappers = []string{}
	}
	if p.Ports.Game == nil {
		p.Ports.Game = []GamePort{}
	}
	for i := range p.Catalog {
		p.Catalog[i].Path = NormalizePath(p.Catalog[i].Path)
		if p.Catalog[i].Params == nil {
			p.Catalog[i].Params = []Param{}
		}
	}
}

func (p *Profile) check() []string {
	var probs []string
	bad := func(format string, args ...any) { probs = append(probs, fmt.Sprintf(format, args...)) }

	if p.Schema != SchemaVersion {
		bad("schema must be %d", SchemaVersion)
	}
	if !slugRE.MatchString(p.ID) || len(p.ID) > maxNameLen {
		bad("id is required: lower-case letters, digits and hyphens, at most %d characters", maxNameLen)
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > maxNameLen {
		bad("name is required, at most %d characters", maxNameLen)
	}
	if p.Kind != "" && p.Kind != KindGeneric && p.Kind != KindSpecific {
		bad("kind must be %s or %s", KindGeneric, KindSpecific)
	}
	if p.Status != "" && p.Status != StatusTested && p.Status != StatusUntested {
		bad("status must be %s or %s", StatusTested, StatusUntested)
	}
	if v := p.ResearchedVersion; len(v) > maxVersionLen || hasControl(v) {
		bad("researched_version must be at most %d printable characters", maxVersionLen)
	}
	if len(p.Sources) > maxSources {
		bad("at most %d sources", maxSources)
	}
	for i, src := range p.Sources {
		if strings.TrimSpace(src) == "" || len(src) > maxSourceLen || hasControl(src) {
			bad("sources[%d] must be 1 to %d printable characters", i, maxSourceLen)
		}
	}
	if !slices.Contains(Protocols, p.Protocol.Type) {
		bad("protocol.type must be one of %s", strings.Join(Protocols, ", "))
	}
	switch {
	case p.Protocol.Type == httpapi.Protocol && (p.HTTPAPI == nil || !httpapi.Known(p.HTTPAPI.Dialect)):
		bad("http_api.dialect must be one of %s", strings.Join(httpapi.Names(), ", "))
	case p.Protocol.Type != httpapi.Protocol && p.HTTPAPI != nil:
		bad("http_api is only for protocol.type %s", httpapi.Protocol)
	}
	switch {
	case p.SourceRCON == nil:
	case p.Protocol.Type != sourceRCON:
		bad("source_rcon is only for protocol.type %s", sourceRCON)
	case !source.KnownEndMarker(p.SourceRCON.EndMarker):
		bad("source_rcon.end_marker must be one of %s", strings.Join(source.EndMarkers(), ", "))
	}
	if p.Telnet != nil {
		if p.Protocol.Type != telnet.Protocol {
			bad("telnet is only for protocol.type %s", telnet.Protocol)
		}
		if _, err := pattern.Compile(p.Telnet.LogPattern, 0); err != nil {
			bad("telnet.log_pattern: %v", err)
		}
	}
	if p.Formatting != "" && !slices.Contains(Formattings, p.Formatting) {
		bad("formatting must be one of %s", strings.Join(Formattings, ", "))
	}
	if m := p.MessageCommand; m != nil {
		path := NormalizePath(m.Path)
		// One command word without format characters or a slash, stored as
		// the rights check normalizes it (CMD-020, SEC-006).
		odd := strings.ContainsFunc(m.Path, func(r rune) bool { return unicode.Is(unicode.Cf, r) || r == '/' })
		if path == "" || len(m.Path) > maxMessagePath || len(strings.Fields(path)) != 1 || hasControl(m.Path) || odd {
			bad("message_command.path must be one command word, at most %d characters", maxMessagePath)
		} else {
			m.Path = path
		}
		if !slices.Contains(Renders, m.Render) {
			bad("message_command.render must be one of %s", strings.Join(Renders, ", "))
		} else if want := renderProtocol[m.Render]; p.Protocol.Type != want {
			bad("message_command.render %s needs protocol.type %s", m.Render, want)
		}
	}
	probs = append(probs, checkLogMasks(p.LogMasks)...)
	if p.Protocol.DefaultPort < 1 || p.Protocol.DefaultPort > 65535 {
		bad("protocol.default_port is required, 1 to 65535")
	}
	for i, gp := range p.Ports.Game {
		if gp.Port < 1 || gp.Port > 65535 || (gp.Proto != "tcp" && gp.Proto != "udp") || strings.TrimSpace(gp.Name) == "" {
			bad("ports.game[%d]: port 1 to 65535, proto tcp or udp and a name", i)
		}
	}
	// 0 written in the file is no length; only a missing key takes the default (D-074).
	if m := p.Syntax.MaxLength; m < 0 || m > maxMaxLength || m == 0 && p.Sets(FieldMaxLength) {
		bad("syntax.max_length must be 1 to %d", maxMaxLength)
	}
	for i, w := range p.Syntax.Wrappers {
		if NormalizePath(w) == "" || strings.Contains(NormalizePath(w), " ") {
			bad("syntax.wrappers[%d] must be a single command name", i)
		}
	}
	if pp := p.Syntax.PlayerPattern; pp != "" {
		if _, err := regexp.Compile(pp); err != nil || len(pp) > 256 {
			bad("syntax.player_pattern must be an RE2 pattern of at most 256 characters")
		}
	}
	if p.Players != nil {
		checkPlayers(p.Players, bad)
	}
	if p.Stop != nil && (strings.TrimSpace(p.Stop.Command) == "" || hasControl(p.Stop.Command) || len(p.Stop.Command) > maxPathLen) {
		bad("stop.command is required with stop, printable, at most %d characters", maxPathLen)
	}
	if p.Version != nil {
		if _, err := pattern.Compile(p.Version.Pattern, 1); err != nil {
			bad("version.pattern: %v", err)
		}
	}
	if len(p.Catalog) > maxCatalog {
		bad("at most %d catalog commands", maxCatalog)
	}
	seen := map[string]bool{}
	for i, c := range p.Catalog {
		path := NormalizePath(c.Path)
		switch {
		case path == "" || len(path) > maxPathLen:
			bad("catalog[%d].path is required, at most %d characters", i, maxPathLen)
		case seen[path]:
			bad("catalog[%d].path %q is listed twice", i, path)
		}
		seen[path] = true
		if c.Description == "" || len(c.Description) > maxDescription {
			bad("catalog[%d].description is required, at most %d characters", i, maxDescription)
		}
		probs = append(probs, checkParams(i, c.Params)...)
	}
	return probs
}

func checkParams(i int, params []Param) []string {
	var probs []string
	bad := func(format string, args ...any) { probs = append(probs, fmt.Sprintf(format, args...)) }
	if len(params) > maxParams {
		bad("catalog[%d]: at most %d params", i, maxParams)
	}
	names := map[string]bool{}
	optional := false
	for j, pa := range params {
		at := fmt.Sprintf("catalog[%d].params[%d]", i, j)
		if !slugRE.MatchString(strings.ReplaceAll(pa.Name, "_", "-")) || names[pa.Name] {
			bad("%s.name is required and unique", at)
		}
		names[pa.Name] = true
		if optional && !pa.Optional {
			bad("%s: a required param cannot follow an optional one", at)
		}
		optional = optional || pa.Optional
		switch pa.Type {
		case ParamPlayer:
		case ParamText:
			if j != len(params)-1 {
				bad("%s: text is allowed only as last param", at)
			}
		case ParamChoice:
			if len(pa.Values) == 0 {
				bad("%s: choice needs values", at)
			}
			for _, v := range pa.Values {
				if v == "" || strings.ContainsAny(v, " \t") {
					bad("%s: choice values are single tokens", at)
				}
			}
		case ParamNumber:
			if pa.Min != nil && pa.Max != nil && *pa.Min > *pa.Max {
				bad("%s: min must not exceed max", at)
			}
		default:
			bad("%s.type must be player, text, choice or number", at)
		}
	}
	return probs
}

// checkLogMasks checks the masking patterns: count and length first, then
// RE2 that starts with group 1, bounded in program size. The
// size bounds the work of one search, not of a line with many matches; the
// fitness function times the shipped profiles on such lines.
func checkLogMasks(masks []string) []string {
	var probs []string
	if len(masks) > MaxLogMasks {
		probs = append(probs, fmt.Sprintf("at most %d log_masks", MaxLogMasks))
		masks = masks[:MaxLogMasks]
	}
	total := 0
	for i, m := range masks {
		if m == "" || len(m) > MaxLogMaskLen || strings.ContainsFunc(m, hidden) {
			probs = append(probs, fmt.Sprintf("log_masks[%d] must be 1 to %d printable characters", i, MaxLogMaskLen))
			continue
		}
		re, err := syntax.Parse(m, syntax.Perl)
		if err != nil {
			probs = append(probs, fmt.Sprintf("log_masks[%d] must be an RE2 pattern", i))
			continue
		}
		if re = re.Simplify(); !groupOneFirst(re) {
			probs = append(probs, fmt.Sprintf("log_masks[%d] must start with group 1, once and not repeated", i))
		} else if !groupTwoAtEnd(re) {
			probs = append(probs, fmt.Sprintf("log_masks[%d] has at most groups 1 and 2, no group in group 1, group 2 last and not right after group 1", i))
		}
		n, _ := LogMaskInsts(m)
		if n > MaxLogMaskInsts {
			probs = append(probs, fmt.Sprintf("log_masks[%d] compiles to %d instructions, at most %d", i, n, MaxLogMaskInsts))
		}
		total += n
	}
	if total > MaxLogMaskProfileInst {
		probs = append(probs, fmt.Sprintf("log_masks compile to %d instructions in all, at most %d", total, MaxLogMaskProfileInst))
	}
	return probs
}

// groupOneFirst reports whether group 1 is the first part of the pattern,
// after anchors or word boundaries only, once and outside any repetition,
// alternative or optional part: then every match holds it, and the masker,
// which masks from its end, leaves nothing of the match before it.
func groupOneFirst(re *syntax.Regexp) bool {
	parts := []*syntax.Regexp{re}
	if re.Op == syntax.OpConcat {
		parts = re.Sub
	}
	for _, p := range parts {
		switch p.Op {
		case syntax.OpBeginLine, syntax.OpBeginText, syntax.OpWordBoundary:
			continue
		case syntax.OpCapture:
			// Something must follow group 1, or nothing is left to mask.
			return p.Cap == 1 && p != parts[len(parts)-1]
		}
		return false
	}
	return false
}

// groupTwoAtEnd reports whether the groups leave something to mask: at
// most groups 1 and 2, none inside group 1, and group 2, if any, the last
// part of the pattern with something between it and group 1.
func groupTwoAtEnd(re *syntax.Regexp) bool {
	if re.MaxCap() > 2 {
		return false
	}
	var inOne func(*syntax.Regexp) bool
	inOne = func(r *syntax.Regexp) bool {
		if r.Op == syntax.OpCapture && r.Cap == 1 {
			return r.Sub[0].MaxCap() > 0
		}
		return slices.ContainsFunc(r.Sub, inOne)
	}
	if inOne(re) {
		return false
	}
	if re.MaxCap() < 2 {
		return true
	}
	n := len(re.Sub)
	return re.Op == syntax.OpConcat && n >= 3 && re.Sub[n-1].Op == syntax.OpCapture && re.Sub[n-1].Cap == 2 &&
		(re.Sub[n-2].Op != syntax.OpCapture || re.Sub[n-2].Cap != 1)
}

// hidden reports control and format characters (such as bidi marks),
// which would make a pattern look other than it works.
func hidden(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }

// CompileLogMasks compiles the masking patterns of one stored profile,
// checked again as at the import, since stored rules may come from an
// older check: each pattern, then the number and the instructions of the
// profile. A pattern that fails or comes past a bound is left out; its
// position comes back for the log.
func CompileLogMasks(masks []string) ([]*regexp.Regexp, []int) {
	var res []*regexp.Regexp
	var bad []int
	total := 0
	for i, m := range masks {
		n, _ := LogMaskInsts(m)
		if len(res) == MaxLogMasks || total+n > MaxLogMaskProfileInst || len(checkLogMasks([]string{m})) > 0 {
			bad = append(bad, i)
			continue
		}
		re, err := regexp.Compile(m)
		if err != nil {
			bad = append(bad, i)
			continue
		}
		res, total = append(res, re), total+n
	}
	return res, bad
}

// LogMaskInsts is the size of the RE2 program of a pattern, as package
// regexp builds it.
func LogMaskInsts(pattern string) (int, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return 0, err
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return 0, err
	}
	return len(prog.Inst), nil
}

// hasControl reports whether s has a control character.
func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// Formattings are the known values of the field formatting (CMD-017): how
// the console shows the formatting codes of answers.
var Formattings = []string{FormattingMinecraft}

// FormattingMinecraft are color and format codes such as \u00a7a.
const FormattingMinecraft = "minecraft"

// MessageCommand is the command whose text the panel sends to the players
// with sender and prefix, in the fixed form of Render (CMD-020, D-081).
type MessageCommand struct {
	Path   string `yaml:"path" json:"path"`
	Render string `yaml:"render" json:"render"`
}

// RenderMinecraftTellraw is the only render so far (D-083).
const RenderMinecraftTellraw = "minecraft-tellraw"

// Renders are the known values of message_command.render; each has its
// fixed form in internal/commands (D-081).
var Renders = []string{RenderMinecraftTellraw}

// renderProtocol is the protocol each render builds its command for
// (D-081): the form of a render is only known to work over it.
var renderProtocol = map[string]string{RenderMinecraftTellraw: sourceRCON}

// maxMessagePath bounds message_command.path.
const maxMessagePath = 32
