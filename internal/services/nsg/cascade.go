package nsg

import (
	"log"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG removes the network security groups and rules of a resource group.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	if _, err := s.RemovePrefix("nsg:" + p); err != nil {
		log.Printf("nsg: cleanup nsgs in %s/%s: %v", sub, rg, err)
	}
	if _, err := s.RemovePrefix("nsgrule:" + p); err != nil {
		log.Printf("nsg: cleanup rules in %s/%s: %v", sub, rg, err)
	}
}
