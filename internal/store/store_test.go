package store_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/kewalaka/miniblue/internal/store"
)

func TestOpenRequiresPath(t *testing.T) {
	for _, p := range []string{"", "   "} {
		if _, err := store.Open(p); err == nil {
			t.Fatalf("Open(%q) succeeded, want error", p)
		}
	}
}

func TestStoreCRUDAndPersistenceAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "state.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	// Empty Scan should not contain internal schema metadata.
	if kvs, err := st.Scan(""); err != nil || len(kvs) != 0 {
		t.Fatalf("initial Scan = (%v, %v), want empty", kvs, err)
	}

	// Preserve 64-bit integer precision beyond float64 (2^53+1).
	const bigInt = "9007199254740993"
	if err := st.Put("arm:b", map[string]any{"n": json.Number(bigInt)}); err != nil {
		t.Fatalf("Put arm:b: %v", err)
	}
	if err := st.Put("arm:a", map[string]string{"name": "alpha"}); err != nil {
		t.Fatalf("Put arm:a: %v", err)
	}
	if err := st.Put("other:1", "keep"); err != nil {
		t.Fatalf("Put other:1: %v", err)
	}

	// No leftover .tmp file after successful writes.
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf(".tmp file exists after Put: %v", err)
	}

	// Reopen from disk and verify sorted Scan + exact 64-bit integer bytes.
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}

	kvs, err := reopened.Scan("arm:")
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(kvs) != 2 || kvs[0].Key != "arm:a" || kvs[1].Key != "arm:b" {
		t.Fatalf("Scan keys = %+v, want [arm:a arm:b]", kvs)
	}

	raw, ok, err := reopened.Lookup("arm:b")
	if err != nil || !ok {
		t.Fatalf("Lookup arm:b = (%v, %v)", ok, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("decode arm:b: %v", err)
	}
	if got := fmt.Sprint(doc["n"]); got != bigInt {
		t.Fatalf("64-bit integer = %s, want %s", got, bigInt)
	}

	// Mutating returned slice must not corrupt store state.
	raw[0] = 'X'
	rawAgain, ok, err := reopened.Lookup("arm:b")
	if err != nil || !ok || rawAgain[0] == 'X' {
		t.Fatalf("Lookup returned aliased slice")
	}

	// Remove existing + missing key.
	removed, err := reopened.Remove("arm:a")
	if err != nil || !removed {
		t.Fatalf("Remove existing = (%v, %v), want (true, nil)", removed, err)
	}
	removed, err = reopened.Remove("arm:a")
	if err != nil || removed {
		t.Fatalf("Remove missing = (%v, %v), want (false, nil)", removed, err)
	}

	// RemovePrefix removes matching entries and persists.
	n, err := reopened.RemovePrefix("arm:")
	if err != nil || n != 1 {
		t.Fatalf("RemovePrefix = (%d, %v), want (1, nil)", n, err)
	}

	afterRemove, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen after RemovePrefix: %v", err)
	}
	all, err := afterRemove.Scan("")
	if err != nil || len(all) != 1 || all[0].Key != "other:1" {
		t.Fatalf("Scan after RemovePrefix = (%+v, %v), want [other:1]", all, err)
	}

	// Clear wipes entries while keeping schemaVersion valid on disk.
	if err := afterRemove.Clear(); err != nil {
		t.Fatalf("Clear: %v", err)
	}
	afterClear, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen after Clear: %v", err)
	}
	if all, err := afterClear.Scan(""); err != nil || len(all) != 0 {
		t.Fatalf("Scan after Clear = (%+v, %v), want empty", all, err)
	}
}

func TestOpenCleansStaleTempArtifact(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := st.Put("k", "committed"); err != nil {
		t.Fatalf("Put: %v", err)
	}

	// Simulate an interrupted crash leaving a truncated sibling .tmp file.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(`{"schemaVersion":2,"entries":{"k":"partial`), 0o600); err != nil {
		t.Fatalf("write stale tmp: %v", err)
	}

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen with stale tmp: %v", err)
	}
	if _, err := os.Stat(tmp); !os.IsNotExist(err) {
		t.Fatalf("stale .tmp was not removed on Open: %v", err)
	}
	got, ok, err := store.GetAs[string](reopened, "k")
	if err != nil || !ok || got != "committed" {
		t.Fatalf("GetAs(k) = (%q, %v, %v), want (\"committed\", true, nil)", got, ok, err)
	}
}

func TestOpenRejectsSchemaMismatchAndCorruptFilesWithoutOverwriting(t *testing.T) {
	cases := []struct {
		name    string
		content string
	}{
		{"corrupt json", `{"schemaVersion":2,`},
		{"missing schema", `{"entries":{"a":1}}`},
		{"legacy v1 flat map", `{"meta:schema":1,"rg:s:r":{"name":"r"}}`},
		{"future schema", fmt.Sprintf(`{"schemaVersion":%d,"entries":{}}`, store.SchemaVersion+1)},
		{"non-integer schema", `{"schemaVersion":"two","entries":{}}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
				t.Fatalf("seed file: %v", err)
			}

			_, err := store.Open(path)
			if err == nil {
				t.Fatalf("Open(%s) succeeded, want error", tc.name)
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("error %q does not name state path %q", err.Error(), path)
			}

			// File on disk must remain untouched for operator inspection.
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatalf("read after failed Open: %v", readErr)
			}
			if string(after) != tc.content {
				t.Fatalf("failed Open modified %s: got %q, want %q", path, string(after), tc.content)
			}
		})
	}
}

func TestMutationRollbackWhenPersistFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("chmod 0500 does not block root")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")

	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := st.Put("keep", "v1"); err != nil {
		t.Fatalf("Put keep: %v", err)
	}

	// Make directory read-only so creating state.json.tmp fails.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatalf("chmod 0500: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if err := st.Put("keep", "v2"); err == nil {
		t.Fatal("Put on read-only dir succeeded, want error")
	}
	if got, ok, err := store.GetAs[string](st, "keep"); err != nil || !ok || got != "v1" {
		t.Fatalf("in-memory state diverged after failed Put: (%q, %v, %v)", got, ok, err)
	}

	if _, err := st.Remove("keep"); err == nil {
		t.Fatal("Remove on read-only dir succeeded, want error")
	}
	if got, ok, err := store.GetAs[string](st, "keep"); err != nil || !ok || got != "v1" {
		t.Fatalf("in-memory state diverged after failed Remove: (%q, %v, %v)", got, ok, err)
	}

	if err := st.Clear(); err == nil {
		t.Fatal("Clear on read-only dir succeeded, want error")
	}
	if got, ok, err := store.GetAs[string](st, "keep"); err != nil || !ok || got != "v1" {
		t.Fatalf("in-memory state diverged after failed Clear: (%q, %v, %v)", got, ok, err)
	}
}

func TestConcurrentMutationsLeaveValidSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 25 {
				key := fmt.Sprintf("g%d:k%d", id, i)
				if err := st.Put(key, map[string]int{"g": id, "i": i}); err != nil {
					t.Errorf("Put(%s): %v", key, err)
					return
				}
				if _, _, err := st.Lookup(key); err != nil {
					t.Errorf("Lookup(%s): %v", key, err)
					return
				}
				if _, err := st.Scan(fmt.Sprintf("g%d:", id)); err != nil {
					t.Errorf("Scan: %v", err)
					return
				}
			}
			if _, err := st.RemovePrefix(fmt.Sprintf("g%d:k2", id)); err != nil {
				t.Errorf("RemovePrefix: %v", err)
			}
		}(g)
	}
	wg.Wait()

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen after concurrent writes: %v", err)
	}
	kvs, err := reopened.Scan("")
	if err != nil {
		t.Fatalf("Scan reopened: %v", err)
	}
	// Each of 8 goroutines wrote k0..k24 (25 keys) and removed k2, k20..k24 (6 keys) -> 19 * 8 = 152 keys.
	if len(kvs) != 152 {
		t.Fatalf("reopened key count = %d, want 152", len(kvs))
	}
}
