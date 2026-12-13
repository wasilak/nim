package cmd

import (
	"fmt"
	"strings"

	"github.com/wasilak/nim/pkg/output"
)

// checkOutputFlag rejects an unknown --output value, so a typo does not
// silently fall back to plain text. An empty value means the default.
func checkOutputFlag(value string, allowed ...output.Format) error {
	if value == "" {
		return nil
	}
	names := make([]string, len(allowed))
	for i, f := range allowed {
		if output.Format(value) == f {
			return nil
		}
		names[i] = string(f)
	}
	return fmt.Errorf("invalid --output %q: use %s", value, strings.Join(names, ", "))
}
