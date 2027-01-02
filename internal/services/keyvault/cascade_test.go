package keyvault

import (
	"path/filepath"
	"testing"

	"github.com/kewalaka/miniblue/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func mustPut(t *testing.T, s *store.Store, key string, val any) {
	t.Helper()
	if err := s.Put(key, val); err != nil {
		t.Fatalf("Put(%q): %v", key, err)
	}
}

func keyExists(t *testing.T, s *store.Store, key string) bool {
	t.Helper()
	_, ok, err := s.Lookup(key)
	if err != nil {
		t.Fatalf("Lookup(%q): %v", key, err)
	}
	return ok
}

func TestCleanupRGMatchesVaultNameCaseInsensitively(t *testing.T) {
	s := openTestStore(t)
	h := NewHandler(s)

	// The vault record is keyed lower-case; the data plane keeps whatever
	// spelling the client used.
	mustPut(t, s, h.vaultKey("sub1", "rg1", "MyVault"), map[string]interface{}{"name": "myvault"})
	mustPut(t, s, h.vaultKey("sub1", "rg2", "kvother"), map[string]interface{}{"name": "kvother"})

	doomed := []string{
		h.key("MyVault", "a"), h.key("myvault", "a"), h.key("MYVAULT", "b"),
		h.versionKey("MyVault", "a", "v1"), h.versionKey("myvault", "a", "v2"),
		h.deletedKey("MyVault", "old"), h.deletedKey("myvault", "old"),
	}
	kept := []string{
		h.key("kvother", "a"),
		h.versionKey("kvother", "a", "v1"),
		h.deletedKey("kvother", "old"),
		// A vault whose name merely starts with a doomed one is not ours.
		h.key("myvault2", "a"),
		h.versionKey("myvault2", "a", "v1"),
		h.deletedKey("myvault2", "old"),
	}
	for _, k := range append(append([]string{}, doomed...), kept...) {
		mustPut(t, s, k, "x")
	}

	CleanupRG(s, "sub1", "rg1")

	for _, k := range doomed {
		if keyExists(t, s, k) {
			t.Errorf("%s should have been removed", k)
		}
	}
	for _, k := range kept {
		if !keyExists(t, s, k) {
			t.Errorf("%s should have been kept", k)
		}
	}
	if keyExists(t, s, h.vaultKey("sub1", "rg1", "myvault")) {
		t.Error("vault record should have been removed")
	}
	if !keyExists(t, s, h.vaultKey("sub1", "rg2", "kvother")) {
		t.Error("vault in another resource group should have been kept")
	}
}

func TestCleanupRGWithoutVaultsKeepsSecrets(t *testing.T) {
	s := openTestStore(t)
	h := NewHandler(s)
	mustPut(t, s, h.key("orphan", "a"), "x")

	CleanupRG(s, "sub1", "empty")

	if !keyExists(t, s, h.key("orphan", "a")) {
		t.Error("secrets of vaults outside the resource group should be kept")
	}
}
