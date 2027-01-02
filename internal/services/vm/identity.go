package vm

import (
	"fmt"
	"strings"

	"github.com/kewalaka/miniblue/internal/store"
)

// ---------------------------------------------------------------------------
// User-assigned managed identity block handling (VM side)
//
// The identities themselves are owned by the identity service
// (Microsoft.ManagedIdentity/userAssignedIdentities, store prefix
// "msi:identity:"); here we only validate references and resolve their
// principalId/clientId into the VM response.
// ---------------------------------------------------------------------------

// identityStoreKeyFromARMID converts a userAssignedIdentities ARM id into its
// store key. Returns an error for malformed ids.
func identityStoreKeyFromARMID(armID string) (string, error) {
	parts := strings.Split(strings.Trim(armID, "/"), "/")
	// subscriptions/<sub>/resourceGroups/<rg>/providers/Microsoft.ManagedIdentity/userAssignedIdentities/<name>
	if len(parts) != 8 ||
		!strings.EqualFold(parts[0], "subscriptions") ||
		!strings.EqualFold(parts[2], "resourceGroups") ||
		!strings.EqualFold(parts[4], "providers") ||
		!strings.EqualFold(parts[5], "Microsoft.ManagedIdentity") ||
		!strings.EqualFold(parts[6], "userAssignedIdentities") {
		return "", fmt.Errorf("'%s' is not a valid userAssignedIdentities resource id", armID)
	}
	return "msi:identity:" + parts[1] + ":" + parts[3] + ":" + parts[7], nil
}

// resolveIdentityBlock validates the request's identity block against
// existing identities and returns the block to store, with principalId and
// clientId resolved per assignment. badReq is non-empty when the request's
// identity configuration is invalid; err is non-nil only on store failures.
func resolveIdentityBlock(s *store.Store, input map[string]interface{}) (resolvedBlock map[string]interface{}, badReq string, err error) {
	block, _ := input["identity"].(map[string]interface{})
	if block == nil {
		return nil, "", nil
	}
	idType, _ := block["type"].(string)
	if strings.EqualFold(idType, "None") || idType == "" {
		return nil, "", nil
	}
	if !strings.EqualFold(idType, "UserAssigned") {
		return nil, fmt.Sprintf("identity type '%s' is not supported; only 'UserAssigned' (or 'None') is available", idType), nil
	}

	assignments, _ := block["userAssignedIdentities"].(map[string]interface{})
	if len(assignments) == 0 {
		return nil, "identity type 'UserAssigned' requires at least one entry in userAssignedIdentities", nil
	}

	resolved := make(map[string]interface{}, len(assignments))
	for armID := range assignments {
		key, keyErr := identityStoreKeyFromARMID(armID)
		if keyErr != nil {
			return nil, keyErr.Error(), nil
		}
		idRec, ok, storeErr := store.GetAs[map[string]interface{}](s, key)
		if storeErr != nil {
			return nil, "", storeErr
		}
		if !ok {
			return nil, fmt.Sprintf("the managed identity '%s' could not be found", armID), nil
		}
		idProps, _ := idRec["properties"].(map[string]interface{})
		entry := map[string]interface{}{}
		if idProps != nil {
			entry["principalId"] = idProps["principalId"]
			entry["clientId"] = idProps["clientId"]
		}
		resolved[armID] = entry
	}

	return map[string]interface{}{
		"type":                   "UserAssigned",
		"userAssignedIdentities": resolved,
	}, "", nil
}
