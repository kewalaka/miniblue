package dns

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type Zone struct {
	ID         string                 `json:"id"`
	Name       string                 `json:"name"`
	Type       string                 `json:"type"`
	Location   string                 `json:"location"`
	Tags       map[string]interface{} `json:"tags"`
	Properties ZoneProps              `json:"properties"`
}

type ZoneProps struct {
	NumberOfRecordSets int      `json:"numberOfRecordSets"`
	NameServers        []string `json:"nameServers"`
}

type RecordSet struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Type       string          `json:"type"`
	Properties json.RawMessage `json:"properties"`
}

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Network/dnsZones", func(r chi.Router) {
		r.Get("/", h.ListZones)
		r.Route("/{zoneName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateZone)
			r.Get("/", h.GetZone)
			r.Delete("/", h.DeleteZone)
			r.Route("/{recordType}/{recordName}", func(r chi.Router) {
				r.Put("/", h.CreateOrUpdateRecordSet)
				r.Get("/", h.GetRecordSet)
				r.Delete("/", h.DeleteRecordSet)
			})
		})
	})
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.Network/dnsZones", h.ListZonesInSubscription)
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[dns] failed to write JSON response: %v", err)
	}
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Invalid request body: "+err.Error())
		return false
	}
	return true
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

func (h *Handler) ListZonesInSubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, ok := h.scanValues(w, "dns:zone:"+sub+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) zoneKey(sub, rg, name string) string {
	return "dns:zone:" + sub + ":" + rg + ":" + name
}

func (h *Handler) recordKey(sub, rg, zone, rtype, name string) string {
	return "dns:record:" + sub + ":" + rg + ":" + zone + ":" + rtype + ":" + name
}

func (h *Handler) CreateOrUpdateZone(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "zoneName")

	var zone Zone
	if !decodeOptionalJSON(w, r, &zone) {
		return
	}
	zone.ID = "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/dnsZones/" + name
	zone.Name = name
	zone.Type = "Microsoft.Network/dnsZones"
	zone.Location = "global"
	if zone.Tags == nil {
		zone.Tags = map[string]interface{}{}
	}
	zone.Properties.NameServers = []string{"ns1-01.azure-dns.com.", "ns2-01.azure-dns.net."}

	k := h.zoneKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}

	// Count records for this zone
	records, err := h.store.Scan("dns:record:" + sub + ":" + rg + ":" + name + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	zone.Properties.NumberOfRecordSets = len(records)

	// Auto-create SOA and NS records (Azure always creates these for new zones)
	if !exists {
		soaProps, err := json.Marshal(map[string]interface{}{
			"TTL": 3600,
			"SOARecord": map[string]interface{}{
				"host":         "ns1-01.azure-dns.com.",
				"email":        "azuredns-hostmaster.microsoft.com",
				"serialNumber": 1,
				"refreshTime":  3600,
				"retryTime":    300,
				"expireTime":   2419200,
				"minimumTTL":   300,
			},
			"fqdn": name + ".",
		})
		if err != nil {
			azerr.Write(w, err)
			return
		}
		if err := h.store.Put(h.recordKey(sub, rg, name, "SOA", "@"), RecordSet{
			ID:         zone.ID + "/SOA/@",
			Name:       "@",
			Type:       "Microsoft.Network/dnsZones/SOA",
			Properties: json.RawMessage(soaProps),
		}); err != nil {
			azerr.Write(w, err)
			return
		}

		nsProps, err := json.Marshal(map[string]interface{}{
			"TTL":       172800,
			"NSRecords": []map[string]string{{"nsdname": "ns1-01.azure-dns.com."}, {"nsdname": "ns2-01.azure-dns.net."}},
			"fqdn":      name + ".",
		})
		if err != nil {
			azerr.Write(w, err)
			return
		}
		if err := h.store.Put(h.recordKey(sub, rg, name, "NS", "@"), RecordSet{
			ID:         zone.ID + "/NS/@",
			Name:       "@",
			Type:       "Microsoft.Network/dnsZones/NS",
			Properties: json.RawMessage(nsProps),
		}); err != nil {
			azerr.Write(w, err)
			return
		}

		zone.Properties.NumberOfRecordSets = 2
	}

	if err := h.store.Put(k, zone); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, zone)
}

func (h *Handler) GetZone(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "zoneName")

	v, ok, err := store.GetAs[any](h.store, h.zoneKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/dnsZones", name)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) DeleteZone(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "zoneName")

	removed, err := h.store.Remove(h.zoneKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.Network/dnsZones", name)
		return
	}
	// Clean up all records in the zone
	if _, err := h.store.RemovePrefix("dns:record:" + sub + ":" + rg + ":" + name + ":"); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListZones(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, ok := h.scanValues(w, "dns:zone:"+sub+":"+rg+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateRecordSet(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	zoneName := chi.URLParam(r, "zoneName")
	recordType := chi.URLParam(r, "recordType")
	recordName := chi.URLParam(r, "recordName")

	// Verify parent zone exists
	_, zoneExists, err := h.store.Lookup(h.zoneKey(sub, rg, zoneName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !zoneExists {
		azerr.NotFound(w, "Microsoft.Network/dnsZones", zoneName)
		return
	}

	// Read raw properties to support any record type
	var raw map[string]json.RawMessage
	if !decodeOptionalJSON(w, r, &raw) {
		return
	}

	rs := RecordSet{
		ID:         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Network/dnsZones/" + zoneName + "/" + recordType + "/" + recordName,
		Name:       recordName,
		Type:       "Microsoft.Network/dnsZones/" + recordType,
		Properties: raw["properties"],
	}

	k := h.recordKey(sub, rg, zoneName, recordType, recordName)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, rs); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, rs)
}

func (h *Handler) GetRecordSet(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	zoneName := chi.URLParam(r, "zoneName")
	recordType := chi.URLParam(r, "recordType")
	recordName := chi.URLParam(r, "recordName")

	v, ok, err := store.GetAs[any](h.store, h.recordKey(sub, rg, zoneName, recordType, recordName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Network/dnsZones/"+recordType, recordName)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) DeleteRecordSet(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	zoneName := chi.URLParam(r, "zoneName")
	recordType := chi.URLParam(r, "recordType")
	recordName := chi.URLParam(r, "recordName")

	removed, err := h.store.Remove(h.recordKey(sub, rg, zoneName, recordType, recordName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.Network/dnsZones/"+recordType, recordName)
		return
	}
	w.WriteHeader(http.StatusOK)
}
