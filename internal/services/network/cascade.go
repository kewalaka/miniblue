package network

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the virtual networks and subnets of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	if _, err := s.RemovePrefix("vnet:" + p); err != nil {
		log.Printf("network: cleanup vnets in %s/%s: %v", sub, rg, err)
	}
	if _, err := s.RemovePrefix("subnet:" + p); err != nil {
		log.Printf("network: cleanup subnets in %s/%s: %v", sub, rg, err)
	}
}
