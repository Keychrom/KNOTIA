// Package settings persists admin-editable instance configuration in a small
// JSON config file. Environment variables remain the defaults/fallbacks; values
// stored in the config file override them.
package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

const fileVersion = 1

type fileFormat struct {
	Version int               `json:"version"`
	Values  map[string]string `json:"values"`
}

// Store is a thread-safe key/value config store backed by an optional file.
type Store struct {
	path   string
	mu     sync.RWMutex
	values map[string]string
}

// Load reads the config file at path. A missing file is not an error and
// yields an empty store. An empty path creates an in-memory store.
func Load(path string) (*Store, error) {
	s := &Store{path: path, values: make(map[string]string)}
	if path == "" {
		return s, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("settings: read %s: %w", path, err)
	}
	var doc fileFormat
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("settings: decode %s: %w", path, err)
	}
	if doc.Version != 0 && doc.Version != fileVersion {
		return nil, fmt.Errorf("settings: unsupported config version %d in %s", doc.Version, path)
	}
	for k, v := range doc.Values {
		s.values[k] = v
	}
	return s, nil
}

// Path returns the backing file path (empty for in-memory stores).
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// Get returns the stored override for key. ok reports whether the key exists
// in the config file (an empty value is still an explicit override).
func (s *Store) Get(key string) (string, bool) {
	if s == nil {
		return "", false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.values[key]
	return v, ok
}

// All returns a copy of all stored overrides.
func (s *Store) All() map[string]string {
	if s == nil {
		return map[string]string{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.values))
	for k, v := range s.values {
		out[k] = v
	}
	return out
}

// Replace replaces all stored overrides and persists them atomically.
func (s *Store) Replace(values map[string]string) error {
	if s == nil {
		return errors.New("settings: nil store")
	}
	clean := make(map[string]string, len(values))
	for k, v := range values {
		clean[k] = v
	}
	if s.path == "" {
		s.mu.Lock()
		s.values = clean
		s.mu.Unlock()
		return nil
	}
	data, err := json.MarshalIndent(fileFormat{Version: fileVersion, Values: clean}, "", "  ")
	if err != nil {
		return fmt.Errorf("settings: encode: %w", err)
	}
	data = append(data, '\n')
	if dir := filepath.Dir(s.path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("settings: create directory: %w", err)
		}
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("settings: write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("settings: replace %s: %w", s.path, err)
	}
	s.mu.Lock()
	s.values = clean
	s.mu.Unlock()
	return nil
}
