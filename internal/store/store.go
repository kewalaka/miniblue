package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// SchemaVersion is the persisted snapshot format version. Bump whenever key
// layouts or stored document encodings change incompatibly.
const SchemaVersion = 2

// KV is one persisted key and its raw JSON value.
type KV struct {
	Key   string
	Value []byte
}

type snapshot struct {
	SchemaVersion int                        `json:"schemaVersion"`
	Entries       map[string]json.RawMessage `json:"entries"`
}

// Store is the single file-backed key-value store for emulator state.
// Every mutating operation updates the in-memory map and atomically replaces
// the snapshot file under the write mutex.
type Store struct {
	mu   sync.RWMutex
	path string
	data map[string][]byte
}

// Open loads or initializes the state file at path, verifying SchemaVersion
// and cleaning up any leftover sibling temporary file from an interrupted run.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("store: state file path is required")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("store %s: create state directory: %w", path, err)
	}
	if err := os.Remove(path + ".tmp"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("store %s: remove stale temp file: %w", path, err)
	}

	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		s := &Store{
			path: path,
			data: make(map[string][]byte),
		}
		if err := s.persistLocked(); err != nil {
			return nil, err
		}
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store %s: read state file: %w", path, err)
	}

	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		if err == nil {
			err = errors.New("expected JSON object")
		}
		return nil, fmt.Errorf("store %s: corrupt state file: %w", path, err)
	}

	verRaw, hasVer := top["schemaVersion"]
	if !hasVer {
		if legacy, ok := top["meta:schema"]; ok {
			return nil, fmt.Errorf("store %s: schemaVersion %s is incompatible with supported version %d; delete %s and restart", path, strings.TrimSpace(string(legacy)), SchemaVersion, path)
		}
		return nil, fmt.Errorf("store %s: missing schemaVersion (expected %d); delete %s and restart", path, SchemaVersion, path)
	}
	var gotVer int
	if err := json.Unmarshal(verRaw, &gotVer); err != nil {
		return nil, fmt.Errorf("store %s: invalid schemaVersion %s: %w; delete %s and restart", path, strings.TrimSpace(string(verRaw)), err, path)
	}
	if gotVer != SchemaVersion {
		return nil, fmt.Errorf("store %s: schemaVersion %d is incompatible with supported version %d; delete %s and restart", path, gotVer, SchemaVersion, path)
	}

	data := make(map[string][]byte)
	if entriesRaw, ok := top["entries"]; ok && strings.TrimSpace(string(entriesRaw)) != "null" {
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(entriesRaw, &entries); err != nil {
			return nil, fmt.Errorf("store %s: corrupt entries: %w", path, err)
		}
		for k, v := range entries {
			if !json.Valid(v) {
				return nil, fmt.Errorf("store %s: invalid JSON entry %q", path, k)
			}
			data[k] = append([]byte(nil), v...)
		}
	}

	return &Store{
		path: path,
		data: data,
	}, nil
}

// Lookup returns a defensive copy of the raw JSON bytes stored at key.
func (s *Store) Lookup(key string) ([]byte, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.data[key]
	if !ok {
		return nil, false, nil
	}
	return append([]byte(nil), v...), true, nil
}

// Put JSON-encodes value, updates key in memory, and atomically persists the
// full snapshot to disk. On persistence failure the in-memory state rolls back.
func (s *Store) Put(key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("store: marshal %q: %w", key, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	prev, hadPrev := s.data[key]
	s.data[key] = raw
	if err := s.persistLocked(); err != nil {
		if hadPrev {
			s.data[key] = prev
		} else {
			delete(s.data, key)
		}
		return err
	}
	return nil
}

// Remove deletes key if present and atomically persists the updated snapshot.
func (s *Store) Remove(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev, ok := s.data[key]
	if !ok {
		return false, nil
	}
	delete(s.data, key)
	if err := s.persistLocked(); err != nil {
		s.data[key] = prev
		return false, err
	}
	return true, nil
}

// Scan returns all entries whose key begins with prefix, sorted by key.
func (s *Store) Scan(prefix string) ([]KV, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]KV, 0)
	for k, v := range s.data {
		if strings.HasPrefix(k, prefix) {
			out = append(out, KV{
				Key:   k,
				Value: append([]byte(nil), v...),
			})
		}
	}
	slices.SortFunc(out, func(a, b KV) int {
		return strings.Compare(a.Key, b.Key)
	})
	return out, nil
}

// RemovePrefix deletes all entries whose key begins with prefix and atomically
// persists the updated snapshot.
func (s *Store) RemovePrefix(prefix string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed map[string][]byte
	for k, v := range s.data {
		if strings.HasPrefix(k, prefix) {
			if removed == nil {
				removed = make(map[string][]byte)
			}
			removed[k] = v
			delete(s.data, k)
		}
	}
	if len(removed) == 0 {
		return 0, nil
	}
	if err := s.persistLocked(); err != nil {
		for k, v := range removed {
			s.data[k] = v
		}
		return 0, err
	}
	return len(removed), nil
}

// Clear removes every entry while preserving the schemaVersion stamp on disk.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.data
	s.data = make(map[string][]byte)
	if err := s.persistLocked(); err != nil {
		s.data = prev
		return err
	}
	return nil
}

func (s *Store) persistLocked() error {
	entries := make(map[string]json.RawMessage, len(s.data))
	for k, v := range s.data {
		entries[k] = json.RawMessage(v)
	}
	raw, err := json.Marshal(snapshot{
		SchemaVersion: SchemaVersion,
		Entries:       entries,
	})
	if err != nil {
		return fmt.Errorf("store %s: encode snapshot: %w", s.path, err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("store %s: create state directory: %w", s.path, err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store %s: write temp snapshot: %w", s.path, err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store %s: commit snapshot: %w", s.path, err)
	}
	return nil
}
