package vm

import (
	"encoding/json"
	"log"
	"os"

	"github.com/kewalaka/miniblue/internal/store"
)

// CleanupRG detaches the NICs and disks of every VM of the given
// subscription/resource group (they may live in other resource groups),
// removes the Docker containers, networks and identity-secret index entries,
// and drops auto-created OS disks, exactly as a direct VM delete does. It then
// removes the VM, service and extension records. Run it before the disks and
// networkinterfaces cleaners so the detach finds them. Safe to call in stub
// mode and when the RG has no VMs; Docker errors are logged inside the
// helpers, never returned — the ARM-level delete must always succeed.
func CleanupRG(s *store.Store, sub, rg string) {
	p := sub + ":" + rg + ":"
	dockerOK := checkDockerCached()
	vmEntries, err := s.Scan("vm:" + p)
	if err != nil {
		log.Printf("[vm] cleanup scan vm:%s: %v", p, err)
		return
	}
	for _, kv := range vmEntries {
		var rec map[string]interface{}
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			log.Printf("[vm] cleanup decode %s: %v", kv.Key, err)
			continue
		}
		if err := removeDependencies(s, sub, rg, rec); err != nil {
			log.Printf("[vm] cleanup dependencies %s: %v", kv.Key, err)
		}
		name, _ := rec["name"].(string)
		if secret, _ := rec["_identitySecret"].(string); secret != "" {
			if _, err := s.Remove(secretKey(secret)); err != nil {
				log.Printf("[vm] cleanup secret %s: %v", secret, err)
			}
		}
		if !dockerOK || name == "" {
			continue
		}
		svcEntries, err := s.Scan("vmsvc:" + p + name + ":")
		if err != nil {
			log.Printf("[vm] cleanup scan vmsvc:%s%s: %v", p, name, err)
		} else {
			for _, skv := range svcEntries {
				var svc map[string]interface{}
				if err := json.Unmarshal(skv.Value, &svc); err != nil {
					log.Printf("[vm] cleanup decode %s: %v", skv.Key, err)
					continue
				}
				if cn, _ := svc["_containerName"].(string); cn != "" {
					dockerRemove(cn)
				}
			}
		}
		dockerRemove(vmContainerName(rg, name))
		dockerNetworkRemove(vmNetworkName(rg, name))
	}
	for _, prefix := range []string{"vm:" + p, "vmsvc:" + p, "vmext:" + p} {
		if _, err := s.RemovePrefix(prefix); err != nil {
			log.Printf("[vm] cleanup prefix %s: %v", prefix, err)
		}
	}
}

// checkDockerCached memoizes the Docker probe for cascade calls, which run in
// the resourcegroups handler without access to the VM handler instance.
var dockerProbe *bool

func checkDockerCached() bool {
	if os.Getenv("MINIBLUE_DISABLE_DOCKER") != "" {
		return false
	}
	if dockerProbe == nil {
		v := checkDocker()
		dockerProbe = &v
	}
	return *dockerProbe
}
