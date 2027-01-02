package servicebus

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the namespaces, queues and topics of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{"sb:namespace:" + p, "sb:armqueue:" + p, "sb:armtopic:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("servicebus cleanup %s: %v", prefix, err)
		}
	}
}
