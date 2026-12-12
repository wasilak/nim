package plist

import (
	"bytes"
	"os/exec"
	"reflect"
	"runtime"
	"testing"
	"time"
)

func TestRoundTrip(t *testing.T) {
	in := map[string]any{
		"autohide": true, "tilesize": int64(48), "delay": 0.5, "orientation": "left & <right>",
		"apps": []any{map[string]any{"label": "Safari"}, "x"}, "blob": Data("hi"),
		"when": time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), "empty": map[string]any{}, "none": []any{},
	}
	b, err := Encode(in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip:\n%#v\n%#v\n%s", in, out, b)
	}
}

// TestPlutilAccepts checks the encoder output with macOS plutil when present.
func TestPlutilAccepts(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("plutil is macOS-only")
	}
	b, err := Encode(map[string]any{"a": []any{int64(1), true, Data("x")}})
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("plutil", "-lint", "-")
	cmd.Stdin = bytes.NewReader(b)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("plutil: %v %s", err, out)
	}
}
