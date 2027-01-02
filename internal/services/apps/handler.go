package apps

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

const (
	APIVersion = "2024-03-01"
)

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	h.RegisterManagedEnvironments(r)
	h.RegisterContainerApps(r)
	h.RegisterJobs(r)
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[apps] failed to write JSON response: %v", err)
	}
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Could not parse request body.")
		return false
	}
	return true
}

func (h *Handler) getMap(w http.ResponseWriter, key, resourceType, name string) (map[string]any, bool) {
	val, ok, err := store.GetAs[map[string]any](h.store, key)
	if err != nil {
		azerr.Write(w, err)
		return nil, false
	}
	if !ok || val == nil {
		azerr.NotFound(w, resourceType, name)
		return nil, false
	}
	return val, true
}

func (h *Handler) scanValues(w http.ResponseWriter, prefix string) ([]any, bool) {
	kvs, err := h.store.Scan(prefix)
	if err != nil {
		azerr.Write(w, err)
		return nil, false
	}
	items := make([]any, 0, len(kvs))
	for _, kv := range kvs {
		var item any
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			azerr.Write(w, err)
			return nil, false
		}
		items = append(items, item)
	}
	return items, true
}
