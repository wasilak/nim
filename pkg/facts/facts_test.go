package facts

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeRunner answers built-in collector commands from a table.
func fakeRunner(outputs map[string]string) Runner {
	return func(ctx context.Context, argv ...string) (string, error) {
		key := strings.Join(argv, " ")
		if key == "sleep" {
			<-ctx.Done()
			return "", ctx.Err()
		}
		out, ok := outputs[key]
		if !ok {
			return "", errors.New("not found")
		}
		return out, nil
	}
}

var darwinOutputs = map[string]string{
	"sw_vers -productVersion":              "27.2.1",
	"sw_vers -buildVersion":                "27C55",
	"sysctl -n hw.model":                   "Mac15,7",
	"pmset -g batt":                        "Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t74%",
	"profiles status -type enrollment":     "Enrolled via DEP: Yes\nMDM enrollment: Yes (User Approved)\nMDM server: https://mdm.stepstone.example/mdm",
	"brew --prefix":                        "/opt/homebrew",
	"ioreg -c IOPlatformExpertDevice -d 2": "    \"IOPlatformSerialNumber\" = \"ABC123\"",
	"ipconfig getsummary en0":              "  SSID : home-wifi\n  BSSID : x",
}

func TestCollectDarwin(t *testing.T) {
	f := Collect(t.Context(), Options{GOOS: "darwin", Run: fakeRunner(darwinOutputs)})
	want := map[string]any{
		"os.name":          "darwin",
		"os.version":       "27.2.1",
		"os.build":         "27C55",
		"hardware.model":   "Mac15,7",
		"hardware.chassis": "laptop",
		"mdm.enrolled":     true,
		"mdm.server":       "https://mdm.stepstone.example/mdm",
		"brew.prefix":      "/opt/homebrew",
	}
	for k, v := range want {
		if got, ok := f.Get(k); !ok || got != v {
			t.Errorf("%s = %v (%v), want %v", k, got, ok, v)
		}
	}
	for _, private := range []string{"hardware.serial", "network.ssid"} {
		if _, ok := f.Get(private); ok {
			t.Errorf("%s collected without opt-in", private)
		}
	}
	if _, ok := f.Get("hostname"); !ok {
		t.Error("hostname missing")
	}

	f = Collect(t.Context(), Options{GOOS: "darwin", Run: fakeRunner(darwinOutputs), Collect: []string{OptSerial, OptSSID}})
	if v, _ := f.Get("hardware.serial"); v != "ABC123" {
		t.Errorf("serial = %v", v)
	}
	if v, _ := f.Get("network.ssid"); v != "home-wifi" {
		t.Errorf("ssid = %v", v)
	}
}

func TestCollectFailsSoftWithTimeout(t *testing.T) {
	start := time.Now()
	run := func(ctx context.Context, argv ...string) (string, error) {
		<-ctx.Done() // every command hangs
		return "", ctx.Err()
	}
	f := Collect(t.Context(), Options{GOOS: "darwin", Run: run, Timeout: 50 * time.Millisecond})
	if time.Since(start) > time.Second {
		t.Fatal("collectors must run in parallel with a timeout")
	}
	if _, ok := f.Get("os.version"); ok {
		t.Fatal("failed collector must leave the fact out")
	}
	if v, _ := f.Get("os.name"); v != "darwin" {
		t.Fatal("local facts must still be set")
	}
}

func TestCustomFacts(t *testing.T) {
	dir := t.TempDir()
	team := filepath.Join(dir, "team")
	if err := os.WriteFile(team, []byte("observability\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	custom := []Custom{
		{Name: "isPrivate", Command: "test -d " + dir, Type: "bool"},
		{Name: "isWork", Command: "false", Type: "bool"},
		{Name: "team", File: team},
		{Name: "hasMarker", File: filepath.Join(dir, "missing"), Type: "bool"},
		{Name: "cores", Command: "echo 8", Type: "int"},
	}
	for _, c := range custom {
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	}
	f := Collect(t.Context(), Options{GOOS: "linux", Run: fakeRunner(nil), Custom: custom})
	want := map[string]any{"custom.isPrivate": true, "custom.isWork": false, "custom.team": "observability", "custom.hasMarker": false, "custom.cores": 8}
	for k, v := range want {
		if got, _ := f.Get(k); got != v {
			t.Errorf("%s = %v, want %v", k, got, v)
		}
	}
	for _, bad := range []Custom{{Name: "a.b", File: "x"}, {Name: "x"}, {Name: "x", File: "a", Command: "b"}, {Name: "x", File: "a", Type: "float"}} {
		if bad.Validate() == nil {
			t.Errorf("%+v must be invalid", bad)
		}
	}
}

func TestSetFacts(t *testing.T) {
	set := map[string]any{
		"role":   "homelab",
		"cores":  8,
		"team":   "set wins",
		"office": map[string]any{"city": "Warsaw"},
	}
	if err := ValidateSet(set); err != nil {
		t.Fatal(err)
	}
	custom := []Custom{{Name: "team", Command: "echo computed"}}
	f := Collect(t.Context(), Options{GOOS: "linux", Run: fakeRunner(nil), Custom: custom, Set: set})
	want := map[string]any{"custom.role": "homelab", "custom.cores": 8, "custom.team": "set wins", "custom.office.city": "Warsaw"}
	for k, v := range want {
		if got, _ := f.Get(k); got != v {
			t.Errorf("%s = %v, want %v", k, got, v)
		}
	}
	for _, bad := range []string{"", "a.b", "a b"} {
		if ValidateSet(map[string]any{bad: 1}) == nil {
			t.Errorf("name %q must be invalid", bad)
		}
	}
}

func TestGetSetFlatten(t *testing.T) {
	f := Facts{}
	f.Set("os.name", "darwin")
	f.Set("arch", "arm64")
	if v, ok := f.Get("os.name"); !ok || v != "darwin" {
		t.Fatal("Get nested")
	}
	if _, ok := f.Get("os.name.x"); ok {
		t.Fatal("Get past a leaf must fail")
	}
	if got := strings.Join(f.Keys(), ","); got != "arch,os.name" {
		t.Fatalf("Keys = %s", got)
	}
}
