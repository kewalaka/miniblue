package publicip

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the public IP addresses of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("publicip:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("publicip: cleanup rg %s/%s: %v", sub, rg, err)
	}
}
