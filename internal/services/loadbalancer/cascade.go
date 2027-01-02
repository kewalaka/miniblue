package loadbalancer

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the load balancers of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("lb:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("loadbalancer: cleanup rg %s/%s: %v", sub, rg, err)
	}
}
