package cmd

import "fmt"

// exitError ends the process with a specific exit code (Execute handles it).
type exitError struct {
	code int
	msg  string
}

// Error implements error.
func (e *exitError) Error() string { return e.msg }

// withExitCode returns an error that makes nim exit with code.
func withExitCode(code int, format string, args ...any) error {
	return &exitError{code: code, msg: fmt.Sprintf(format, args...)}
}
