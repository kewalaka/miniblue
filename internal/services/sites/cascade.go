package sites

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the web and function apps of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("func:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("sites cleanup %s/%s: %v", sub, rg, err)
	}
}
