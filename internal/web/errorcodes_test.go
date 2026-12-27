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
var codedPackages = []string{"agents", "commands", "diag", "logmask", "mail", "messages", "servers", "users", "zones"}

// codedLater are files that get their codes in a later step.
var codedLater = map[string]bool{"users/settings.go": true}

var codeFormat = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// uncoded lists the refusals in a Go file without a code: an InvalidError
// or ConflictError whose field Code is missing, is no literal of the form
// area.reason, or is not passed on from something named code.
func uncoded(fset *token.FileSet, file *ast.File) []string {
	var out []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		if name := lastName(lit.Type); name != "InvalidError" && name != "ConflictError" {
			return true
		}
		for _, e := range lit.Elts {
			kv, ok := e.(*ast.KeyValueExpr)
			if !ok || lastName(kv.Key) != "Code" {
				continue
			}
			if s, isText := text(kv.Value); isText && codeFormat.MatchString(s) ||
				!isText && strings.HasSuffix(strings.ToLower(lastName(kv.Value)), "code") {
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

func TestNFR007EveryRefusalHasACode(t *testing.T) {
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
			for _, at := range uncoded(fset, file) {
				t.Errorf("%s: refusal without a code", at)
			}
		}
	}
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
