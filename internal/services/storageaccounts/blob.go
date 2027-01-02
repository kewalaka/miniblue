package storageaccounts

import (
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

func (h *Handler) GetBlobServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.getServiceProperties(w, r, "blobServices")
}

func (h *Handler) SetBlobServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.setServiceProperties(w, r, "blobServices")
}

func (h *Handler) PatchBlobServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.patchServiceProperties(w, r, "blobServices")
}

func (h *Handler) armContainerKey(sub, rg, account, name string) string {
	return "blob:armcontainer:" + sub + ":" + rg + ":" + account + ":" + name
}

// buildARMContainerResponse builds the schema-faithful response body for a
// blob container under the ARM Storage RP.
//
// Fixes vs. the prior implementation:
//   - lastModifiedTime is now an RFC3339 UTC timestamp (was an etag-shaped hex
//     string, which is what the etag header should look like).
//   - etag is moved to the top-level resource (per the 2025-01-01 schema) and
//     emitted in the canonical hex format.
//   - Caller-supplied properties (publicAccess, metadata, encryption scope
//     settings, NFSv3 squash flags, etc.) are echoed so GET reflects PUT.
func (h *Handler) buildARMContainerResponse(sub, rg, account, name string, input map[string]interface{}) map[string]interface{} {
	now := time.Now().UTC()
	lastModified := now.Format(time.RFC3339)
	etag := fmt.Sprintf("\"0x%X\"", now.UnixNano())

	props := map[string]interface{}{
		"publicAccess":                "None",
		"leaseStatus":                 "Unlocked",
		"leaseState":                  "Available",
		"lastModifiedTime":            lastModified,
		"hasImmutabilityPolicy":       false,
		"hasLegalHold":                false,
		"deleted":                     false,
		"denyEncryptionScopeOverride": false,
		"metadata":                    map[string]interface{}{},
		"immutableStorageWithVersioning": map[string]interface{}{
			"enabled": false,
		},
	}

	if inProps, ok := input["properties"].(map[string]interface{}); ok {
		for _, k := range []string{
			"publicAccess",
			"metadata",
			"defaultEncryptionScope",
			"denyEncryptionScopeOverride",
			"enableNfsV3RootSquash",
			"enableNfsV3AllSquash",
			"immutableStorageWithVersioning",
		} {
			if v, ok := inProps[k]; ok {
				props[k] = v
			}
		}
	}

	return map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Storage/storageAccounts/" + account + "/blobServices/default/containers/" + name,
		"name":       name,
		"type":       "Microsoft.Storage/storageAccounts/blobServices/containers",
		"etag":       etag,
		"properties": props,
	}
}

func (h *Handler) CreateContainerARM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "containerName")

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	k := h.armContainerKey(sub, rg, account, name)
	c := h.buildARMContainerResponse(sub, rg, account, name, input)
	if err := h.store.Put(k, c); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, c)
}

func (h *Handler) GetContainerARM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "containerName")

	v, ok, err := store.GetAs[any](h.store, h.armContainerKey(sub, rg, account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		writeServiceNotFound(w, "Microsoft.Storage/storageAccounts/blobServices/containers", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteContainerARM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "containerName")

	deleted, err := h.store.Remove(h.armContainerKey(sub, rg, account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		writeServiceNotFound(w, "Microsoft.Storage/storageAccounts/blobServices/containers", name)
		return
	}
	// The containers SDK only accepts 200/204 for DELETE; 202 fails the destroy.
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListContainersARM(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")
	items, err := h.scanItems("blob:armcontainer:" + sub + ":" + rg + ":" + account + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}
