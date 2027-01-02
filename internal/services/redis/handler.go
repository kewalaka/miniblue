package redis

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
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
		log.Printf("redis write response: %v", err)
	}
}

func (h *Handler) scanItems(prefix string) ([]any, error) {
	entries, err := h.store.Scan(prefix)
	if err != nil {
		return nil, err
	}
	items := make([]any, 0, len(entries))
	for _, kv := range entries {
		var item any
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Cache/redis", func(r chi.Router) {
		r.Get("/", h.ListCaches)
		r.Route("/{cacheName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateCache)
			r.Get("/", h.GetCache)
			r.Delete("/", h.DeleteCache)
			r.Post("/listKeys", h.ListKeys)
		})
	})
}

func (h *Handler) cacheKey(sub, rg, name string) string {
	return "redis:" + sub + ":" + rg + ":" + name
}

func redisHostPort() (string, string) {
	redisURL := os.Getenv("REDIS_URL")
	if redisURL == "" {
		return "localhost", "6379"
	}
	u, err := url.Parse(redisURL)
	if err != nil {
		return "localhost", "6379"
	}
	host := u.Hostname()
	port := u.Port()
	if host == "" {
		host = "localhost"
	}
	if port == "" {
		port = "6379"
	}
	return host, port
}

func checkRedisConnectivity(host, port string) bool {
	conn, err := net.Dial("tcp", net.JoinHostPort(host, port))
	if err != nil {
		return false
	}
	if err := conn.Close(); err != nil {
		log.Printf("redis connectivity close: %v", err)
	}
	return true
}

func buildCacheResponse(sub, rg, name, host, port string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Cache/redis/" + name
	portNum := 6379
	if port != "" {
		if n, err := strconv.Atoi(port); err == nil {
			portNum = n
		}
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	props, _ := input["properties"].(map[string]interface{})
	sku, _ := props["sku"].(map[string]interface{})
	if sku == nil {
		sku = map[string]interface{}{"name": "Basic", "family": "C", "capacity": 1}
	}

	return map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.Cache/redis",
		"location": location,
		"tags":     tags,
		"properties": map[string]interface{}{
			"provisioningState":   "Succeeded",
			"hostName":            host,
			"port":                portNum,
			"sslPort":             6380,
			"redisVersion":        "7.2",
			"sku":                 sku,
			"enableNonSslPort":    true,
			"publicNetworkAccess": "Enabled",
		},
	}
}

func (h *Handler) CreateOrUpdateCache(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "cacheName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	host, port := redisHostPort()

	// If REDIS_URL is set, verify connectivity
	if os.Getenv("REDIS_URL") != "" {
		if !checkRedisConnectivity(host, port) {
			azerr.WriteError(w, http.StatusServiceUnavailable, "RedisUnreachable",
				"Cannot connect to Redis at "+net.JoinHostPort(host, port))
			return
		}
	}

	cache := buildCacheResponse(sub, rg, name, host, port, input)
	k := h.cacheKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, cache); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, cache)
}

func (h *Handler) GetCache(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "cacheName")

	v, ok, err := store.GetAs[any](h.store, h.cacheKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Cache/redis", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteCache(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "cacheName")

	deleted, err := h.store.Remove(h.cacheKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Cache/redis", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListCaches(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("redis:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) ListKeys(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "cacheName")

	_, exists, err := h.store.Lookup(h.cacheKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "Microsoft.Cache/redis", name)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"primaryKey":   "miniblue-redis-key",
		"secondaryKey": "miniblue-redis-key-2",
	})
}
