package appgw

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/applicationGateways", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{applicationGatewayName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/applicationGateways", h.ListInSubscription)
}

func (h *Handler) key(sub, rg, name string) string {
	return "appgw:" + sub + ":" + rg + ":" + name
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[appgw] failed to write JSON response: %v", err)
	}
}

func (h *Handler) scanValues(w http.ResponseWriter, prefix string) ([]interface{}, bool) {
	kvs, err := h.store.Scan(prefix)
	if err != nil {
		azerr.Write(w, err)
		return nil, false
	}
	items := make([]interface{}, 0, len(kvs))
	for _, kv := range kvs {
		var item interface{}
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			azerr.Write(w, err)
			return nil, false
		}
		items = append(items, item)
	}
	return items, true
}

func (h *Handler) ListInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, ok := h.scanValues(w, "appgw:"+sub+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func getArray(props map[string]interface{}, field string) []interface{} {
	if v, ok := props[field].([]interface{}); ok {
		return v
	}
	return []interface{}{}
}

func getMap(props map[string]interface{}, field string) map[string]interface{} {
	if v, ok := props[field].(map[string]interface{}); ok {
		return v
	}
	return nil
}

func buildResponse(sub, rg, name string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/applicationGateways/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	sku := getMap(props, "sku")
	if sku == nil {
		sku = map[string]interface{}{
			"name":     "Standard_v2",
			"tier":     "Standard_v2",
			"capacity": float64(2),
		}
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	result := map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.Network/applicationGateways",
		"location": location,
		"tags":     tags,
		"etag":     "W/\"miniblue\"",
		"properties": map[string]interface{}{
			"provisioningState":                   "Succeeded",
			"resourceGuid":                        uuid.New().String(),
			"operationalState":                    "Running",
			"sku":                                 sku,
			"gatewayIPConfigurations":             getArray(props, "gatewayIPConfigurations"),
			"sslCertificates":                     getArray(props, "sslCertificates"),
			"trustedRootCertificates":             getArray(props, "trustedRootCertificates"),
			"frontendIPConfigurations":            getArray(props, "frontendIPConfigurations"),
			"frontendPorts":                       getArray(props, "frontendPorts"),
			"backendAddressPools":                 getArray(props, "backendAddressPools"),
			"backendHttpSettingsCollection":       getArray(props, "backendHttpSettingsCollection"),
			"httpListeners":                       getArray(props, "httpListeners"),
			"urlPathMaps":                         getArray(props, "urlPathMaps"),
			"requestRoutingRules":                 getArray(props, "requestRoutingRules"),
			"redirectConfigurations":              getArray(props, "redirectConfigurations"),
			"probes":                              getArray(props, "probes"),
			"rewriteRuleSets":                     getArray(props, "rewriteRuleSets"),
			"autoscaleConfiguration":              getMap(props, "autoscaleConfiguration"),
			"webApplicationFirewallConfiguration": getMap(props, "webApplicationFirewallConfiguration"),
		},
	}

	return result
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "applicationGatewayName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Could not parse request body.")
		return
	}

	gw := buildResponse(sub, rg, name, input)
	k := h.key(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, gw); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, gw)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "applicationGatewayName")

	v, ok, err := store.GetAs[any](h.store, h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/applicationGateways", name)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "applicationGatewayName")

	removed, err := h.store.Remove(h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.Network/applicationGateways", name)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, ok := h.scanValues(w, "appgw:"+sub+":"+rg+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}
