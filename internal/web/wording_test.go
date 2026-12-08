package web

import (
	"regexp"
	"strings"
	"testing"
)

// I23 / ADR 0004: no portal text may use the banned words (doc 04 s5).
// "certified copy" is the legal name of a document type and is allowed;
// "certified" as a claim about a record is not.
var banned = regexp.MustCompile(`(?i)\b(verified|verification passed|genuine|authentic|clear title|clean title|marketable title|guaranteed?|safe to lend|approved|green tick)\b`)
var certified = regexp.MustCompile(`(?i)\bcertified\b`)

func TestTemplatesUseNoBannedWords(t *testing.T) {
	src, err := TemplateSources()
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range src {
		for i, line := range strings.Split(text, "\n") {
			if m := banned.FindString(line); m != "" {
				t.Errorf("%s:%d uses banned word %q", name, i+1, m)
			}
			stripped := regexp.MustCompile(`(?i)certified cop(y|ies)`).ReplaceAllString(line, "")
			if certified.MatchString(stripped) {
				t.Errorf("%s:%d uses \"certified\" outside \"certified copy\"", name, i+1)
			}
		}
	}
	for code, l := range labels {
		if banned.MatchString(l) {
			t.Errorf("label %s = %q uses a banned word", code, l)
		}
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"/app/documents": "/app/documents", "//evil.example": "/app", "https://evil.example": "/app",
		"/\\evil.example": "/app", "": "/app",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}
