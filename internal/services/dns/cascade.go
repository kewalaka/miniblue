package dns

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the DNS zones and record sets of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"dns:zone:" + p, "dns:record:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("[dns] cleanup rg %s/%s (%s): %v", sub, rg, prefix, err)
		}
	}
}
