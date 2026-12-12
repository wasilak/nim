package tmplmap

import (
	"strings"
	"testing"
	"text/template"
)

// describe renders segments as kind:"output" for compact assertions.
func describe(r *Rendered) string {
	var parts []string
	for _, s := range r.Segments {
		k := "T"
		if s.Kind == Action {
			k = "A"
		}
		parts = append(parts, k+":"+strings.ReplaceAll(r.Output[s.OutStart:s.OutEnd], "\n", `\n`))
	}
	return strings.Join(parts, " | ")
}

func TestRender(t *testing.T) {
	data := map[string]any{"Values": map[string]any{"editor": "nvim", "items": []any{"a", "b"}}, "Private": true}
	tests := []struct {
		name, src, want string
	}{
		{"plain", "hello\n", `T:hello\n`},
		{"action", "editor={{ .Values.editor }}\nend\n", `T:editor= | A:nvim | T:\nend\n`},
		{"trim", "a\n{{- .Values.editor -}}\nb", `T:a | A:nvim | T:b`},
		{"variable kept", "{{- $p := .Private -}}\nx={{ if $p }}yes{{ end }}\n", `T:x= | T:yes | T:\n`},
		{"if else", "{{ if not .Private }}work\n{{ else }}home\n{{ end }}tail\n", `T:home\n | T:tail\n`},
		{"range is one action", "{{ range .Values.items }}- {{ . }}\n{{ end }}", `A:- a\n- b\n`},
		{"with", "{{ with .Values.editor }}ed={{ . }}{{ end }}", `T:ed= | A:nvim`},
		{"func", `{{ "x" | upper }}`, `A:X`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Render("t", tt.src, template.FuncMap{"upper": strings.ToUpper}, data)
			if err != nil {
				t.Fatal(err)
			}
			if got := describe(r); got != tt.want {
				t.Fatalf("got  %s\nwant %s", got, tt.want)
			}
			// Text segments must match the source exactly at SrcPos.
			for _, s := range r.Segments {
				if s.Kind == Text {
					text := r.Output[s.OutStart:s.OutEnd]
					if tt.src[s.SrcPos:s.SrcPos+len(text)] != text {
						t.Fatalf("segment %+v not found at its source position", s)
					}
				}
			}
			plain, _ := template.New("p").Funcs(template.FuncMap{"upper": strings.ToUpper}).Parse(tt.src)
			var b strings.Builder
			_ = plain.Execute(&b, data)
			if b.String() != r.Output {
				t.Fatalf("instrumented output %q differs from plain %q", r.Output, b.String())
			}
		})
	}
}

func TestActionLineAndSource(t *testing.T) {
	src := "line1\nline2 {{ .Values.editor }}\n"
	r, err := Render("t", src, nil, map[string]any{"Values": map[string]any{"editor": "vim"}})
	if err != nil {
		t.Fatal(err)
	}
	a := r.Segments[1]
	if a.Kind != Action || a.Line != 2 || a.Source != "{{ .Values.editor }}" {
		t.Fatalf("action = %+v", a)
	}
	if got := r.SegmentsIn(a.OutStart, a.OutStart); len(got) != 2 {
		t.Fatalf("SegmentsIn boundary = %+v", got)
	}
}

func TestValuesKey(t *testing.T) {
	for in, want := range map[string]string{
		"{{ .Values.editor }}":      "editor",
		"{{- .Values.a.b -}}":       "a.b",
		"{{ .Values.x | quote }}":   "",
		"{{ .Env.HOME }}":           "",
		"{{ index .Values \"x\" }}": "",
	} {
		if got := ValuesKey(in); got != want {
			t.Errorf("ValuesKey(%q) = %q, want %q", in, got, want)
		}
	}
}
