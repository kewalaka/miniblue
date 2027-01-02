package disks

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the managed disks of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("disk:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[disks] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
