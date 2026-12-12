package capture

import "fmt"

// prepareTemplate handles templated and generated files (task 15).
func prepareTemplate(in Input, _ []byte) (*Result, error) {
	return nil, fmt.Errorf("%s: %w: templated sources are not supported yet", in.ID, ErrNotCapturable)
}
