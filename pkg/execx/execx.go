// Package execx runs shell snippets and argv commands for handlers, custom
// facts and hooks. It adds environment injection, a working directory, a
// timeout and bounded output capture on top of os/exec.
package execx

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"sync"
	"time"
)

// DefaultTimeout is used when Spec.Timeout is zero.
const DefaultTimeout = 60 * time.Second

// MaxOutput is the number of trailing bytes kept from stdout and stderr.
const MaxOutput = 64 * 1024

// Spec describes one command to run. Exactly one of Shell or Argv must be set.
type Spec struct {
	// Shell is a snippet run with /bin/sh -c.
	Shell string
	// Argv is a command and its arguments, run without a shell.
	Argv []string
	// Env is added to the current process environment.
	Env map[string]string
	// Dir is the working directory (empty = current directory).
	Dir string
	// Timeout limits the run time (0 = DefaultTimeout).
	Timeout time.Duration
}

// Result is the outcome of a run. Stdout and Stderr hold at most MaxOutput
// trailing bytes each.
type Result struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Duration time.Duration
}

// ErrTimeout is returned (wrapped) when the command exceeds its timeout.
var ErrTimeout = errors.New("command timed out")

// Run executes spec. A non-zero exit code returns an error together with the
// filled Result, so callers can show the captured output.
func Run(ctx context.Context, spec Spec) (Result, error) {
	var name string
	var args []string
	switch {
	case spec.Shell != "" && len(spec.Argv) > 0:
		return Result{}, fmt.Errorf("execx: set either Shell or Argv, not both")
	case spec.Shell != "":
		name, args = "/bin/sh", []string{"-c", spec.Shell}
	case len(spec.Argv) > 0:
		name, args = spec.Argv[0], spec.Argv[1:]
	default:
		return Result{}, fmt.Errorf("execx: empty command")
	}

	timeout := spec.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, name, args...)
	cmd.Dir = spec.Dir
	cmd.Env = append(cmd.Environ(), envList(spec.Env)...)
	stdout := &tailBuffer{max: MaxOutput}
	stderr := &tailBuffer{max: MaxOutput}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	err := cmd.Run()
	res := Result{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: time.Since(start),
	}
	if err == nil {
		return res, nil
	}

	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		res.ExitCode = exitErr.ExitCode()
	} else {
		res.ExitCode = -1
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
		return res, fmt.Errorf("%s after %s: %w", describe(spec), timeout, ErrTimeout)
	}
	return res, fmt.Errorf("%s: %w", describe(spec), err)
}

// RunFn is the function callers use to execute commands. Tests replace it.
var RunFn = Run

// describe returns a short label of the command for error messages.
func describe(spec Spec) string {
	if spec.Shell != "" {
		return fmt.Sprintf("sh -c %q", spec.Shell)
	}
	return fmt.Sprintf("%q", spec.Argv)
}

// envList converts env to sorted KEY=VALUE pairs.
func envList(env map[string]string) []string {
	out := make([]string, 0, len(env))
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// tailBuffer is an io.Writer that keeps only the last max bytes.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

// Write implements io.Writer.
func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf = append(b.buf, p...)
	if over := len(b.buf) - b.max; over > 0 {
		b.buf = append(b.buf[:0], b.buf[over:]...)
	}
	return len(p), nil
}

// String returns the buffered bytes.
func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}
