package appgw

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the application gateways of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("appgw:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[appgw] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
