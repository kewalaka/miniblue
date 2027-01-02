package storageaccounts

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

func (h *Handler) managementPolicyKey(sub, rg, account string) string {
	return "blob:managementpolicy:" + sub + ":" + rg + ":" + account + ":default"
}

func (h *Handler) buildManagementPolicyResponse(sub, rg, account string, input map[string]interface{}) map[string]interface{} {
	resp := map[string]interface{}{
		"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Storage/storageAccounts/" + account + "/managementPolicies/default",
		"name": "default",
		"type": "Microsoft.Storage/storageAccounts/managementPolicies",
	}

	for k, v := range input {
		resp[k] = v
	}

	return resp
}

func (h *Handler) SetManagementPolicy(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")

	_, acctExists, err := h.store.Lookup(h.storageAccountKey(sub, rg, account))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !acctExists {
		writeServiceNotFound(w, "Microsoft.Storage/storageAccounts/managementPolicies", "default")
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	resp := h.buildManagementPolicyResponse(sub, rg, account, input)
	if err := h.store.Put(h.managementPolicyKey(sub, rg, account), resp); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) GetManagementPolicy(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")

	v, ok, err := store.GetAs[any](h.store, h.managementPolicyKey(sub, rg, account))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		writeServiceNotFound(w, "Microsoft.Storage/storageAccounts/managementPolicies", "default")
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteManagementPolicy(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	account := chi.URLParam(r, "accountName")

	deleted, err := h.store.Remove(h.managementPolicyKey(sub, rg, account))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		writeServiceNotFound(w, "Microsoft.Storage/storageAccounts/managementPolicies", "default")
		return
	}
	w.WriteHeader(http.StatusOK)
}
