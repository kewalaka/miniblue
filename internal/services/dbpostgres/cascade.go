package dbpostgres

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the PostgreSQL flexible servers and databases of a
// resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"pgflex:server:" + p, "pgflex:db:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("[dbpostgres] cleanup rg %s/%s (%s): %v", sub, rg, prefix, err)
		}
	}
}
