// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Every refusal has a code of its own beside its English text (NFR-007).

// codedPackages are the packages below internal whose refusals have codes.
var codedPackages = []string{"agents", "auth", "commands", "diag", "logmask", "mail", "messages", "servers", "users", "web", "webui", "zones"}

// codedLater are files that get their codes in a later step.
var codedLater = map[string]bool{"users/settings.go": true, "web/api_servers.go": true}

var codeFormat = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// uncoded lists the refusals in a Go file without a code: an InvalidError
// or ConflictError, a problem with a detail or a WriteProblem with a text,
// whose code is missing, is no literal of the form area.reason, or is not
// passed on from something named code.
func uncoded(fset *token.FileSet, file *ast.File) []string {
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && lastName(call.Fun) == "WriteProblem" {
			if s, isText := text(call.Args[len(call.Args)-1]); !isText || s != "" {
				out = append(out, fset.Position(call.Pos()).String())
			}
			return true
		}
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		field := map[string]ast.Expr{}
		for _, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				field[strings.ToLower(lastName(kv.Key))] = kv.Value
			}
		}
		switch lastName(lit.Type) {
		case "InvalidError", "ConflictError":
		case "problem":
			if field["detail"] == nil {
				return true
			}
		default:
			return true
		}
		if code := field["code"]; code != nil {
			if s, isText := text(code); isText && codeFormat.MatchString(s) || !isText && isCodeName(lastName(code)) {
				return true
			}
		}
		out = append(out, fset.Position(lit.Pos()).String())
		return true
	})
	return out
}

// lastName is the last identifier of a name such as users.InvalidError.
func lastName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return v.Sel.Name
	}
	return ""
}

func text(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

// eachFile parses the files of the coded packages without tests.
func eachFile(t *testing.T, run func(fset *token.FileSet, file *ast.File)) {
	t.Helper()
	for _, pkg := range codedPackages {
		files, err := filepath.Glob(filepath.Join("..", pkg, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: %d files, %v", pkg, len(files), err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") || codedLater[pkg+"/"+filepath.Base(name)] {
				continue
			}
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, name, src, 0)
			if err != nil {
				t.Fatal(err)
			}
			run(fset, file)
		}
	}
}

func TestNFR007EveryRefusalHasACode(t *testing.T) {
	eachFile(t, func(fset *token.FileSet, file *ast.File) {
		for _, at := range uncoded(fset, file) {
			t.Errorf("%s: refusal without a code", at)
		}
	})
}

// The check itself finds a missing, a malformed and an unnamed code.
func TestNFR007UncodedFinds(t *testing.T) {
	for expr, want := range map[string]int{
		`&InvalidError{Detail: "x"}`:                                  1,
		`&users.InvalidError{Code: "", Detail: "x"}`:                  1,
		`&users.InvalidError{Code: "taken", Detail: "x"}`:             1,
		`&users.InvalidError{Code: detail, Detail: "x"}`:              1,
		`&ConflictError{Detail: "x"}`:                                 1,
		`&users.InvalidError{Code: "server.name_taken", Detail: "x"}`: 0,
		`&users.InvalidError{Code: f.tooLongCode, Detail: "x"}`:       0,
		`&problem{status: 400, detail: "x"}`:                          1,
		`&problem{status: 404}`:                                       0,
		`WriteProblem(w, 400, "invalid", "x")`:                        1,
		`web.WriteProblem(w, 404, "", "")`:                            0,
		`&Other{Detail: "x"}`:                                         0,
	} {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "x.go", fmt.Sprintf("package x\nvar _ = %s\n", expr), 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(uncoded(fset, file)); got != want {
			t.Errorf("%s: %d findings, want %d", expr, got, want)
		}
	}
}
