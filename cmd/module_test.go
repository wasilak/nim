package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wasilak/nim/pkg/engine"
)

// captureOut runs fn and returns what it wrote to stdout.
func captureOut(t *testing.T, fn func() error) (string, error) {
	t.Helper()
	old := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		_, _ = io.Copy(&buf, r)
		done <- buf.String()
	}()
	runErr := fn()
	_ = w.Close()
	os.Stdout = old
	return <-done, runErr
}

// moduleHome sets up a temp HOME whose dotfiles root declares one git module
// served by a local repository. It returns the repo helper and the lock path.
type moduleRepo struct {
	t    *testing.T
	dir  string
	root string
}

func (r *moduleRepo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *moduleRepo) commit(msg, content string) string {
	r.t.Helper()
	p := filepath.Join(r.dir, "certs", "resources", "tools.yaml")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-A")
	r.git("commit", "--quiet", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

func brewYAML(item string) string {
	return "apiVersion: github.com/wasilak/nim/v1\nkind: HomeBrewPackages\nmetadata:\n  name: tools\nspec:\n  formulae:\n    - name: " + item + "\n"
}

func newModuleRepo(t *testing.T) *moduleRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("NIM_NAMESPACE", "")
	r := &moduleRepo{t: t, dir: t.TempDir(), root: filepath.Join(home, ".config", "nim")}
	r.git("init", "--quiet", "-b", "main")

	res := filepath.Join(r.root, "resources")
	if err := os.MkdirAll(res, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: corp-certs\nspec:\n  source: git::file://" + r.dir + "//certs\n" +
		"---\n"
	manifest = strings.TrimSuffix(manifest, "---\n")
	if err := os.WriteFile(filepath.Join(res, "certs.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	local := "apiVersion: github.com/wasilak/nim/v1\nkind: Module\nmetadata:\n  name: mine\nspec:\n  source: path:modules/mine\n"
	if err := os.WriteFile(filepath.Join(res, "mine.yaml"), []byte(local), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(r.root, "modules", "mine", "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *moduleRepo) lock() string {
	b, _ := os.ReadFile(filepath.Join(r.root, "nim.lock"))
	return string(b)
}

func listJSON(t *testing.T) []engine.ModuleInfo {
	t.Helper()
	out, err := captureOut(t, func() error { return runModuleList(t.Context(), "json") })
	if err != nil {
		t.Fatal(err)
	}
	var infos []engine.ModuleInfo
	if err := json.Unmarshal([]byte(out), &infos); err != nil {
		t.Fatalf("list output is not JSON: %v\n%s", err, out)
	}
	return infos
}

func TestModuleListUpdatePull(t *testing.T) {
	repo := newModuleRepo(t)
	sha1 := repo.commit("add openssl", brewYAML("openssl"))

	// Not pinned yet: listed, but without a commit, and list wrote nothing.
	infos := listJSON(t)
	if len(infos) != 2 || infos[0].Address != "module.corp-certs" || infos[0].SHA != "" || infos[1].Address != "module.mine" || !infos[1].Local {
		t.Fatalf("list before pinning = %+v", infos)
	}
	if repo.lock() != "" {
		t.Fatalf("module list wrote nim.lock:\n%s", repo.lock())
	}

	// update pins it (and skips the local module).
	out, err := captureOut(t, func() error { return runModuleUpdate(t.Context(), nil, "") })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "module.corp-certs: pinned at "+sha1[:7]) || !strings.Contains(out, "module.mine: local, skipped") {
		t.Fatalf("update output:\n%s", out)
	}
	infos = listJSON(t)
	if infos[0].SHA != sha1 || !infos[0].Cached || infos[0].Replaced {
		t.Fatalf("list after pinning = %+v", infos[0])
	}

	// The remote moves on: update shows the new commits and moves the pin.
	sha2 := repo.commit("add curl", brewYAML("curl"))
	out, err = captureOut(t, func() error { return runModuleUpdate(t.Context(), []string{"module.corp-certs"}, "") })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, sha1[:7]+" -> "+sha2[:7]) || !strings.Contains(out, "add curl") {
		t.Fatalf("update output:\n%s", out)
	}
	if got := listJSON(t)[0].SHA; got != sha2 {
		t.Fatalf("pinned %s, want %s", got, sha2)
	}
	out, _ = captureOut(t, func() error { return runModuleUpdate(t.Context(), []string{"corp-certs"}, "") })
	if !strings.Contains(out, "up to date at "+sha2[:7]) {
		t.Fatalf("second update output:\n%s", out)
	}

	// pull on a fresh machine: lock present, cache empty. It fetches and
	// leaves nim.lock alone, and works without the remote.
	before := repo.lock()
	if err := os.RemoveAll(filepath.Join(filepath.Dir(filepath.Dir(repo.root)), ".nim", "modules")); err != nil {
		t.Fatal(err)
	}
	if listJSON(t)[0].Cached {
		t.Fatal("cache should be empty")
	}
	out, err = captureOut(t, func() error { return pullModules(t.Context()) })
	if err != nil || !strings.Contains(out, "module.corp-certs at "+sha2[:7]) {
		t.Fatalf("pull = %v\n%s", err, out)
	}
	if !listJSON(t)[0].Cached {
		t.Error("pull did not fill the cache")
	}
	if repo.lock() != before {
		t.Errorf("pull changed nim.lock:\n%s\nwas:\n%s", repo.lock(), before)
	}
}

func TestModuleUpdateUnknownModule(t *testing.T) {
	newModuleRepo(t).commit("one", brewYAML("openssl"))
	_, err := captureOut(t, func() error { return runModuleUpdate(t.Context(), []string{"nope"}, "") })
	if err == nil || !strings.Contains(err.Error(), `no module "nope"`) {
		t.Fatalf("error = %v", err)
	}
	if _, err := captureOut(t, func() error { return runModuleUpdate(t.Context(), nil, "yaml") }); err == nil {
		t.Error("expected an --output error")
	}
}

func TestPullModulesNeedsPin(t *testing.T) {
	newModuleRepo(t).commit("one", brewYAML("openssl"))
	_, err := captureOut(t, func() error { return pullModules(t.Context()) })
	if err == nil {
		t.Fatal("pull must report a module that nim.lock does not pin")
	}
}

func TestModuleListShowsReplace(t *testing.T) {
	repo := newModuleRepo(t)
	repo.commit("one", brewYAML("openssl"))
	dev := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dev, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(filepath.Dir(filepath.Dir(repo.root)), ".nim")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	y := "modules:\n  replace:\n    corp-certs: " + dev + "\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(y), 0o644); err != nil {
		t.Fatal(err)
	}

	infos := listJSON(t)
	if !infos[0].Replaced || infos[0].ReplacedBy != dev || infos[0].SHA != "" || infos[1].Replaced {
		t.Fatalf("list = %+v", infos)
	}
	out, err := captureOut(t, func() error { return runModuleList(t.Context(), "") })
	if err != nil || !strings.Contains(out, "yes ("+dev+")") {
		t.Fatalf("plain list = %v\n%s", err, out)
	}
}
