package networkinterfaces

import (
	"path/filepath"
	"testing"

	"github.com/kewalaka/miniblue/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestRefreshReferencesAbortsOnScanError(t *testing.T) {
	s := openTestStore(t)

	subnetKey := "subnet:sub1:rg1:vnet1:web"
	if err := s.Put(subnetKey, map[string]interface{}{
		"id": "/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/virtualNetworks/vnet1/subnets/web",
		"properties": map[string]interface{}{
			"ipConfigurations": []interface{}{
				map[string]interface{}{"id": "/subscriptions/sub1/resourceGroups/rg1/providers/Microsoft.Network/networkInterfaces/nic1/ipConfigurations/ipconfig1"},
			},
		},
	}); err != nil {
		t.Fatalf("seed subnet: %v", err)
	}
	// Seed a non-object value under nic: so scanMaps("nic:...") fails during decode.
	if err := s.Put("nic:sub1:rg1:bad", "corrupt"); err != nil {
		t.Fatalf("seed corrupt nic: %v", err)
	}

	h := NewHandler(s)
	if err := h.refreshReferences("sub1", "rg1"); err == nil {
		t.Fatal("expected refreshReferences error on corrupt nic entry, got nil")
	}

	subnet, ok, err := store.GetAs[map[string]interface{}](s, subnetKey)
	if err != nil {
		t.Fatalf("read subnet: %v", err)
	}
	if !ok {
		t.Fatalf("subnet disappeared")
	}
	configs := subnet["properties"].(map[string]interface{})["ipConfigurations"].([]interface{})
	if len(configs) != 1 {
		t.Fatalf("subnet ipConfigurations cleared on scan error: got %d, want 1", len(configs))
	}
}
