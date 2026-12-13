package cmd

import (
	"testing"

	"github.com/wasilak/nim/pkg/output"
)

func TestCheckOutputFlag(t *testing.T) {
	all := []output.Format{output.FormatPlain, output.FormatTree, output.FormatJSON}
	tests := []struct {
		value   string
		allowed []output.Format
		wantErr bool
	}{
		{"", all, false},
		{"json", all, false},
		{"tree", all, false},
		{"yamlx", all, true},
		{"tree", []output.Format{output.FormatPlain, output.FormatJSON}, true},
	}
	for _, tt := range tests {
		if err := checkOutputFlag(tt.value, tt.allowed...); (err != nil) != tt.wantErr {
			t.Errorf("checkOutputFlag(%q) error = %v, wantErr %v", tt.value, err, tt.wantErr)
		}
	}
}
