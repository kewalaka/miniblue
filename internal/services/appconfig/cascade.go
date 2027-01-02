package appconfig

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the App Configuration stores of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("appconfig:store:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("[appconfig] cleanup rg %s/%s: %v", sub, rg, err)
	}
}
