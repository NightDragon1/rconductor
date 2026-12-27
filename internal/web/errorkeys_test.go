// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Every code of a refusal has its text in the language file, with the
// values the backend sends as its placeholders (NFR-007).

// refusal is a code with the names of its values; open means that they
// are not written at the same place.
type refusal struct {
	code   string
	params []string
	open   bool
}

// isCodeName: a field, variable or constant that holds a code.
func isCodeName(name string) bool {
	l := strings.ToLower(name)
	return strings.HasSuffix(l, "code") || strings.HasPrefix(l, "code")
}

// refusals lists the codes a Go file names: as a value of a field, a
// variable or a constant named code, and in a call of WriteProblemCode or
// SystemTx.
func refusals(file *ast.File) []refusal {
	var out []refusal
	add := func(e ast.Expr, params ast.Expr, open bool) {
		if s, ok := text(e); ok && codeFormat.MatchString(s) {
			names, known := paramNames(params)
			out = append(out, refusal{s, names, open || !known})
		}
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch v := n.(type) {
		case *ast.CompositeLit:
			// Only a refusal itself names its values where it names its code.
			name := lastName(v.Type)
			open := name != "InvalidError" && name != "ConflictError" && name != "problem" && name != "Effect"
			var params ast.Expr
			for _, e := range v.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok && strings.EqualFold(lastName(kv.Key), "params") {
					params = kv.Value
				}
			}
			for _, e := range v.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok && isCodeName(lastName(kv.Key)) {
					add(kv.Value, params, open)
				}
			}
			// An effect without a code of its own goes by its kind (D-339).
			if name == "Effect" {
				var kind string
				coded := false
				for _, e := range v.Elts {
					if kv, ok := e.(*ast.KeyValueExpr); ok {
						coded = coded || lastName(kv.Key) == "Code"
						if lastName(kv.Key) == "Kind" {
							kind, _ = text(kv.Value)
						}
					}
				}
				if names, known := paramNames(params); !coded && kind != "" {
					out = append(out, refusal{"effect." + kind, names, !known})
				}
			}
		case *ast.AssignStmt:
			for i, l := range v.Lhs {
				if len(v.Lhs) == len(v.Rhs) && isCodeName(lastName(l)) {
					add(v.Rhs[i], nil, true)
				}
			}
		case *ast.ValueSpec:
			for i, l := range v.Names {
				if i < len(v.Values) && isCodeName(l.Name) {
					add(v.Values[i], nil, true)
				}
			}
		case *ast.CallExpr:
			if lastName(v.Fun) == "WriteProblemCode" && len(v.Args) == 6 {
				add(v.Args[3], v.Args[5], false)
			}
			if lastName(v.Fun) == "SystemTx" && len(v.Args) == 6 {
				add(v.Args[3], v.Args[5], false)
			}
		}
		return true
	})
	return out
}

// paramNames are the keys of a map literal; without one they are known to
// be none only for nil.
func paramNames(e ast.Expr) (names []string, known bool) {
	if e == nil || lastName(e) == "nil" {
		return nil, true
	}
	lit, ok := e.(*ast.CompositeLit)
	if !ok {
		return nil, false
	}
	for _, x := range lit.Elts {
		kv, ok := x.(*ast.KeyValueExpr)
		if !ok {
			return nil, false
		}
		s, ok := text(kv.Key)
		if !ok {
			return nil, false
		}
		names = append(names, s)
	}
	slices.Sort(names)
	return names, true
}

var placeholder = regexp.MustCompile(`\{\{\s*(\w+)`)

// untranslated lists the codes without a text and those whose text has a
// placeholder the backend sends no value for, or leaves a value out.
func untranslated(refused []refusal, texts map[string]any) []string {
	var out []string
	for _, r := range refused {
		s, ok := lookup(texts, r.code)
		if !ok {
			out = append(out, r.code+": no text")
			continue
		}
		var want []string
		for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
			want = append(want, m[1])
		}
		slices.Sort(want)
		if want = slices.Compact(want); !r.open && !slices.Equal(want, r.params) {
			out = append(out, r.code+": the text has "+strings.Join(want, " ")+", the refusal "+strings.Join(r.params, " "))
		}
	}
	return out
}

// lookup finds the text of a code such as server.name_taken below error,
// that of a notice or an effect by itself; one with
// plural forms is found by its form other.
func lookup(texts map[string]any, code string) (string, bool) {
	area, reason, _ := strings.Cut(code, ".")
	in, ok := texts[area].(map[string]any)
	if errors, _ := texts["error"].(map[string]any); !ok || area != "notice" && area != "effect" {
		in, _ = errors[area].(map[string]any)
	}
	for _, k := range []string{reason, reason + "_other"} {
		if s, ok := in[k].(string); ok && s != "" {
			return s, true
		}
	}
	return "", false
}

func TestNFR007EveryCodeHasAText(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/i18n/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var texts map[string]any
	if err := json.Unmarshal(raw, &texts); err != nil {
		t.Fatal(err)
	}
	all := map[string]bool{}
	eachFile(t, func(_ *token.FileSet, f *ast.File) {
		found := refusals(f)
		for _, r := range found {
			all[r.code] = true
		}
		for _, p := range untranslated(found, texts) {
			t.Error(p)
		}
	})
	// A text no refusal, notice or effect has is left over (NFR-023).
	for _, in := range []any{texts["error"], map[string]any{"notice": texts["notice"], "effect": texts["effect"]}} {
		for area, reasons := range in.(map[string]any) {
			for reason := range reasons.(map[string]any) {
				key := area + "." + reason
				if !all[key] && !all[strings.TrimSuffix(strings.TrimSuffix(key, "_one"), "_other")] {
					t.Errorf("%s: nothing has this code", key)
				}
			}
		}
	}
	if !all["server.name_taken"] || !all["request.invalid"] || !all["user.contact_length"] || !all["notice.zone_moved"] || !all["notice.admin_left"] || !all["effect.zone_split"] {
		t.Errorf("only %d codes found: %v", len(all), slices.Sorted(maps.Keys(all)))
	}
}

// The check itself finds a missing text and wrong placeholders.
func TestNFR007UntranslatedFinds(t *testing.T) {
	texts := map[string]any{
		"error":  map[string]any{"a": map[string]any{"plain": "Text", "max": "At most {{max}}", "n_one": "One", "n_other": "{{count}} of them"}},
		"effect": map[string]any{"split": "{{zone}} is split"},
	}
	for expr, want := range map[string]int{
		`&InvalidError{Code: "a.plain", Detail: "x"}`:                                   0,
		`&InvalidError{Code: "a.other", Detail: "x"}`:                                   1,
		`&InvalidError{Code: "a.max", Detail: "x"}`:                                     1,
		`&InvalidError{Code: "a.max", Detail: "x", Params: map[string]any{"max": 1}}`:   0,
		`&InvalidError{Code: "a.plain", Detail: "x", Params: map[string]any{"max": 1}}`: 1,
		`&InvalidError{Code: "a.n", Detail: "x", Params: map[string]any{"count": 1}}`:   0,
		`&problem{code: "a.none", detail: "x"}`:                                         1,
		`field{lengthCode: "a.none"}`:                                                   1,
		`func() { d.Code, d.Detail = "a.none", "x" }`:                                   1,
		`WriteProblemCode(w, 400, "invalid", "a.max", "x", nil)`:                        1,
		`WriteProblemCode(w, 400, "invalid", "a.max", "x", map[string]any{"max": 1})`:   0,
		`Effect{Kind: "split", Params: map[string]any{"zone": "x"}}`:                    0,
		`Effect{Kind: "split"}`:                                                         1,
		`s.SystemTx(ctx, tx, to, "notice.none", "x", nil)`:                              1,
		`audit.Entry{Action: "a.none"}`:                                                 0,
	} {
		file, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nvar _ = "+expr+"\n", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := untranslated(refusals(file), texts); len(got) != want {
			t.Errorf("%s: %v, want %d findings", expr, got, want)
		}
	}
}
