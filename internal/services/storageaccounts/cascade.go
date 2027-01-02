package storageaccounts

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the storage accounts of a resource group and their ARM
// children (blob containers, management policies, service properties).
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	for _, prefix := range []string{
		"blob:account:" + p,
		"blob:armcontainer:" + p,
		"blob:managementpolicy:" + p,
		"blob:svcprops:" + p,
	} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("storageaccounts: cleanup prefix %s: %v", prefix, err)
		}
	}
}
