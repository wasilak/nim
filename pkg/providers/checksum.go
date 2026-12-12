package providers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/wasilak/nim/pkg/resource"
	"github.com/wasilak/nim/pkg/textregion"
)

// FileChecksum returns the hex SHA-256 of the file at path. When the file
// has ignore markers, region bodies and ignore-lines are masked first, so
// local edits inside them do not change the checksum. Invalid markers fall
// back to the raw content.
func FileChecksum(path string, markers textregion.Markers) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", path, err)
	}
	return ContentChecksum(data, markers), nil
}

// ContentChecksum is FileChecksum for content already in memory.
func ContentChecksum(data []byte, markers textregion.Markers) string {
	if masked, err := textregion.Mask(data, markers); err == nil {
		data = masked
	}
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// ResolveMarkers applies the item's spec-level override on top of the
// global markers.
func ResolveMarkers(fe *resource.FileItemExtra, global textregion.Markers) textregion.Markers {
	if fe == nil {
		return global
	}
	return fe.IgnoreMarkers.Overlay(global)
}
