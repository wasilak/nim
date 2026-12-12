package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/cmdutil"
)

func TestLockVerifyExitCodes(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("NIM_NAMESPACE", "")
	t.Setenv("NIM_PROFILE", "")
	root := filepath.Join(home, ".config", "nim")
	if err := os.MkdirAll(filepath.Join(root, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: NpmPackages\nmetadata:\n  name: dev\nspec:\n  packages:\n    - name: typescript\n"
	if err := os.WriteFile(filepath.Join(root, "resources", "npm.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	installed := "5.9.3"
	orig := cmdutil.RunSimpleFn
	t.Cleanup(func() { cmdutil.RunSimpleFn = orig })
	cmdutil.RunSimpleFn = func(_ context.Context, name string, args ...string) (string, string, error) {
		if name == "npm" && strings.Join(args, " ") == "list -g --depth=0 --json" {
			return `{"dependencies":{"typescript":{"version":"` + installed + `"}}}`, "", nil
		}
		return "", "", errors.New("unexpected")
	}

	if err := runLockVerify(t.Context()); err == nil {
		t.Fatal("verify without nim.lock must fail")
	}
	if err := runLockRefresh(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if err := runLockVerify(t.Context()); err != nil {
		t.Fatalf("matching versions: %v", err)
	}
	installed = "5.9.4"
	err := runLockVerify(t.Context())
	var ee *exitError
	if !errors.As(err, &ee) || ee.code != 2 {
		t.Fatalf("mismatch must exit 2, got %v", err)
	}
}
