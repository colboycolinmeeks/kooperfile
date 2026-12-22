// Package comments keeps the one-line comments attached to files and
// directories with Alt-C.
//
// Comments are kept in a single JSON file in the config directory, keyed by
// absolute path, rather than in a file in every commented directory.
package comments

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Store is a set of path -> comment pairs backed by a file.
type Store struct {
	mu   sync.Mutex
	path string
	m    map[string]string

	broken error // why the file must not be written, if it must not
}

// Open loads the store at path; a missing file is an empty store. A file
// that is not valid is set aside under another name, so that a later save
// cannot replace it, and reported. The store returned can always be used.
func Open(path string) (*Store, error) {
	s := &Store{path: path, m: map[string]string{}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		s.broken = fmt.Errorf("comments cannot be read: %w", err)
		return s, s.broken
	}
	m, err := parse(data)
	if err == nil {
		s.m = m
		return s, nil
	}
	aside, rerr := setAside(path)
	if rerr != nil {
		s.broken = fmt.Errorf("comments are damaged and cannot be set aside: %w", rerr)
		return s, s.broken
	}
	return s, fmt.Errorf("comments were damaged; the old file is kept as %s", filepath.Base(aside))
}

func parse(data []byte) (map[string]string, error) {
	m := map[string]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil { // the file holds "null"
		m = map[string]string{}
	}
	return m, nil
}

// setAside renames path to the first free "path.damaged-N".
func setAside(path string) (string, error) {
	for i := 1; ; i++ {
		p := fmt.Sprintf("%s.damaged-%d", path, i)
		if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
			return p, os.Rename(path, p)
		} else if err != nil {
			return "", err
		}
	}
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
	defer s.mu.Unlock()
	if text == "" {
		delete(s.m, path)
	} else {
		s.m[path] = text
	}
	return s.save()
}

// Replace swaps in the comments of a backup and saves them. Data that is
// not valid is refused and changes nothing.
func (s *Store) Replace(data []byte) error {
	m, err := parse(data)
	if err != nil {
		return fmt.Errorf("comments in the backup: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m = m
	return s.save()
}

// Move carries comments over when items are renamed or moved. Each pair is
// an old and a new path; the comments of everything inside a folder follow
// it. The pairs apply all at once, so names may be swapped.
func (s *Store) Move(pairs ...[2]string) error {
	to := make(map[string]string, len(pairs))
	for _, p := range pairs {
		to[p[0]] = p[1]
	}
	return s.rekey(func(path, under string) (string, bool) {
		n, ok := to[under]
		return n + path[len(under):], ok
	})
}

// Delete drops the comments of deleted items and everything inside them.
func (s *Store) Delete(paths ...string) error {
	gone := make(map[string]bool, len(paths))
	for _, p := range paths {
		gone[p] = true
	}
	return s.rekey(func(_, under string) (string, bool) { return "", gone[under] })
}

// rekey asks fn about each commented path and then its parent folders,
// nearest first, until fn has an answer: the new path, or "" to drop the
// comment. The store is saved when something changed.
func (s *Store) rekey(fn func(path, under string) (string, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	moved := map[string]string{}
	changed := false
	for path, text := range s.m {
		for under := path; ; {
			if n, ok := fn(path, under); ok {
				delete(s.m, path)
				changed = true
				if n != "" {
					moved[n] = text
				}
				break
			}
			parent := filepath.Dir(under)
			if parent == under {
				break
			}
			under = parent
		}
	}
	if !changed {
		return nil
	}
	for path, text := range moved {
		s.m[path] = text
	}
	return s.save()
}

// save writes the store through a temporary file, so that a crash cannot
// leave half a file. The caller holds the lock.
func (s *Store) save() error {
	if s.broken != nil {
		return s.broken // never replace comments that could not be read
	}
	data, err := json.MarshalIndent(s.m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
