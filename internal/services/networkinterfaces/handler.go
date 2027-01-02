package networkinterfaces

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync/atomic"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

var privateIPCounter uint32

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/networkInterfaces", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{networkInterfaceName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Patch("/", h.Update)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/networkInterfaces", h.ListInSubscription)
}

func (h *Handler) key(sub, rg, name string) string {
	return "nic:" + sub + ":" + rg + ":" + name
}

func resourceID(sub, rg, name string) string {
	return "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/networkInterfaces/" + name
}

func nextPrivateIP() string {
	n := atomic.AddUint32(&privateIPCounter, 1) + 3
	return fmt.Sprintf("10.0.%d.%d", (n/256)%256, n%256)
}

func asMap(v interface{}) map[string]interface{} {
	m, _ := v.(map[string]interface{})
	return m
}

func asArray(v interface{}) []interface{} {
	if a, ok := v.([]interface{}); ok {
		return a
	}
	return []interface{}{}
}

func optionalProps(dst, src map[string]interface{}, fields ...string) {
	for _, field := range fields {
		if v, ok := src[field]; ok {
			dst[field] = v
		}
	}
}

func existingIPConfig(existing map[string]interface{}, name string) map[string]interface{} {
	props := asMap(existing["properties"])
	for _, item := range asArray(props["ipConfigurations"]) {
		ipconfig := asMap(item)
		if ipconfig["name"] == name {
			return ipconfig
		}
	}
	return nil
}

func buildIPConfiguration(parentID, name string, input map[string]interface{}, primary bool, existing map[string]interface{}) map[string]interface{} {
	props := asMap(input["properties"])
	if props == nil {
		props = map[string]interface{}{}
	}
	existingProps := asMap(existing["properties"])

	allocationMethod, _ := props["privateIPAllocationMethod"].(string)
	if allocationMethod == "" {
		allocationMethod, _ = existingProps["privateIPAllocationMethod"].(string)
	}
	if allocationMethod == "" {
		allocationMethod = "Dynamic"
	}

	addressVersion, _ := props["privateIPAddressVersion"].(string)
	if addressVersion == "" {
		addressVersion, _ = existingProps["privateIPAddressVersion"].(string)
	}
	if addressVersion == "" {
		addressVersion = "IPv4"
	}

	privateIP, _ := props["privateIPAddress"].(string)
	if privateIP == "" {
		privateIP, _ = existingProps["privateIPAddress"].(string)
	}
	if privateIP == "" {
		privateIP = nextPrivateIP()
	}

	ipProps := map[string]interface{}{
		"provisioningState":         "Succeeded",
		"privateIPAddress":          privateIP,
		"privateIPAllocationMethod": allocationMethod,
		"privateIPAddressVersion":   addressVersion,
		"primary":                   primary,
	}

	if v, ok := props["primary"]; ok {
		ipProps["primary"] = v
	} else if v, ok := existingProps["primary"]; ok {
		ipProps["primary"] = v
	}

	optionalProps(ipProps, props,
		"subnet",
		"publicIPAddress",
		"applicationGatewayBackendAddressPools",
		"applicationSecurityGroups",
		"gatewayLoadBalancer",
		"loadBalancerBackendAddressPools",
		"loadBalancerInboundNatRules",
		"privateLinkConnectionProperties",
	)

	id := parentID + "/ipConfigurations/" + name
	return map[string]interface{}{
		"id":         id,
		"name":       name,
		"type":       "Microsoft.Network/networkInterfaces/ipConfigurations",
		"etag":       "W/\"miniblue\"",
		"properties": ipProps,
	}
}

func buildIPConfigurations(parentID string, props map[string]interface{}, existing map[string]interface{}) []interface{} {
	inputConfigs := asArray(props["ipConfigurations"])
	configs := make([]interface{}, 0, len(inputConfigs))
	for i, item := range inputConfigs {
		inputConfig := asMap(item)
		name, _ := inputConfig["name"].(string)
		if name == "" {
			name = fmt.Sprintf("ipconfig%d", i+1)
		}
		configs = append(configs, buildIPConfiguration(parentID, name, inputConfig, i == 0, existingIPConfig(existing, name)))
	}
	return configs
}

func buildResponse(sub, rg, name string, input map[string]interface{}, existing map[string]interface{}) map[string]interface{} {
	id := resourceID(sub, rg, name)

	props := asMap(input["properties"])
	if props == nil {
		props = map[string]interface{}{}
	}
	existingProps := asMap(existing["properties"])

	location, _ := input["location"].(string)
	if location == "" {
		location, _ = existing["location"].(string)
	}
	if location == "" {
		location = "eastus"
	}

	tags := asMap(input["tags"])
	if tags == nil {
		tags = asMap(existing["tags"])
	}
	if tags == nil {
		tags = map[string]interface{}{}
	}

	resourceGuid, _ := existingProps["resourceGuid"].(string)
	if resourceGuid == "" {
		resourceGuid = uuid.New().String()
	}

	macAddress, _ := existingProps["macAddress"].(string)
	if macAddress == "" {
		macAddress = strings.ReplaceAll(strings.ToUpper(uuid.New().String()[:17]), "-", "")
	}

	dnsSettings := asMap(props["dnsSettings"])
	if dnsSettings == nil {
		dnsSettings = asMap(existingProps["dnsSettings"])
	}
	if dnsSettings == nil {
		dnsSettings = map[string]interface{}{
			"dnsServers":               []interface{}{},
			"appliedDnsServers":        []interface{}{},
			"internalDomainNameSuffix": "internal.cloudapp.net",
		}
	}

	nicProps := map[string]interface{}{
		"provisioningState":           "Succeeded",
		"resourceGuid":                resourceGuid,
		"ipConfigurations":            buildIPConfigurations(id, props, existing),
		"dnsSettings":                 dnsSettings,
		"macAddress":                  macAddress,
		"primary":                     true,
		"enableAcceleratedNetworking": false,
		"enableIPForwarding":          false,
		"disableTcpStateTracking":     false,
		"hostedWorkloads":             []interface{}{},
		"tapConfigurations":           []interface{}{},
		"nicType":                     "Standard",
		"allowPort25Out":              true,
	}

	for _, field := range []string{"primary", "enableAcceleratedNetworking", "enableIPForwarding", "disableTcpStateTracking"} {
		if v, ok := props[field]; ok {
			nicProps[field] = v
		} else if v, ok := existingProps[field]; ok {
			nicProps[field] = v
		}
	}

	optionalProps(nicProps, props,
		"networkSecurityGroup",
		"virtualMachine",
		"dscpConfiguration",
		"migrationPhase",
		"workloadType",
		"auxiliaryMode",
		"auxiliarySku",
	)

	return map[string]interface{}{
		"id":         id,
		"name":       name,
		"type":       "Microsoft.Network/networkInterfaces",
		"location":   location,
		"tags":       tags,
		"etag":       "W/\"miniblue\"",
		"properties": nicProps,
	}
}

func copyMap(src map[string]interface{}) map[string]interface{} {
	dst := map[string]interface{}{}
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func mergePatch(existing, patch map[string]interface{}) map[string]interface{} {
	merged := copyMap(existing)
	for k, v := range patch {
		if k == "properties" {
			props := copyMap(asMap(existing["properties"]))
			for pk, pv := range asMap(v) {
				props[pk] = pv
			}
			merged[k] = props
			continue
		}
		merged[k] = v
	}
	return merged
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "networkInterfaceName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	if input == nil {
		input = map[string]interface{}{}
	}

	k := h.key(sub, rg, name)
	existing, exists, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	nic := buildResponse(sub, rg, name, input, existing)
	if err := h.store.Put(k, nic); err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.refreshReferences(sub, rg); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, nic)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "networkInterfaceName")

	k := h.key(sub, rg, name)
	existingMap, ok, err := store.GetAs[map[string]interface{}](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/networkInterfaces", name)
		return
	}

	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	if patch == nil {
		patch = map[string]interface{}{}
	}

	nic := buildResponse(sub, rg, name, mergePatch(existingMap, patch), existingMap)
	if err := h.store.Put(k, nic); err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.refreshReferences(sub, rg); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, nic)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "networkInterfaceName")

	v, ok, err := store.GetAs[map[string]interface{}](h.store, h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/networkInterfaces", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "networkInterfaceName")

	deleted, err := h.store.Remove(h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Network/networkInterfaces", name)
		return
	}
	if err := h.refreshReferences(sub, rg); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("nic:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) ListInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, err := h.scanItems("nic:" + sub + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func reference(id string) map[string]interface{} {
	return map[string]interface{}{"id": id}
}

func idFromRef(v interface{}) string {
	m := asMap(v)
	id, _ := m["id"].(string)
	return id
}

type keyedResource struct {
	key  string
	orig []byte
	val  map[string]interface{}
}

func (h *Handler) scanMaps(prefix string) ([]keyedResource, error) {
	kvs, err := h.store.Scan(prefix)
	if err != nil {
		return nil, err
	}
	out := make([]keyedResource, 0, len(kvs))
	for _, kv := range kvs {
		var m map[string]interface{}
		if err := json.Unmarshal(kv.Value, &m); err != nil {
			return nil, err
		}
		if m != nil {
			orig, err := json.Marshal(m)
			if err != nil {
				return nil, err
			}
			out = append(out, keyedResource{key: kv.Key, orig: orig, val: m})
		}
	}
	return out, nil
}

func (h *Handler) saveMaps(items []keyedResource) error {
	for _, item := range items {
		updated, err := json.Marshal(item.val)
		if err != nil {
			return err
		}
		if bytes.Equal(updated, item.orig) {
			continue
		}
		if err := h.store.Put(item.key, item.val); err != nil {
			return err
		}
	}
	return nil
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
		log.Printf("networkinterfaces: write response: %v", err)
	}
}

func (h *Handler) refreshReferences(sub, rg string) error {
	subnets, err := h.scanMaps("subnet:" + sub + ":" + rg + ":")
	if err != nil {
		return err
	}
	publicIPs, err := h.scanMaps("publicip:" + sub + ":" + rg + ":")
	if err != nil {
		return err
	}
	nsgs, err := h.scanMaps("nsg:" + sub + ":" + rg + ":")
	if err != nil {
		return err
	}
	nics, err := h.scanMaps("nic:" + sub + ":" + rg + ":")
	if err != nil {
		return err
	}

	for _, item := range subnets {
		if props := asMap(item.val["properties"]); props != nil {
			props["ipConfigurations"] = []interface{}{}
		}
	}
	for _, item := range publicIPs {
		if props := asMap(item.val["properties"]); props != nil {
			props["ipConfiguration"] = nil
		}
	}
	for _, item := range nsgs {
		if props := asMap(item.val["properties"]); props != nil {
			props["networkInterfaces"] = []interface{}{}
		}
	}

	for _, nicItem := range nics {
		nic := nicItem.val
		nicID, _ := nic["id"].(string)
		props := asMap(nic["properties"])
		if nsgID := idFromRef(props["networkSecurityGroup"]); nsgID != "" {
			appendToMatchingResource(nsgs, nsgID, "networkInterfaces", reference(nicID))
		}
		for _, cfgItem := range asArray(props["ipConfigurations"]) {
			cfg := asMap(cfgItem)
			cfgID, _ := cfg["id"].(string)
			cfgProps := asMap(cfg["properties"])
			if subnetID := idFromRef(cfgProps["subnet"]); subnetID != "" {
				appendToMatchingResource(subnets, subnetID, "ipConfigurations", reference(cfgID))
			}
			if publicIPID := idFromRef(cfgProps["publicIPAddress"]); publicIPID != "" {
				setOnMatchingResource(publicIPs, publicIPID, "ipConfiguration", reference(cfgID))
			}
		}
	}

	if err := h.saveMaps(subnets); err != nil {
		return err
	}
	if err := h.saveMaps(publicIPs); err != nil {
		return err
	}
	return h.saveMaps(nsgs)
}

func appendToMatchingResource(resources []keyedResource, targetID, property string, ref map[string]interface{}) {
	for _, item := range resources {
		id, _ := item.val["id"].(string)
		if !strings.EqualFold(id, targetID) {
			continue
		}
		props := asMap(item.val["properties"])
		props[property] = append(asArray(props[property]), ref)
		return
	}
}

func setOnMatchingResource(resources []keyedResource, targetID, property string, ref map[string]interface{}) {
	for _, item := range resources {
		id, _ := item.val["id"].(string)
		if !strings.EqualFold(id, targetID) {
			continue
		}
		props := asMap(item.val["properties"])
		props[property] = ref
		return
	}
}
