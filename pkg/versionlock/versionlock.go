// Package versionlock reads and writes nim.lock, the record of resolved
// package versions in the dotfiles root. (pkg/lock is the process lock.)
//
// Kinds are either enforced (the locked version is installed when the
// manifest gives none) or recorded (versions are recorded and drift is
// reported, nothing is installed).
package versionlock

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wasilak/nim/pkg/resource"
)

// FileName is the lock file in the dotfiles root.
const FileName = "nim.lock"

// Format version of nim.lock.
const Format = 1

// Modes.
const (
	ModeEnforce = "enforce"
	ModeRecord  = "record"
)

var modes = map[string]string{
	resource.KindNpmPackages:      ModeEnforce,
	resource.KindCargoPackages:    ModeEnforce,
	resource.KindGoPackages:       ModeEnforce,
	resource.KindHomeBrewPackages: ModeRecord,
	resource.KindHomeBrewCasks:    ModeRecord,
	resource.KindAppStoreApps:     ModeRecord,
	// Only repos with lock: true are pinned (others carry MetaNoLock).
	resource.KindGitRepositories:  ModeEnforce,
	resource.KindEditorExtensions: ModeEnforce,
	resource.KindUvTools:          ModeEnforce,
}

// ModeFor returns the lock mode of kind ("" = not locked).
func ModeFor(kind string) string { return modes[kind] }

// Entry is one locked item.
type Entry struct {
	Version  string    `json:"version"`
	Source   string    `json:"source,omitempty"`
	Mode     string    `json:"mode,omitempty"`
	LockedAt time.Time `json:"lockedAt,omitzero"`
	Machine  string    `json:"machine,omitempty"`
}

// ModuleLock pins one git module to a commit.
type ModuleLock struct {
	// Source is the spec.source of the Module manifest.
	Source string `json:"source"`
	// Ref is the spec.ref of the Module manifest ("" = the remote HEAD).
	Ref string `json:"ref,omitempty"`
	// SHA is the commit that the module is checked out at.
	SHA      string    `json:"sha"`
	LockedAt time.Time `json:"lockedAt,omitzero"`
}

// File is the content of nim.lock. Entries are keyed by Kind/Group[Item] and
// Modules by module path ("team.git"); json.Marshal writes map keys sorted,
// which keeps git diffs small.
type File struct {
	Version     int                   `json:"version"`
	GeneratedBy string                `json:"generatedBy,omitempty"`
	Entries     map[string]Entry      `json:"entries"`
	Modules     map[string]ModuleLock `json:"modules,omitempty"`
}

// Path returns the lock path for a dotfiles root.
func Path(dotfilesRoot string) string { return filepath.Join(dotfilesRoot, FileName) }

// Load reads the lock. A missing file returns an empty lock and exists=false.
func Load(path string) (f *File, exists bool, err error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &File{Version: Format, Entries: map[string]Entry{}, Modules: map[string]ModuleLock{}}, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("reading %s: %w", path, err)
	}
	f = &File{}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, true, fmt.Errorf("parsing %s: %w", path, err)
	}
	if f.Version != Format {
		return nil, true, fmt.Errorf("%s: unsupported format version %d", path, f.Version)
	}
	if f.Entries == nil {
		f.Entries = map[string]Entry{}
	}
	if f.Modules == nil {
		f.Modules = map[string]ModuleLock{}
	}
	return f, true, nil
}

// Save writes the lock atomically (temp file + rename).
func (f *File) Save(path string) error {
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding lock: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(filepath.Dir(path), FileName+".*.tmp")
	if err != nil {
		return fmt.Errorf("creating temp lock: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return fmt.Errorf("writing lock: %w", err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("closing lock: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("replacing lock: %w", err)
	}
	return nil
}

// Set records version for id. It reports whether the entry changed.
func (f *File) Set(id, kind, version, machine string, now time.Time) bool {
	old, ok := f.Entries[id]
	if ok && old.Version == version {
		return false
	}
	e := Entry{Version: version, Source: kind, LockedAt: now.UTC(), Machine: machine}
	if ModeFor(kind) == ModeRecord {
		e.Mode = ModeRecord
	}
	f.Entries[id] = e
	return true
}
