package vm

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

// ---------------------------------------------------------------------------
// VM extensions (Microsoft.Compute/virtualMachines/extensions)
//
// ARM-only: extensions are recorded and replayed, nothing is executed inside
// the VM container. protectedSettings is write-only, as in Azure.
// ---------------------------------------------------------------------------

const extensionType = "Microsoft.Compute/virtualMachines/extensions"

func extensionKey(sub, rg, vmName, name string) string {
	return "vmext:" + sub + ":" + rg + ":" + vmName + ":" + name
}

func extensionPublicView(ext map[string]interface{}) map[string]interface{} {
	out := asMap(recursiveCopy(ext))
	delete(asMap(out["properties"]), "protectedSettings")
	return out
}

func buildExtension(sub, rg, vmName, name string, input, existing, vmRec map[string]interface{}) map[string]interface{} {
	props := asMap(recursiveCopy(input["properties"]))
	if props == nil {
		props = asMap(recursiveCopy(existing["properties"]))
	}
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Succeeded"

	ext := map[string]interface{}{
		"id":         vmARMID(sub, rg, vmName) + "/extensions/" + name,
		"name":       name,
		"type":       extensionType,
		"location":   firstString(input["location"], existing["location"], vmRec["location"], "eastus"),
		"properties": props,
	}
	if tags := asMap(input["tags"]); tags != nil {
		ext["tags"] = tags
	} else if tags := asMap(existing["tags"]); tags != nil {
		ext["tags"] = tags
	}
	return ext
}

func (h *Handler) writeExtension(w http.ResponseWriter, r *http.Request, patch bool) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	vmName := chi.URLParam(r, "vmName")
	name := chi.URLParam(r, "extensionName")

	vmRec, ok, err := h.getVM(sub, rg, vmName)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", vmName)
		return
	}
	input, err := decodeBody(r)
	if err != nil {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	key := extensionKey(sub, rg, vmName, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, key)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if patch {
		if !exists {
			azerr.NotFound(w, extensionType, name)
			return
		}
		input = mergePatch(existing, input)
	}

	ext := buildExtension(sub, rg, vmName, name, input, existing, vmRec)
	if err := h.store.Put(key, ext); err != nil {
		azerr.Write(w, err)
		return
	}
	status := http.StatusOK
	if !exists {
		status = http.StatusCreated
	}
	writeJSON(w, status, extensionPublicView(ext))
}

func (h *Handler) CreateOrUpdateExtension(w http.ResponseWriter, r *http.Request) {
	h.writeExtension(w, r, false)
}

func (h *Handler) UpdateExtension(w http.ResponseWriter, r *http.Request) {
	h.writeExtension(w, r, true)
}

func (h *Handler) GetExtension(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	vmName := chi.URLParam(r, "vmName")
	name := chi.URLParam(r, "extensionName")

	ext, ok, err := store.GetAs[map[string]interface{}](h.store, extensionKey(sub, rg, vmName, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, extensionType, name)
		return
	}
	writeJSON(w, http.StatusOK, extensionPublicView(ext))
}

func (h *Handler) DeleteExtension(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	vmName := chi.URLParam(r, "vmName")
	name := chi.URLParam(r, "extensionName")

	deleted, err := h.store.Remove(extensionKey(sub, rg, vmName, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, extensionType, name)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListExtensions(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	vmName := chi.URLParam(r, "vmName")

	_, vmExists, err := h.store.Lookup(vmKey(sub, rg, vmName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !vmExists {
		azerr.NotFound(w, "Microsoft.Compute/virtualMachines", vmName)
		return
	}
	entries, err := h.store.Scan(extensionKey(sub, rg, vmName, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	out := make([]interface{}, 0, len(entries))
	for _, kv := range entries {
		var ext map[string]interface{}
		if err := json.Unmarshal(kv.Value, &ext); err != nil {
			azerr.Write(w, err)
			return
		}
		if ext != nil {
			out = append(out, extensionPublicView(ext))
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": out})
}
