// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Palworld is the REST API of the Palworld dedicated server
// (docs.palworldgame.com): HTTP without TLS, Basic Auth as admin, one path
// per function. The API has no console: a command names its function by the
// first word, anything else is refused before it is sent (PROT-006).
type Palworld struct{}

var _ PlainDialect = Palworld{}

const palworldPath = "/v1/api/"

// maxWorldAnswer bounds the answer of game-data, which lists every actor of
// the world: the limit of an answer over RCON (Design 3.8).
const maxWorldAnswer = 1 << 20

// maxShutdownWait bounds the seconds of shutdown.
const maxShutdownWait = 3600

// palCommand is one command: its parameters as the usage shows them and the
// body it sends, ok false for wrong ones.
type palCommand struct {
	method string
	params string
	body   func(args string) (body any, ok bool)
}

type palBody struct {
	UserID   string `json:"userid,omitempty"`
	WaitTime int    `json:"waittime,omitempty"`
	Message  string `json:"message,omitempty"`
}

func noParams(args string) (any, bool) { return nil, args == "" }

// userAndMessage takes a user ID and an optional message.
func userAndMessage(args string) (any, bool) {
	id, msg := cutWord(args)
	return palBody{UserID: id, Message: msg}, id != ""
}

var palCommands = map[string]palCommand{
	"info":      {http.MethodGet, "", noParams},
	"players":   {http.MethodGet, "", noParams},
	"settings":  {http.MethodGet, "", noParams},
	"metrics":   {http.MethodGet, "", noParams},
	"game-data": {http.MethodGet, "", noParams},
	"save":      {http.MethodPost, "", noParams},
	"stop":      {http.MethodPost, "", noParams},
	"announce":  {http.MethodPost, "<message>", func(args string) (any, bool) { return palBody{Message: args}, args != "" }},
	"kick":      {http.MethodPost, "<userid> [message]", userAndMessage},
	"ban":       {http.MethodPost, "<userid> [message]", userAndMessage},
	"unban": {http.MethodPost, "<userid>", func(args string) (any, bool) {
		id, rest := cutWord(args)
		return palBody{UserID: id}, id != "" && rest == ""
	}},
	"shutdown": {http.MethodPost, "<seconds> [message]", func(args string) (any, bool) {
		sec, msg := cutWord(args)
		n, err := strconv.Atoi(sec)
		return palBody{WaitTime: n, Message: msg}, err == nil && n >= 1 && n <= maxShutdownWait
	}},
}

// cutWord splits the first word from the rest.
func cutWord(s string) (string, string) {
	s = strings.TrimSpace(s)
	if i := strings.IndexFunc(s, unicode.IsSpace); i >= 0 {
		return s[:i], strings.TrimSpace(s[i:])
	}
	return s, ""
}

// Name is the dialect's name in game profiles.
func (Palworld) Name() string { return "palworld" }

// Unencrypted marks the API as HTTP with Basic Auth (D-399).
func (Palworld) Unencrypted() {}

// palStatus is an answer with a code that is no success.
type palStatus int

func (s palStatus) Error() string { return fmt.Sprintf("palworld: HTTP %d", int(s)) }

// call sends one request and returns the body of a success.
func (Palworld) call(ctx context.Context, c Client, r Request) ([]byte, error) {
	resp, err := c.Do(ctx, r)
	if err != nil {
		return nil, err
	}
	if resp.Status < 200 || resp.Status > 299 {
		return nil, palStatus(resp.Status)
	}
	return resp.Body, nil
}

// Health reads the server info, which needs the password.
func (d Palworld) Health(ctx context.Context, c Client) error {
	_, err := d.call(ctx, c, Request{Method: http.MethodGet, Path: palworldPath + "info"})
	return err
}

// Execute runs one of the commands; it is refused with a text for the
// console when the API does not have it or a parameter is wrong.
func (d Palworld) Execute(ctx context.Context, c Client, command string) (string, error) {
	word, args := cutWord(command)
	name := strings.ToLower(word)
	cmd, ok := palCommands[name]
	if !ok {
		return "Not available over the REST API. Commands: " + strings.Join(palUsages(), ", "), rcon.ErrCommandFailed
	}
	data, ok := cmd.body(args)
	if !ok {
		return "Usage: " + palUsage(name), rcon.ErrCommandFailed
	}
	out, err := d.run(ctx, c, name, cmd.method, data)
	var status palStatus
	if errors.As(err, &status) {
		return fmt.Sprintf("The server refused the command (HTTP %d)", int(status)), rcon.ErrCommandFailed
	}
	return out, err
}

func (d Palworld) run(ctx context.Context, c Client, name, method string, data any) (string, error) {
	if name == "players" {
		return d.playerLines(ctx, c)
	}
	req := Request{Method: method, Path: palworldPath + name}
	if name == "game-data" {
		req.MaxResponse = maxWorldAnswer
	}
	if data != nil {
		body, err := json.Marshal(data)
		if err != nil {
			return "", err
		}
		req.Body = body
	}
	body, err := d.call(ctx, c, req)
	if err != nil {
		return "", err
	}
	return palAnswer(body, method, cmp.Or(req.MaxResponse, MaxResponse))
}

func palUsage(name string) string {
	return strings.TrimSpace(name + " " + palCommands[name].params)
}

func palUsages() []string {
	out := make([]string, 0, len(palCommands))
	for n := range palCommands {
		out = append(out, palUsage(n))
	}
	slices.Sort(out)
	return out
}

// errNotJSON has no text of the answer: it could hold a password.
var errNotJSON = errors.New("palworld: the answer is no JSON")

// palAnswer shows JSON indented and without passwords. A function that
// writes may answer with nothing or with a plain word, such as OK. The
// indented text has the bound of the answer.
func palAnswer(body []byte, method string, limit int) (string, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return "", nil
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		if method == http.MethodGet {
			return "", errNotJSON
		}
		return "", nil
	}
	hidePasswords(v)
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	compact := bytes.TrimSpace(out.Bytes())
	if !indentFits(compact, limit) {
		return "", rcon.ErrTooLarge
	}
	var text bytes.Buffer
	if err := json.Indent(&text, compact, "", "  "); err != nil {
		return "", err
	}
	return text.String(), nil
}

// maxDepth is far above the few levels of an answer of Palworld.
const maxDepth = 32

// indentFits reports whether compact JSON, indented by two spaces, has at
// most limit bytes and maxDepth levels, without writing it (SEC-006).
func indentFits(compact []byte, limit int) bool {
	size, depth, inString := len(compact), 0, false
	for i := 0; i < len(compact) && size <= limit; i++ {
		b := compact[i]
		switch {
		case inString:
			if b == '\\' {
				i++
			}
			inString = b != '"'
			continue
		case b == '"':
			inString = true
			continue
		case b == ':':
			size++
			continue
		case b == '[' || b == '{':
			if compact[i+1] == ']' || compact[i+1] == '}' {
				i++ // an empty one stays on its line
				continue
			}
			depth++
		case b == ']' || b == '}':
			depth--
		case b != ',':
			continue
		}
		if depth > maxDepth {
			return false
		}
		size += 1 + 2*depth // a new line
	}
	return size <= limit
}

// hidePasswords replaces the value of every field with password in its name
// (D-419); the answer goes to the console and the history.
func hidePasswords(v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, inner := range v {
			if strings.Contains(strings.ToLower(k), "password") {
				v[k] = "•••"
				continue
			}
			hidePasswords(inner)
		}
	case []any:
		for _, inner := range v {
			hidePasswords(inner)
		}
	}
}

type palPlayer struct {
	Name   string  `json:"name"`
	UserID string  `json:"userId"`
	Ping   float64 `json:"ping"`
}

func (d Palworld) list(ctx context.Context, c Client) ([]palPlayer, error) {
	body, err := d.call(ctx, c, Request{Method: http.MethodGet, Path: palworldPath + "players"})
	if err != nil {
		return nil, err
	}
	var out struct {
		Players []palPlayer `json:"players"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, errNotJSON
	}
	for i := range out.Players {
		p := &out.Players[i]
		p.Name, p.UserID = oneLine(p.Name), strings.ReplaceAll(oneLine(p.UserID), " ", "")
	}
	return out.Players, nil
}

// oneLine keeps a name on its line: a line break in it would make a second
// player (SEC-006).
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.IsSpace(r):
			return ' '
		case unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(s)
}

// playerLines shows one line per player: user ID, ping and name, as the
// pattern of the game profile reads them.
func (d Palworld) playerLines(ctx context.Context, c Client) (string, error) {
	players, err := d.list(ctx, c)
	if err != nil {
		return "", err
	}
	if len(players) == 0 {
		return "No players online", nil
	}
	lines := make([]string, len(players))
	for i, p := range players {
		lines[i] = fmt.Sprintf("%s  %.0f ms  %s", p.UserID, math.Max(p.Ping, 0), p.Name)
	}
	return strings.Join(lines, "\n"), nil
}

// Players gives the players online with their names.
func (d Palworld) Players(ctx context.Context, c Client) (Players, error) {
	players, err := d.list(ctx, c)
	if err != nil {
		return Players{}, err
	}
	out := Players{Count: len(players), Names: make([]string, len(players))}
	for i, p := range players {
		out.Names[i] = p.Name
	}
	return out, nil
}
