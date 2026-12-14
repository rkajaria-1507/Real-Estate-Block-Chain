package httpapi

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// ADR 0004 / doc 04 s5: nothing the API says may judge a record. A field
// or message can say what a source showed and when, never that a record is
// "verified", "genuine" or "safe to lend". "certified copy" is the legal
// name of a document type and is allowed. Identifiers such as
// email_verified are single words to the regexp (underscore is a word
// character), so identity-provider fields do not trip it.
var (
	banned    = regexp.MustCompile(`(?i)\b(verified|verification passed|genuine|authentic|clear title|clean title|marketable title|guaranteed?|safe to lend|approved|green tick)\b`)
	certified = regexp.MustCompile(`(?i)\bcertified\b`)
	certCopy  = regexp.MustCompile(`(?i)certified cop(y|ies)`)
)

func checkText(t *testing.T, where, text string) {
	t.Helper()
	for i, line := range strings.Split(text, "\n") {
		if m := banned.FindString(line); m != "" {
			t.Errorf("%s:%d uses banned word %q: %s", where, i+1, m, strings.TrimSpace(line))
		}
		if certified.MatchString(certCopy.ReplaceAllString(line, "")) {
			t.Errorf("%s:%d uses \"certified\" outside \"certified copy\"", where, i+1)
		}
	}
}

// The contract is what clients render: every line of it is checked.
func TestSpecUsesNoBannedWords(t *testing.T) {
	b, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checkText(t, "api/openapi.yaml", string(b))
}

// Every string literal in non-test Go code under internal/ (error
// messages, labels, seed titles) is checked. Comments are not: they may
// discuss the rule.
func TestGoStringsUseNoBannedWords(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			checkText(t, fset.Position(lit.Pos()).String(), s)
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
