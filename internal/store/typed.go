package store

import (
	"encoding/json"
	"fmt"
)

// GetAs reads key and decodes it directly from stored JSON bytes into T.
// Store errors are returned with found=false; a non-nil error with found=true
// means the key exists but cannot be decoded as T.
func GetAs[T any](s *Store, key string) (t T, found bool, err error) {
	raw, ok, err := s.Lookup(key)
	if err != nil {
		return t, false, err
	}
	if !ok {
		return t, false, nil
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return t, true, fmt.Errorf("store: decode into %T: %w", t, err)
	}
	return t, true, nil
}
