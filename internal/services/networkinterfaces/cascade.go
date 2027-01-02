package networkinterfaces

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the network interfaces of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("nic:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("networkinterfaces: cleanup rg %s/%s: %v", sub, rg, err)
	}
}
