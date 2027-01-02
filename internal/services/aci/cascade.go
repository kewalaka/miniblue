package aci

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the container groups of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("aci:containergroup:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[aci] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
