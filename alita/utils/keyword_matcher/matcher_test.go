package keyword_matcher

import (
	"testing"
)

func TestFirstMatch(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		patterns    []string
		text        string
		wantPattern string
		wantOK      bool
	}{
		{
			name:        "first matching pattern returned",
			patterns:    []string{"alpha", "beta", "gamma"},
			text:        "xx beta gamma",
			wantPattern: "beta",
			wantOK:      true,
		},
		{
			name:        "case insensitive first match preserves original pattern",
			patterns:    []string{"HeLLo"},
			text:        "say hello",
			wantPattern: "HeLLo",
			wantOK:      true,
		},
		{
			name:     "no match",
			patterns: []string{"alpha"},
			text:     "omega",
			wantOK:   false,
		},
		{
			name:     "empty patterns",
			patterns: nil,
			text:     "alpha",
			wantOK:   false,
		},
		{
			name:        "longest match wins at the same end",
			patterns:    []string{"sHe", "HE"},
			text:        "say she",
			wantPattern: "sHe",
			wantOK:      true,
		},
		{
			name:     "only empty keyword never matches",
			patterns: []string{""},
			text:     "any text",
		},
		{
			name:        "Unicode lowercase keeps original keyword",
			patterns:    []string{"\u212aELVIN"},
			text:        "a kelvin in \u00c9T\u00c9",
			wantPattern: "\u212aELVIN",
			wantOK:      true,
		},
	}

	for _, tc := range tests {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			km := newKeywordMatcher(tc.patterns)
			gotPattern, gotOK := km.FirstMatch(tc.text)
			if gotOK != tc.wantOK {
				t.Fatalf("FirstMatch() ok = %v, want %v", gotOK, tc.wantOK)
			}
			if gotPattern != tc.wantPattern {
				t.Fatalf("FirstMatch() pattern = %q, want %q", gotPattern, tc.wantPattern)
			}
		})
	}
}

func TestSpecialCharacterPatterns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pattern string
		text    string
		want    bool
	}{
		{
			name:    "dot is matched literally",
			pattern: "foo.bar",
			text:    "foo.bar baz",
			want:    true,
		},
		{
			name:    "dot does not match arbitrary char",
			pattern: "foo.bar",
			text:    "fooXbar",
			want:    false,
		},
	}

	for _, tc := range tests {

		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			km := newKeywordMatcher([]string{tc.pattern})
			_, got := km.FirstMatch(tc.text)
			if got != tc.want {
				t.Fatalf("FirstMatch(%q) with pattern %q matched = %v, want %v", tc.text, tc.pattern, got, tc.want)
			}
		})
	}
}
