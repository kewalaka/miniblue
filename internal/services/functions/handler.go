package functions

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

type FunctionApp struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Location   string `json:"location"`
	Kind       string `json:"kind"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
		DefaultHostName   string `json:"defaultHostName"`
		State             string `json:"state"`
		Enabled           bool   `json:"enabled"`
	} `json:"properties"`
}

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Web/sites", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{name}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
		})
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[functions] failed to write JSON response: %v", err)
	}
}

func (h *Handler) key(sub, rg, name string) string {
	return "func:" + sub + ":" + rg + ":" + name
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	var fn FunctionApp
	if err := json.NewDecoder(r.Body).Decode(&fn); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Invalid request body: "+err.Error())
		return
	}
	fn.ID = "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name
	fn.Name = name
	fn.Type = "Microsoft.Web/sites"
	fn.Kind = "functionapp"
	fn.Properties.ProvisioningState = "Succeeded"
	fn.Properties.DefaultHostName = name + ".azurewebsites.net"
	fn.Properties.State = "Running"
	fn.Properties.Enabled = true

	k := h.key(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, fn); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, fn)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	v, ok, err := store.GetAs[any](h.store, h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Web/sites", name)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	removed, err := h.store.Remove(h.key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.Web/sites", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	kvs, err := h.store.Scan("func:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	items := make([]interface{}, 0, len(kvs))
	for _, kv := range kvs {
		var item interface{}
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			azerr.Write(w, err)
			return
		}
		items = append(items, item)
	}
	writeJSON(w, map[string]interface{}{"value": items})
}
