package nsg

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
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/networkSecurityGroups", func(r chi.Router) {
		r.Get("/", h.ListNSGs)
		r.Route("/{nsgName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
			r.Route("/securityRules", func(r chi.Router) {
				r.Get("/", h.ListRules)
				r.Route("/{ruleName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateRule)
					r.Get("/", h.GetRule)
					r.Delete("/", h.DeleteRule)
				})
			})
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/networkSecurityGroups", h.ListNSGsInSubscription)
}

func (h *Handler) ListNSGsInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, err := h.scanItems("nsg:" + sub + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) nsgKey(sub, rg, name string) string {
	return "nsg:" + sub + ":" + rg + ":" + name
}

func (h *Handler) ruleKey(sub, rg, nsg, rule string) string {
	return "nsgrule:" + sub + ":" + rg + ":" + nsg + ":" + rule
}

// defaultSecurityRules returns the six built-in NSG rules. Each rule is
// scoped to the parent NSG so that the resource ID matches what real Azure
// returns (clients such as `data.azurerm_network_security_group` rely on the
// `id` field of each default rule).
func defaultSecurityRules(sub, rg, nsgName string) []interface{} {
	nsgID := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/networkSecurityGroups/" + nsgName
	rule := func(name string, priority int, direction, access, srcPrefix, dstPrefix string) map[string]interface{} {
		return map[string]interface{}{
			"id":   nsgID + "/defaultSecurityRules/" + name,
			"name": name,
			"type": "Microsoft.Network/networkSecurityGroups/defaultSecurityRules",
			"etag": "W/\"miniblue\"",
			"properties": map[string]interface{}{
				"provisioningState":        "Succeeded",
				"priority":                 float64(priority),
				"direction":                direction,
				"access":                   access,
				"protocol":                 "*",
				"sourceAddressPrefix":      srcPrefix,
				"destinationAddressPrefix": dstPrefix,
				"sourcePortRange":          "*",
				"destinationPortRange":     "*",
			},
		}
	}
	return []interface{}{
		rule("AllowVnetInBound", 65000, "Inbound", "Allow", "VirtualNetwork", "VirtualNetwork"),
		rule("AllowAzureLoadBalancerInBound", 65001, "Inbound", "Allow", "AzureLoadBalancer", "*"),
		rule("DenyAllInBound", 65500, "Inbound", "Deny", "*", "*"),
		rule("AllowVnetOutBound", 65000, "Outbound", "Allow", "VirtualNetwork", "VirtualNetwork"),
		rule("AllowInternetOutBound", 65001, "Outbound", "Allow", "*", "Internet"),
		rule("DenyAllOutBound", 65500, "Outbound", "Deny", "*", "*"),
	}
}

func buildNSGResponse(sub, rg, name string, input map[string]interface{}, securityRules []interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/networkSecurityGroups/" + name

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	if securityRules == nil {
		securityRules = []interface{}{}
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	props := map[string]interface{}{
		"provisioningState":    "Succeeded",
		"resourceGuid":         uuid.New().String(),
		"securityRules":        securityRules,
		"defaultSecurityRules": defaultSecurityRules(sub, rg, name),
		"subnets":              []interface{}{},
		"networkInterfaces":    []interface{}{},
		// ReadOnly collection — Azure always returns an array (possibly empty).
		"flowLogs": []interface{}{},
	}

	// flushConnection is a writable bool. Only echo when the caller actually
	// set it on PUT so GET reflects exactly what was written and Terraform
	// azurerm v4 doesn't see phantom diffs for unspecified fields.
	if inputProps, ok := input["properties"].(map[string]interface{}); ok {
		if v, ok := inputProps["flushConnection"]; ok {
			props["flushConnection"] = v
		}
	}

	return map[string]interface{}{
		"id":         id,
		"name":       name,
		"type":       "Microsoft.Network/networkSecurityGroups",
		"location":   location,
		"tags":       tags,
		"etag":       "W/\"miniblue\"",
		"properties": props,
	}
}

func buildRuleResponse(sub, rg, nsgName, ruleName string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/networkSecurityGroups/" + nsgName + "/securityRules/" + ruleName

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	ruleProps := map[string]interface{}{
		"provisioningState": "Succeeded",
	}
	for _, field := range []string{
		"priority", "direction", "access", "protocol",
		"sourcePortRange", "destinationPortRange",
		"sourceAddressPrefix", "destinationAddressPrefix",
		"sourcePortRanges", "destinationPortRanges",
		"sourceAddressPrefixes", "destinationAddressPrefixes",
		"sourceApplicationSecurityGroups", "destinationApplicationSecurityGroups",
		"description",
	} {
		if v, ok := props[field]; ok {
			ruleProps[field] = v
		}
	}

	return map[string]interface{}{
		"id":         id,
		"name":       ruleName,
		"type":       "Microsoft.Network/networkSecurityGroups/securityRules",
		"properties": ruleProps,
	}
}

func (h *Handler) replaceRules(sub, rg, nsgName string, inline []interface{}) error {
	if _, err := h.store.RemovePrefix(h.ruleKey(sub, rg, nsgName, "")); err != nil {
		return err
	}
	for _, item := range inline {
		rule, _ := item.(map[string]interface{})
		ruleName, _ := rule["name"].(string)
		if ruleName == "" {
			continue
		}
		if err := h.store.Put(h.ruleKey(sub, rg, nsgName, ruleName), buildRuleResponse(sub, rg, nsgName, ruleName, rule)); err != nil {
			return err
		}
	}
	return nil
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "nsgName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	k := h.nsgKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}

	// Inline securityRules in an NSG PUT replace the whole rule set; omitting the field keeps existing rules.
	if props, _ := input["properties"].(map[string]interface{}); props != nil {
		if inline, ok := props["securityRules"].([]interface{}); ok {
			if err := h.replaceRules(sub, rg, name, inline); err != nil {
				azerr.Write(w, err)
				return
			}
		}
	}

	rules, err := h.scanItems(h.ruleKey(sub, rg, name, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	nsgResp := buildNSGResponse(sub, rg, name, input, rules)
	if err := h.store.Put(k, nsgResp); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, nsgResp)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "nsgName")

	nsg, ok, err := store.GetAs[map[string]interface{}](h.store, h.nsgKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/networkSecurityGroups", name)
		return
	}

	ruleItems, err := h.scanItems(h.ruleKey(sub, rg, name, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if props, ok := nsg["properties"].(map[string]interface{}); ok {
		if len(ruleItems) > 0 {
			props["securityRules"] = ruleItems
		} else {
			props["securityRules"] = []interface{}{}
		}
	}
	writeJSON(w, http.StatusOK, nsg)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "nsgName")

	deleted, err := h.store.Remove(h.nsgKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/networkSecurityGroups", name)
		return
	}
	if _, err := h.store.RemovePrefix(h.ruleKey(sub, rg, name, "")); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListNSGs(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("nsg:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	nsgName := chi.URLParam(r, "nsgName")
	ruleName := chi.URLParam(r, "ruleName")

	_, nsgExists, err := h.store.Lookup(h.nsgKey(sub, rg, nsgName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !nsgExists {
		azerr.NotFound(w, "Microsoft.Network/networkSecurityGroups", nsgName)
		return
	}

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	rule := buildRuleResponse(sub, rg, nsgName, ruleName, input)
	k := h.ruleKey(sub, rg, nsgName, ruleName)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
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

func (h *Handler) GetRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	nsgName := chi.URLParam(r, "nsgName")
	ruleName := chi.URLParam(r, "ruleName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.ruleKey(sub, rg, nsgName, ruleName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/networkSecurityGroups/securityRules", ruleName)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteRule(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	nsgName := chi.URLParam(r, "nsgName")
	ruleName := chi.URLParam(r, "ruleName")

	deleted, err := h.store.Remove(h.ruleKey(sub, rg, nsgName, ruleName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/networkSecurityGroups/securityRules", ruleName)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListRules(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	nsgName := chi.URLParam(r, "nsgName")
	items, err := h.scanItems(h.ruleKey(sub, rg, nsgName, ""))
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
		log.Printf("nsg: write response: %v", err)
	}
}
