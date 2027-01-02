package loadbalancer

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
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/loadBalancers", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{loadBalancerName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)

			r.Route("/backendAddressPools", func(r chi.Router) {
				r.Get("/", h.ListBackendAddressPools)
				r.Route("/{backendAddressPoolName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateBackendAddressPool)
					r.Get("/", h.GetBackendAddressPool)
					r.Delete("/", h.DeleteBackendAddressPool)
				})
			})

			r.Route("/probes", func(r chi.Router) {
				r.Get("/", h.ListProbes)
				r.Route("/{probeName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateProbe)
					r.Get("/", h.GetProbe)
					r.Delete("/", h.DeleteProbe)
				})
			})

			r.Route("/loadBalancingRules", func(r chi.Router) {
				r.Get("/", h.ListLoadBalancingRules)
				r.Route("/{ruleName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateLoadBalancingRule)
					r.Get("/", h.GetLoadBalancingRule)
					r.Delete("/", h.DeleteLoadBalancingRule)
				})
			})
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/loadBalancers", h.ListInSubscription)
}

func (h *Handler) key(sub, rg, name string) string {
	return "lb:" + sub + ":" + rg + ":" + name
}

func (h *Handler) ListInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, err := h.scanItems("lb:" + sub + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) backendPoolKey(sub, rg, lb, pool string) string {
	return "lb:bap:" + sub + ":" + rg + ":" + lb + ":" + pool
}

func (h *Handler) probeKey(sub, rg, lb, probe string) string {
	return "lb:probe:" + sub + ":" + rg + ":" + lb + ":" + probe
}

func (h *Handler) lbRuleKey(sub, rg, lb, rule string) string {
	return "lb:rule:" + sub + ":" + rg + ":" + lb + ":" + rule
}

// resourceGUID keeps the stored resourceGuid across PUTs and only generates one on create.
func resourceGUID(existing interface{}) string {
	doc, _ := existing.(map[string]interface{})
	props, _ := doc["properties"].(map[string]interface{})
	if guid, _ := props["resourceGuid"].(string); guid != "" {
		return guid
	}
	return uuid.New().String()
}

func getArray(props map[string]interface{}, field string) []interface{} {
	if v, ok := props[field].([]interface{}); ok {
		return v
	}
	return []interface{}{}
}

func frontendIPConfigurations(id string, props map[string]interface{}) []interface{} {
	raw := getArray(props, "frontendIPConfigurations")
	configs := make([]interface{}, 0, len(raw))
	for _, item := range raw {
		config, ok := item.(map[string]interface{})
		if !ok {
			configs = append(configs, item)
			continue
		}
		copy := make(map[string]interface{}, len(config)+2)
		for k, v := range config {
			copy[k] = v
		}
		name, _ := copy["name"].(string)
		if name != "" {
			if _, ok := copy["id"]; !ok {
				copy["id"] = id + "/frontendIPConfigurations/" + name
			}
			if _, ok := copy["type"]; !ok {
				copy["type"] = "Microsoft.Network/loadBalancers/frontendIPConfigurations"
			}
		}
		configs = append(configs, copy)
	}
	return configs
}

// func getMap(props map[string]interface{}, field string) map[string]interface{} {
// 	if v, ok := props[field].(map[string]interface{}); ok {
// 		return v
// 	}
// 	return nil
// }

func buildResponse(sub, rg, name string, input map[string]interface{}, existing interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/loadBalancers/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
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

	return map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.Network/loadBalancers",
		"location": location,
		"tags":     tags,
		"etag":     "W/\"miniblue\"",
		"sku":      sku,
		"properties": map[string]interface{}{
			"provisioningState":        "Succeeded",
			"resourceGuid":             resourceGUID(existing),
			"frontendIPConfigurations": frontendIPConfigurations(id, props),
			"backendAddressPools":      getArray(props, "backendAddressPools"),
			"loadBalancingRules":       getArray(props, "loadBalancingRules"),
			"probes":                   getArray(props, "probes"),
			"inboundNatRules":          getArray(props, "inboundNatRules"),
			"inboundNatPools":          getArray(props, "inboundNatPools"),
			"outboundRules":            getArray(props, "outboundRules"),
		},
	}
}

func buildBackendAddressPoolResponse(sub, rg, lb, name string, input map[string]interface{}, existing interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/loadBalancers/" + lb + "/backendAddressPools/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	backendAddresses, _ := props["backendAddresses"].([]interface{})
	if backendAddresses == nil {
		backendAddresses = []interface{}{}
	}

	return map[string]interface{}{
		"id":   id,
		"name": name,
		"type": "Microsoft.Network/loadBalancers/backendAddressPools",
		"etag": "W/\"miniblue\"",
		"properties": map[string]interface{}{
			"provisioningState":            "Succeeded",
			"resourceGuid":                 resourceGUID(existing),
			"loadBalancerBackendAddresses": backendAddresses,
		},
	}
}

func buildProbeResponse(sub, rg, lb, name string, input map[string]interface{}, existing interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/loadBalancers/" + lb + "/probes/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	protocol, _ := props["protocol"].(string)
	if protocol == "" {
		protocol = "Tcp"
	}

	port, _ := props["port"].(float64)
	if port == 0 {
		port = 80
	}

	return map[string]interface{}{
		"id":   id,
		"name": name,
		"type": "Microsoft.Network/loadBalancers/probes",
		"etag": "W/\"miniblue\"",
		"properties": map[string]interface{}{
			"provisioningState": "Succeeded",
			"resourceGuid":      resourceGUID(existing),
			"protocol":          protocol,
			"port":              port,
			"intervalInSeconds": 15,
			"numberOfProbes":    4,
		},
	}
}

func buildLoadBalancingRuleResponse(sub, rg, lb, name string, input map[string]interface{}, existing interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/loadBalancers/" + lb + "/loadBalancingRules/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	ruleProps := map[string]interface{}{
		"provisioningState": "Succeeded",
		"resourceGuid":      resourceGUID(existing),
		"protocol":          props["protocol"],
		"frontendPort":      props["frontendPort"],
		"backendPort":       props["backendPort"],
	}
	for _, key := range []string{
		"frontendIPConfiguration",
		"backendAddressPool",
		"backendAddressPools",
		"probe",
		"disableOutboundSnat",
		"enableFloatingIP",
		"enableTcpReset",
		"idleTimeoutInMinutes",
		"loadDistribution",
	} {
		if v, ok := props[key]; ok {
			ruleProps[key] = v
		}
	}

	return map[string]interface{}{
		"id":         id,
		"name":       name,
		"type":       "Microsoft.Network/loadBalancers/loadBalancingRules",
		"etag":       "W/\"miniblue\"",
		"properties": ruleProps,
	}
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "loadBalancerName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	k := h.key(sub, rg, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	lb := buildResponse(sub, rg, name, input, existing)
	if err := h.store.Put(k, lb); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, lb)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "loadBalancerName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "loadBalancerName")

	deleted, err := h.store.Remove(h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers", name)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("lb:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) ListBackendAddressPools(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	items, err := h.scanItems("lb:bap:" + sub + ":" + rg + ":" + lb + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateBackendAddressPool(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "backendAddressPoolName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	k := h.backendPoolKey(sub, rg, lb, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	pool := buildBackendAddressPoolResponse(sub, rg, lb, name, input, existing)
	if err := h.store.Put(k, pool); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, pool)
}

func (h *Handler) GetBackendAddressPool(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "backendAddressPoolName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.backendPoolKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/backendAddressPools", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteBackendAddressPool(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "backendAddressPoolName")

	deleted, err := h.store.Remove(h.backendPoolKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/backendAddressPools", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListProbes(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	items, err := h.scanItems("lb:probe:" + sub + ":" + rg + ":" + lb + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateProbe(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "probeName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	k := h.probeKey(sub, rg, lb, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	probe := buildProbeResponse(sub, rg, lb, name, input, existing)
	if err := h.store.Put(k, probe); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, probe)
}

func (h *Handler) GetProbe(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "probeName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.probeKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/probes", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteProbe(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "probeName")

	deleted, err := h.store.Remove(h.probeKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/probes", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListLoadBalancingRules(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	items, err := h.scanItems("lb:rule:" + sub + ":" + rg + ":" + lb + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateLoadBalancingRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "ruleName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	k := h.lbRuleKey(sub, rg, lb, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	rule := buildLoadBalancingRuleResponse(sub, rg, lb, name, input, existing)
	if err := h.store.Put(k, rule); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, rule)
}

func (h *Handler) GetLoadBalancingRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "ruleName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.lbRuleKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/loadBalancingRules", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteLoadBalancingRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	lb := chi.URLParam(r, "loadBalancerName")
	name := chi.URLParam(r, "ruleName")

	deleted, err := h.store.Remove(h.lbRuleKey(sub, rg, lb, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/loadBalancers/loadBalancingRules", name)
		return
	}
	w.WriteHeader(http.StatusOK)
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
		log.Printf("loadbalancer: write response: %v", err)
	}
}
