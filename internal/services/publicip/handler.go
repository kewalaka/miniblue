package publicip

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync/atomic"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

var ipCounter uint32

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/publicIPAddresses", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{publicIpAddressName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/publicIPAddresses", h.ListInSubscription)
}

func (h *Handler) key(sub, rg, name string) string {
	return "publicip:" + sub + ":" + rg + ":" + name
}

func (h *Handler) ListInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, err := h.scanItems("publicip:" + sub + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func nextIP() string {
	n := atomic.AddUint32(&ipCounter, 1)
	return fmt.Sprintf("20.0.%d.%d", (n/256)%256, n%256)
}

func buildResponse(sub, rg, name string, input map[string]interface{}, existingIP string) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/publicIPAddresses/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	allocationMethod, _ := props["publicIPAllocationMethod"].(string)
	if allocationMethod == "" {
		allocationMethod = "Static"
	}

	addressVersion, _ := props["publicIPAddressVersion"].(string)
	if addressVersion == "" {
		addressVersion = "IPv4"
	}

	idleTimeout := 4.0
	if v, ok := props["idleTimeoutInMinutes"].(float64); ok {
		idleTimeout = v
	}

	ipAddress := existingIP
	if ipAddress == "" {
		ipAddress = nextIP()
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	sku, _ := input["sku"].(map[string]interface{})
	if sku == nil {
		sku = map[string]interface{}{"name": "Standard", "tier": "Regional"}
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	ipTags := props["ipTags"]
	if ipTags == nil {
		ipTags = []interface{}{}
	}

	resp := map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.Network/publicIPAddresses",
		"location": location,
		"tags":     tags,
		"sku":      sku,
		"properties": map[string]interface{}{
			"provisioningState":        "Succeeded",
			"publicIPAllocationMethod": allocationMethod,
			"publicIPAddressVersion":   addressVersion,
			"ipAddress":                ipAddress,
			"idleTimeoutInMinutes":     idleTimeout,
			"ipConfiguration":          nil,
			"dnsSettings":              props["dnsSettings"],
			"ipTags":                   ipTags,
		},
	}
	if zones, ok := input["zones"].([]interface{}); ok && len(zones) > 0 {
		resp["zones"] = zones
	}
	return resp
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "publicIpAddressName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	var existingIP string
	k := h.key(sub, rg, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if exists {
		if p, ok := existing["properties"].(map[string]interface{}); ok {
			existingIP, _ = p["ipAddress"].(string)
		}
	}

	pip := buildResponse(sub, rg, name, input, existingIP)
	if err := h.store.Put(k, pip); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, pip)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "publicIpAddressName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/publicIPAddresses", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "publicIpAddressName")

	deleted, err := h.store.Remove(h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/publicIPAddresses", name)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("publicip:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) scanItems(prefix string) ([]interface{}, error) {
	kvs, err := h.store.Scan(prefix)
	if err != nil {
		return nil, err
	}
	items := make([]interface{}, 0, len(kvs))
	for _, kv := range kvs {
		var item interface{}
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", "application/json")
	}
	w.WriteHeader(status)
	if _, err := w.Write(append(raw, '\n')); err != nil {
		log.Printf("publicip: write response: %v", err)
	}
}
