package identity

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the user-assigned identities of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("msi:identity:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("identity: cleanup rg %s/%s: %v", sub, rg, err)
	}
}
