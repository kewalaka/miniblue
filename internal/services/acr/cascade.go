package acr

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the container registries of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("acr:registry:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[acr] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
