package sqldb

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the SQL servers and databases of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"sqldb:server:" + p, "sqldb:db:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("sqldb cleanup %s: %v", prefix, err)
		}
	}
}
