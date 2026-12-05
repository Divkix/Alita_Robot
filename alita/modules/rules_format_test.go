package modules

import (
	"strings"
	"testing"
)

func TestNormalizeRulesForHTML(t *testing.T) {
	t.Parallel()

	t.Run("empty string returns empty", func(t *testing.T) {
		t.Parallel()
		if got := normalizeRulesForHTML(""); got != "" {
			t.Fatalf("normalizeRulesForHTML(%q) = %q, want %q", "", got, "")
		}
	})

	t.Run("whitespace only returns empty", func(t *testing.T) {
		t.Parallel()
		if got := normalizeRulesForHTML("   "); got != "" {
			t.Fatalf("normalizeRulesForHTML(%q) = %q, want %q", "   ", got, "")
		}
	})

	htmlPassthroughCases := []struct {
		name  string
		input string
	}{
		{name: "self-closing tag", input: "<br/>"},
		{name: "mixed text with HTML tag", input: "some text <b>bold</b> more"},
	}
	for _, tc := range htmlPassthroughCases {

		t.Run(tc.name+" passthrough", func(t *testing.T) {
			t.Parallel()
			got := normalizeRulesForHTML(tc.input)
			if got != tc.input {
				t.Fatalf("normalizeRulesForHTML(%q) = %q, want unchanged %q", tc.input, got, tc.input)
			}
		})
	}

	t.Run("markdown bold converted to HTML b tag", func(t *testing.T) {
		t.Parallel()
		input := "*bold*"
		got := normalizeRulesForHTML(input)
		if !strings.Contains(got, "<b>") {
			t.Fatalf("normalizeRulesForHTML(%q) = %q, expected to contain <b>", input, got)
		}
	})
}
