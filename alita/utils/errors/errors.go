package errors

import (
	"fmt"
	"runtime"
	"strings"
)

type WrappedError struct {
	Err      error
	Message  string
	File     string
	Line     int
	Function string
}

func (e *WrappedError) Error() string {
	return fmt.Sprintf("%s at %s:%d in %s: %v", e.Message, e.File, e.Line, e.Function, e.Err)
}

func (e *WrappedError) Unwrap() error {
	return e.Err
}

// Wrap annotates err with message and the location of Wrap's caller.
func Wrap(err error, message string) error {
	return wrap(err, message)
}

// Wrapf is Wrap with a formatted message; it records its own caller too.
func Wrapf(err error, format string, args ...any) error {
	return wrap(err, fmt.Sprintf(format, args...))
}

// wrap must be called directly from Wrap or Wrapf: it records the location
// two frames up, the caller of that exported function.
func wrap(err error, message string) error {
	if err == nil {
		return nil
	}

	pc, file, line, ok := runtime.Caller(2)
	if !ok {
		return fmt.Errorf("%s: %w", message, err)
	}

	fn := runtime.FuncForPC(pc)
	funcName := "unknown"
	if fn != nil {
		funcName = fn.Name()
		parts := strings.Split(funcName, "/")
		if len(parts) > 0 {
			funcName = parts[len(parts)-1]
		}
	}

	parts := strings.Split(file, "/")
	if len(parts) > 2 {
		file = strings.Join(parts[len(parts)-2:], "/")
	}

	return &WrappedError{
		Err:      err,
		Message:  message,
		File:     file,
		Line:     line,
		Function: funcName,
	}
}
