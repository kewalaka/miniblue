package eventgrid

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the topics of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("eg:topic:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[eventgrid] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
