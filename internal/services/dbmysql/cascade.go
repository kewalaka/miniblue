package dbmysql

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the MySQL servers and databases of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"dbmysql:server:" + p, "dbmysql:db:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("[dbmysql] cleanup rg %s/%s (%s): %v", sub, rg, prefix, err)
		}
	}
}
