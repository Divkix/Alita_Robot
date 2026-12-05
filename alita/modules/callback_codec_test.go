package modules

import (
	"testing"
)

// An encode error yields "" so the caller can refuse to send a dead button.
func TestEncodeCallbackData(t *testing.T) {
	t.Parallel()

	if result := encodeCallbackData("", map[string]string{"k": "v"}); result != "" {
		t.Fatalf("expected empty string on encode error, got %q", result)
	}
}

func TestDecodeCallbackData(t *testing.T) {
	t.Parallel()

	encoded := encodeCallbackData("MyNs", map[string]string{"x": "1"})
	for _, tt := range []struct {
		name     string
		data     string
		expected []string
		ok       bool
	}{
		{name: "no expected namespaces", data: encoded, ok: true},
		{name: "case-insensitive match", data: encoded, expected: []string{"myns"}, ok: true},
		{name: "one of several matches", data: encoded, expected: []string{"otherns", "myns"}, ok: true},
		{name: "mismatch", data: encoded, expected: []string{"otherns"}},
		{name: "none of several match", data: encoded, expected: []string{"otherns", "anotherns"}},
		{name: "malformed data", data: "not|valid"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			decoded, ok := decodeCallbackData(tt.data, tt.expected...)
			if ok != tt.ok || (decoded != nil) != tt.ok {
				t.Fatalf("decodeCallbackData() = (%v, %v), want ok=%v with a decoded value only when ok", decoded, ok, tt.ok)
			}
			if ok && decoded.Namespace != "MyNs" {
				t.Fatalf("namespace = %q, want MyNs", decoded.Namespace)
			}
		})
	}
}
