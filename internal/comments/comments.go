// Package comments keeps the one-line comments attached to files and
// directories with Alt-C.
//
// Comments are kept in a single JSON file in the config directory, keyed by
// absolute path, rather than in a file in every commented directory.
package comments

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Store is a set of path -> comment pairs backed by a file.
type Store struct {
	mu   sync.Mutex
	path string
	m    map[string]string
}

// Open loads the store at path; a missing file is an empty store.
func Open(path string) *Store {
	s := &Store{path: path, m: map[string]string{}}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &s.m)
	}
	return s
}

// Get returns the comment for path.
func (s *Store) Get(path string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.m[path]
}

// Set changes (or with an empty text, removes) the comment for path and
// saves the store.
func (s *Store) Set(path, text string) error {
	s.mu.Lock()
	if text == "" {
		delete(s.m, path)
	} else {
		s.m[path] = text
	}
	s.mu.Unlock()
	return s.save()
}

// Move carries a comment over when a file is renamed or moved.
func (s *Store) Move(from, to string) {
	s.mu.Lock()
	c, ok := s.m[from]
	if ok {
		delete(s.m, from)
		s.m[to] = c
	}
	s.mu.Unlock()
	if ok {
		_ = s.save()
	}
}

func (s *Store) save() error {
	s.mu.Lock()
	data, err := json.MarshalIndent(s.m, "", "  ")
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}
