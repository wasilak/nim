package execx

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRun(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		name       string
		spec       Spec
		wantStdout string
		wantStderr string
		wantCode   int
		wantErr    bool
		wantTO     bool
	}{
		{name: "shell", spec: Spec{Shell: "echo hello"}, wantStdout: "hello\n"},
		{name: "argv", spec: Spec{Argv: []string{"echo", "a b"}}, wantStdout: "a b\n"},
		{name: "env", spec: Spec{Shell: `printf %s "$FOO"`, Env: map[string]string{"FOO": "bar"}}, wantStdout: "bar"},
		{name: "dir", spec: Spec{Shell: "pwd", Dir: dir}, wantStdout: dir},
		{name: "stderr and exit code", spec: Spec{Shell: "echo oops >&2; exit 3"}, wantStderr: "oops\n", wantCode: 3, wantErr: true},
		{name: "timeout", spec: Spec{Shell: "sleep 5", Timeout: 50 * time.Millisecond}, wantErr: true, wantTO: true, wantCode: -1},
		{name: "missing binary", spec: Spec{Argv: []string{"/nonexistent/bin"}}, wantErr: true, wantCode: -1},
		{name: "both set", spec: Spec{Shell: "x", Argv: []string{"y"}}, wantErr: true},
		{name: "empty", spec: Spec{}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := Run(t.Context(), tt.spec)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantTO != errors.Is(err, ErrTimeout) {
				t.Fatalf("timeout = %v, want %v (err %v)", errors.Is(err, ErrTimeout), tt.wantTO, err)
			}
			if tt.name == "dir" {
				// macOS resolves /var to /private/var in pwd output.
				if !strings.HasSuffix(strings.TrimSpace(res.Stdout), strings.TrimPrefix(dir, "/private")) {
					t.Fatalf("stdout = %q, want suffix %q", res.Stdout, dir)
				}
				return
			}
			if res.Stdout != tt.wantStdout {
				t.Errorf("stdout = %q, want %q", res.Stdout, tt.wantStdout)
			}
			if res.Stderr != tt.wantStderr {
				t.Errorf("stderr = %q, want %q", res.Stderr, tt.wantStderr)
			}
			if res.ExitCode != tt.wantCode {
				t.Errorf("exit code = %d, want %d", res.ExitCode, tt.wantCode)
			}
		})
	}
}

func TestRunParentCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Run(ctx, Spec{Shell: "sleep 5"})
	if err == nil || errors.Is(err, ErrTimeout) {
		t.Fatalf("want non-timeout error for cancelled parent, got %v", err)
	}
}

func TestTailBuffer(t *testing.T) {
	b := &tailBuffer{max: 4}
	for _, s := range []string{"ab", "cd", "ef"} {
		if _, err := b.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if got := b.String(); got != "cdef" {
		t.Fatalf("got %q, want cdef", got)
	}
}
