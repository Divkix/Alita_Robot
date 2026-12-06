package errors

import (
	stderrors "errors"
	"fmt"
	"strings"
	"testing"
)

func TestWrapNonNilError(t *testing.T) {
	t.Parallel()

	base := fmt.Errorf("base error")
	result := Wrap(base, "operation failed")
	if result == nil {
		t.Fatalf("Wrap(err, ...) expected non-nil, got nil")
	}

	we, ok := result.(*WrappedError)
	if !ok {
		t.Fatalf("expected *WrappedError, got %T", result)
	}

	if we.Message != "operation failed" {
		t.Fatalf("expected Message %q, got %q", "operation failed", we.Message)
	}
	if we.Err != base {
		t.Fatalf("expected Err to be base error, got %v", we.Err)
	}
	if we.File == "" {
		t.Fatalf("expected non-empty File")
	}
	if strings.Count(we.File, "/") > 1 {
		t.Fatalf("expected File to have at most 1 slash, got %q", we.File)
	}
	if we.Line <= 0 {
		t.Fatalf("expected Line > 0, got %d", we.Line)
	}
	if we.Function == "" {
		t.Fatalf("expected non-empty Function")
	}
}

// Handler error logs report where an error was wrapped, so both entry points
// must record their caller, not themselves.
func TestWrapAndWrapfRecordTheirCaller(t *testing.T) {
	t.Parallel()

	base := fmt.Errorf("base error")
	for name, err := range map[string]error{
		"Wrap":  Wrap(base, "operation failed"),
		"Wrapf": Wrapf(base, "operation %s", "failed"),
	} {
		we, ok := err.(*WrappedError)
		if !ok {
			t.Fatalf("%s: expected *WrappedError, got %T", name, err)
		}
		if we.File != "errors/errors_test.go" || we.Function != "errors.TestWrapAndWrapfRecordTheirCaller" {
			t.Errorf("%s recorded %s in %s, want errors/errors_test.go in errors.TestWrapAndWrapfRecordTheirCaller",
				name, we.File, we.Function)
		}
	}
}

func TestWrapfNilError(t *testing.T) {
	t.Parallel()

	result := Wrapf(nil, "op %s", "save")
	if result != nil {
		t.Fatalf("Wrapf(nil, ...) expected nil, got %v", result)
	}
}

func TestWrappedErrorFormat(t *testing.T) {
	t.Parallel()

	base := fmt.Errorf("original error")
	result := Wrap(base, "context message")
	if result == nil {
		t.Fatalf("Wrap returned nil")
	}

	we := result.(*WrappedError)
	errStr := we.Error()

	if !strings.Contains(errStr, "at") {
		t.Fatalf("Error() missing 'at', got %q", errStr)
	}
	if !strings.Contains(errStr, we.File) {
		t.Fatalf("Error() missing file %q, got %q", we.File, errStr)
	}
	if !strings.Contains(errStr, ":") {
		t.Fatalf("Error() missing ':', got %q", errStr)
	}
	if !strings.Contains(errStr, "in") {
		t.Fatalf("Error() missing 'in', got %q", errStr)
	}
	if !strings.Contains(errStr, we.Function) {
		t.Fatalf("Error() missing function %q, got %q", we.Function, errStr)
	}
	if !strings.Contains(errStr, base.Error()) {
		t.Fatalf("Error() missing original error text %q, got %q", base.Error(), errStr)
	}
}

func TestUnwrapChain(t *testing.T) {
	t.Parallel()

	baseErr := fmt.Errorf("base error")
	wrapped := Wrap(baseErr, "outer")
	if wrapped == nil {
		t.Fatalf("Wrap returned nil")
	}

	if !stderrors.Is(wrapped, baseErr) {
		t.Fatalf("stderrors.Is(wrapped, baseErr) expected true")
	}

	unwrapped := stderrors.Unwrap(wrapped)
	if unwrapped != baseErr {
		t.Fatalf("stderrors.Unwrap expected baseErr, got %v", unwrapped)
	}
}
