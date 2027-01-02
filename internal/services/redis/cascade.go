package redis

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the Redis caches of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	if _, err := s.RemovePrefix("redis:" + sub + ":" + rg + ":"); err != nil {
		log.Printf("redis cleanup %s/%s: %v", sub, rg, err)
	}
}
