package textregion

import (
	"errors"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	m := DefaultMarkers()
	tests := []struct {
		name        string
		in          string
		wantRegions []Region
		wantLines   []int
		wantErrLine int // 0 = no error
	}{
		{"none", "a\nb\n", nil, nil, 0},
		{"balanced", "a\n# nim:ignore-start\nx\n# nim:ignore-end\nb\n", []Region{{StartLine: 1, EndLine: 3}}, nil, 0},
		{"empty region", "# nim:ignore-start\n# nim:ignore-end\n", []Region{{StartLine: 0, EndLine: 1}}, nil, 0},
		{"label", "// nim:ignore-start gpg\nx\n// nim:ignore-end\n", []Region{{Label: "gpg", StartLine: 0, EndLine: 2}}, nil, 0},
		{"html closer is not a label", "<!-- nim:ignore-start -->\nx\n<!-- nim:ignore-end -->\n", []Region{{StartLine: 0, EndLine: 2}}, nil, 0},
		{"eof without newline", "# nim:ignore-start\nx\n# nim:ignore-end", []Region{{StartLine: 0, EndLine: 2}}, nil, 0},
		{"crlf", "a\r\n# nim:ignore-start gpg\r\nx\r\n# nim:ignore-end\r\n", []Region{{Label: "gpg", StartLine: 1, EndLine: 3}}, nil, 0},
		{"ignore-line", "a\nTOKEN=1 # nim:ignore-line\nb\n", nil, []int{1}, 0},
		{"nested", "# nim:ignore-start\n# nim:ignore-start\n# nim:ignore-end\n", nil, nil, 2},
		{"end without start", "a\n# nim:ignore-end\n", nil, nil, 2},
		{"start without end", "a\n# nim:ignore-start\nb\n", nil, nil, 2},
		{"ignore-line inside region", "# nim:ignore-start\nx # nim:ignore-line\n# nim:ignore-end\n", nil, nil, 2},
		{"two markers on a line", "# nim:ignore-start nim:ignore-end\n", nil, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := Parse([]byte(tt.in), m)
			if tt.wantErrLine != 0 {
				var me *MarkerError
				if !errors.As(err, &me) || me.Line != tt.wantErrLine {
					t.Fatalf("err = %v, want MarkerError at line %d", err, tt.wantErrLine)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Regions) != len(tt.wantRegions) {
				t.Fatalf("regions = %+v, want %+v", p.Regions, tt.wantRegions)
			}
			for i := range tt.wantRegions {
				if p.Regions[i] != tt.wantRegions[i] {
					t.Errorf("region %d = %+v, want %+v", i, p.Regions[i], tt.wantRegions[i])
				}
			}
			if len(p.IgnoreLines) != len(tt.wantLines) {
				t.Fatalf("ignore lines = %v, want %v", p.IgnoreLines, tt.wantLines)
			}
			if strings.Join(p.Lines, "\n") != tt.in {
				t.Fatal("Lines do not round-trip")
			}
		})
	}
}

func TestMerge(t *testing.T) {
	m := DefaultMarkers()
	tests := []struct {
		name         string
		src, dst     string
		want         string
		wantWarnings int
		wantErr      bool
	}{
		{"no markers", "a\nb\n", "zzz", "a\nb\n", 0, false},
		{"keeps dest region body", "a\n# nim:ignore-start\nseed\n# nim:ignore-end\nb\n", "a\n# nim:ignore-start\nlocal1\nlocal2\n# nim:ignore-end\nb\n",
			"a\n# nim:ignore-start\nlocal1\nlocal2\n# nim:ignore-end\nb\n", 0, false},
		{"source change outside region wins", "A\n# nim:ignore-start\n# nim:ignore-end\nB\n", "a\n# nim:ignore-start\nlocal\n# nim:ignore-end\nb\n",
			"A\n# nim:ignore-start\nlocal\n# nim:ignore-end\nB\n", 0, false},
		{"empty dest region", "# nim:ignore-start\nseed\n# nim:ignore-end\n", "# nim:ignore-start\n# nim:ignore-end\n", "# nim:ignore-start\n# nim:ignore-end\n", 0, false},
		{"labels reordered", "# nim:ignore-start a\n# nim:ignore-end\n# nim:ignore-start b\n# nim:ignore-end\n",
			"# nim:ignore-start b\nB\n# nim:ignore-end\n# nim:ignore-start a\nA\n# nim:ignore-end\n",
			"# nim:ignore-start a\nA\n# nim:ignore-end\n# nim:ignore-start b\nB\n# nim:ignore-end\n", 0, false},
		{"missing dest region keeps source", "# nim:ignore-start\nseed\n# nim:ignore-end\n# nim:ignore-start\nseed2\n# nim:ignore-end\n",
			"# nim:ignore-start\nlocal\n# nim:ignore-end\n",
			"# nim:ignore-start\nlocal\n# nim:ignore-end\n# nim:ignore-start\nseed2\n# nim:ignore-end\n", 1, false},
		{"ignore-line", "a\nTOKEN=x # nim:ignore-line\nb\n", "a\nTOKEN=secret # nim:ignore-line\nb\n", "a\nTOKEN=secret # nim:ignore-line\nb\n", 0, false},
		{"ignore-line count mismatch", "L1 # nim:ignore-line\nL2 # nim:ignore-line\n", "D1 # nim:ignore-line\n", "D1 # nim:ignore-line\nL2 # nim:ignore-line\n", 1, false},
		{"broken dest is a warning", "# nim:ignore-start\nseed\n# nim:ignore-end\n", "# nim:ignore-start\nlocal\n", "# nim:ignore-start\nseed\n# nim:ignore-end\n", 1, false},
		{"broken source is an error", "# nim:ignore-start\n", "", "", 0, true},
		{"crlf preserved", "a\r\n# nim:ignore-start\r\n# nim:ignore-end\r\n", "a\r\n# nim:ignore-start\r\nlocal\r\n# nim:ignore-end\r\n",
			"a\r\n# nim:ignore-start\r\nlocal\r\n# nim:ignore-end\r\n", 0, false},
		{"eof without newline", "# nim:ignore-start\n# nim:ignore-end", "# nim:ignore-start\nx\n# nim:ignore-end", "# nim:ignore-start\nx\n# nim:ignore-end", 0, false},
		{"binary dest skipped", "# nim:ignore-start\n# nim:ignore-end\n", "\x00bin", "# nim:ignore-start\n# nim:ignore-end\n", 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, warnings, err := Merge([]byte(tt.src), []byte(tt.dst), m)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v", err)
			}
			if tt.wantErr {
				return
			}
			if string(got) != tt.want {
				t.Fatalf("merged =\n%q\nwant\n%q", got, tt.want)
			}
			if len(warnings) != tt.wantWarnings {
				t.Fatalf("warnings = %v, want %d", warnings, tt.wantWarnings)
			}
		})
	}
}

func TestMergeDisabledAndCustom(t *testing.T) {
	src := "# nim:ignore-start\nseed\n# nim:ignore-end\n"
	dst := "# nim:ignore-start\nlocal\n# nim:ignore-end\n"
	got, _, err := Merge([]byte(src), []byte(dst), Markers{Disabled: true})
	if err != nil || string(got) != src {
		t.Fatalf("disabled: %q %v", got, err)
	}
	custom := Markers{Start: ">>> local", End: "<<< local", Line: "@local"}
	got, _, err = Merge([]byte("a\n# >>> local\n# <<< local\n"), []byte("a\n# >>> local\nmine\n# <<< local\n"), custom)
	if err != nil || string(got) != "a\n# >>> local\nmine\n# <<< local\n" {
		t.Fatalf("custom: %q %v", got, err)
	}
}

func TestMask(t *testing.T) {
	m := DefaultMarkers()
	a, err := Mask([]byte("x\n# nim:ignore-start\none\n# nim:ignore-end\nT=1 # nim:ignore-line\n"), m)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Mask([]byte("x\n# nim:ignore-start\ntwo\nthree\n# nim:ignore-end\nT=2 # nim:ignore-line\n"), m)
	if string(a) != string(b) {
		t.Fatalf("masks differ:\n%q\n%q", a, b)
	}
	c, _ := Mask([]byte("y\n# nim:ignore-start\none\n# nim:ignore-end\nT=1 # nim:ignore-line\n"), m)
	if string(a) == string(c) {
		t.Fatal("change outside regions must change the mask")
	}
	if _, err := Mask([]byte("# nim:ignore-start\n"), m); err == nil {
		t.Fatal("broken markers must fail")
	}
}

func TestCountAndValidate(t *testing.T) {
	m := DefaultMarkers()
	if r, l := Count([]byte("# nim:ignore-start\n# nim:ignore-end\nx # nim:ignore-line\n"), m); r != 1 || l != 1 {
		t.Fatalf("Count = %d, %d", r, l)
	}
	for _, bad := range []Markers{{Start: "a", End: "a", Line: "b"}, {Start: "", End: "b", Line: "c"}} {
		if bad.Validate() == nil {
			t.Errorf("%+v must be invalid", bad)
		}
	}
	if (Markers{Disabled: true}).Validate() != nil || m.Validate() != nil {
		t.Fatal("valid markers rejected")
	}
}
