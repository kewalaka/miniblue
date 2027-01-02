package cosmosdb

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the Cosmos DB accounts, SQL databases and containers of a
// resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"cosmos:account:" + p, "cosmos:sqldb:" + p, "cosmos:container:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("[cosmosdb] cleanup rg %s/%s (%s): %v", sub, rg, prefix, err)
		}
	}
}
