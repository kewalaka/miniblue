package keyvault

import (
	"log"
	"strings"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the vaults of a resource group and their data-plane
// secrets. Soft-deleted vaults are subscription/location scoped and stay.
func CleanupRG(s *store.Store, sub, rg string) {
	prefix := NewHandler(s).vaultResourceGroupPrefix(sub, rg)
	entries, err := s.Scan(prefix)
	if err != nil {
		log.Printf("keyvault cleanup scan %s/%s: %v", sub, rg, err)
		return
	}
	vaults := map[string]bool{}
	for _, kv := range entries {
		if name, ok := strings.CutPrefix(kv.Key, prefix); ok {
			vaults[name] = true
		}
	}
	if len(vaults) > 0 {
		// Secrets are keyed by the vault name as the client sent it (verbatim
		// on the path form, lower-cased on the Host form), so match the vault
		// component case-insensitively. Vault records are keyed lower-case.
		for _, family := range []string{"kv:", "kvver:", "kvdel:"} {
			familyEntries, err := s.Scan(family)
			if err != nil {
				log.Printf("keyvault cleanup scan %s: %v", family, err)
				continue
			}
			for _, kv := range familyEntries {
				rest, ok := strings.CutPrefix(kv.Key, family)
				if !ok {
					continue
				}
				vault, _, _ := strings.Cut(rest, ":")
				if vaults[strings.ToLower(vault)] {
					if _, err := s.Remove(kv.Key); err != nil {
						log.Printf("keyvault cleanup remove %s: %v", kv.Key, err)
					}
				}
			}
		}
	}
	if _, err := s.RemovePrefix(prefix); err != nil {
		log.Printf("keyvault cleanup remove prefix %s: %v", prefix, err)
	}
}
