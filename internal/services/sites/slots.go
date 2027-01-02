package sites

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

func (h *Handler) slotKey(sub, rg, site, slot string) string {
	return "slot:" + sub + ":" + rg + ":" + site + ":" + slot
}

func (h *Handler) ListSlots(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")
	items, err := h.scanItems(h.slotKey(sub, rg, name, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) buildSlotResponse(sub, rg, siteName, slotName string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + siteName + "/slots/" + slotName

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	return map[string]interface{}{
		"id":       id,
		"name":     siteName + "/" + slotName,
		"type":     "Microsoft.Web/sites/slots",
		"kind":     input["kind"],
		"location": location,
		"tags":     tags,
		"properties": map[string]interface{}{
			"provisioningState": "Succeeded",
			"defaultHostName":   slotName + "-" + siteName + ".azurewebsites.net",
			"hostNames":         []interface{}{slotName + "-" + siteName + ".azurewebsites.net"},
			"state":             "Running",
			"enabled":           true,
			"serverFarmId":      props["serverFarmId"],
		},
	}
}

func (h *Handler) CreateOrUpdateSlot(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	siteName := chi.URLParam(r, "name")
	slotName := chi.URLParam(r, "slotName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	slot := h.buildSlotResponse(sub, rg, siteName, slotName, input)
	k := h.slotKey(sub, rg, siteName, slotName)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, slot); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, slot)
}

func (h *Handler) GetSlot(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	siteName := chi.URLParam(r, "name")
	slotName := chi.URLParam(r, "slotName")

	v, ok, err := store.GetAs[any](h.store, h.slotKey(sub, rg, siteName, slotName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Web/sites/slots", slotName)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteSlot(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	siteName := chi.URLParam(r, "name")
	slotName := chi.URLParam(r, "slotName")

	deleted, err := h.store.Remove(h.slotKey(sub, rg, siteName, slotName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Web/sites/slots", slotName)
		return
	}
	w.WriteHeader(http.StatusOK)
}
