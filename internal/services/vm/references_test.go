package vm

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/kewalaka/miniblue/internal/store"
)

// NIC and disk handlers encode the stored maps without locking, so VM
// bookkeeping must replace them rather than mutate them in place.
func TestReferencesDoNotMutateStoredResources(t *testing.T) {
	const nicRec, diskRec = "nic:sub1:rg2:nic1", "disk:sub1:rg2:data1"
	vmID := vmARMID("sub1", "rg1", "vm1")
	nicID := "/subscriptions/sub1/resourceGroups/rg2/providers/Microsoft.Network/networkInterfaces/nic1"
	dataDiskID := diskARMID("sub1", "rg2", "data1")

	s, err := store.Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Put(nicRec, map[string]interface{}{"id": nicID, "properties": map[string]interface{}{}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(diskRec, map[string]interface{}{"id": dataDiskID, "properties": map[string]interface{}{"diskState": "Unattached"}}); err != nil {
		t.Fatal(err)
	}
	rec := map[string]interface{}{
		"id": vmID,
		"properties": map[string]interface{}{
			"networkProfile": map[string]interface{}{"networkInterfaces": []interface{}{map[string]interface{}{"id": nicID}}},
			"storageProfile": map[string]interface{}{"dataDisks": []interface{}{map[string]interface{}{"managedDisk": map[string]interface{}{"id": dataDiskID}}}},
		},
	}

	stored := func(key string) map[string]interface{} {
		t.Helper()
		v, ok, err := store.GetAs[map[string]interface{}](s, key)
		if err != nil {
			t.Fatalf("GetAs(%q): %v", key, err)
		}
		if !ok {
			t.Fatalf("%s missing from the store", key)
		}
		return v
	}

	for _, step := range []struct {
		name         string
		run          func() error
		wantAttached bool
	}{
		{"setReferences", func() error { return setReferences(s, "sub1", rec) }, true},
		{"clearReferences", func() error { return clearReferences(s, "sub1", rec) }, false},
	} {
		nicBefore, diskBefore := stored(nicRec), stored(diskRec)
		nicSnapshot, diskSnapshot := recursiveCopy(nicBefore), recursiveCopy(diskBefore)

		if err := step.run(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}

		if !reflect.DeepEqual(nicBefore, nicSnapshot) || !reflect.DeepEqual(diskBefore, diskSnapshot) {
			t.Fatalf("%s mutated a stored resource in place", step.name)
		}
		nicProps, diskProps := asMap(stored(nicRec)["properties"]), asMap(stored(diskRec)["properties"])
		if attached := idFromRef(nicProps["virtualMachine"]) == vmID; attached != step.wantAttached {
			t.Fatalf("%s: NIC attached=%v, want %v", step.name, attached, step.wantAttached)
		}
		if attached := diskProps["managedBy"] == vmID && diskProps["diskState"] == "Attached"; attached != step.wantAttached {
			t.Fatalf("%s: disk attached=%v, want %v (%v)", step.name, attached, step.wantAttached, diskProps)
		}
	}
}
