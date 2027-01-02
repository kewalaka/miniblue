package resourcegroups

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/arm"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type ResourceGroup struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Location   string            `json:"location"`
	Tags       map[string]string `json:"tags,omitempty"`
	Properties struct {
		ProvisioningState string `json:"provisioningState"`
	} `json:"properties"`
}

// Cleaner removes the resources one service owns in a resource group. Services
// export their own and the server passes them in, so this package does not
// import them.
type Cleaner func(sub, rg string)

type Handler struct {
	store    *store.Store
	engine   *arm.Engine
	cleaners []Cleaner
}

// NewHandler returns a handler whose delete runs engine scope cleanup (when
// eng is non-nil) followed by the legacy cleaners in order.
func NewHandler(s *store.Store, eng *arm.Engine, cleaners ...Cleaner) *Handler {
	return &Handler{store: s, engine: eng, cleaners: cleaners}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourcegroups", func(r chi.Router) {
		r.Get("/", h.List)
		r.Route("/{resourceGroupName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdate)
			r.Patch("/", h.Update)
			r.Get("/", h.Get)
			r.Delete("/", h.Delete)
			r.Head("/", h.CheckExistence)
			r.Get("/resources", h.ListResources)
		})
	})
	// Async operation status polling endpoint
	r.Get("/subscriptions/{subscriptionId}/operationresults/*", h.OperationResult)
}

func (h *Handler) key(sub, name string) string {
	return "rg:" + sub + ":" + name
}

func (h *Handler) CreateOrUpdate(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	name := chi.URLParam(r, "resourceGroupName")

	var input struct {
		Location string            `json:"location"`
		Tags     map[string]string `json:"tags,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	if input.Location == "" {
		azerr.BadRequest(w, "The location property is required for resource group creation.")
		return
	}

	k := h.key(sub, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}

	rg := ResourceGroup{
		ID:       "/subscriptions/" + sub + "/resourceGroups/" + name,
		Name:     name,
		Type:     "Microsoft.Resources/resourceGroups",
		Location: input.Location,
		Tags:     input.Tags,
	}
	rg.Properties.ProvisioningState = "Succeeded"

	if err := h.store.Put(k, rg); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		// Azure returns 200 for update of existing resource group
		status = http.StatusOK
	}
	writeJSON(w, status, rg)
}

func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	name := chi.URLParam(r, "resourceGroupName")

	k := h.key(sub, name)
	rg, ok, err := store.GetAs[ResourceGroup](h.store, k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Resources/resourceGroups", name)
		return
	}

	var patch struct {
		Tags map[string]string `json:"tags,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	if patch.Tags != nil {
		rg.Tags = patch.Tags
	}

	if err := h.store.Put(k, rg); err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rg)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	name := chi.URLParam(r, "resourceGroupName")

	rg, ok, err := store.GetAs[ResourceGroup](h.store, h.key(sub, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Resources/resourceGroups", name)
		return
	}
	writeJSON(w, http.StatusOK, rg)
}

func (h *Handler) CheckExistence(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	name := chi.URLParam(r, "resourceGroupName")

	exists, err := h.exists(sub, name)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if exists {
		w.WriteHeader(http.StatusNoContent)
	} else {
		w.WriteHeader(http.StatusNotFound)
	}
}

func (h *Handler) exists(sub, name string) (bool, error) {
	_, ok, err := h.store.Lookup(h.key(sub, name))
	return ok, err
}

func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	name := chi.URLParam(r, "resourceGroupName")

	k := h.key(sub, name)
	deleted, err := h.store.Remove(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Resources/resourceGroups", name)
		return
	}

	if h.engine != nil {
		rgID, err := arm.ParseID("/subscriptions/" + sub + "/resourceGroups/" + name)
		if err != nil {
			azerr.Write(w, err)
			return
		}
		if err := h.engine.DeleteScope(rgID); err != nil {
			azerr.Write(w, err)
			return
		}
	}

	// Also clean up resources in this resource group
	for _, clean := range h.cleaners {
		clean(sub, name)
	}

	// Async operation - return Location header for polling (Terraform requires this on 202)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	opURL := fmt.Sprintf("%s://%s/subscriptions/%s/operationresults/delete-rg-%s?api-version=2020-06-01", scheme, r.Host, sub, name)
	w.Header().Set("Location", opURL)
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	kvs, err := h.store.Scan("rg:" + sub + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	items := make([]ResourceGroup, 0, len(kvs))
	for _, kv := range kvs {
		var rg ResourceGroup
		if err := json.Unmarshal(kv.Value, &rg); err != nil {
			azerr.Write(w, err)
			return
		}
		items = append(items, rg)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

// ListResources returns resources within a resource group.
// The azurerm TF provider calls this before deleting a group.
func (h *Handler) ListResources(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": []interface{}{}})
}

// OperationResult returns 200 (completed) for async operation polling.
// Since miniblue operations are synchronous, all ops are already done.
func (h *Handler) OperationResult(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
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
		log.Printf("resourcegroups: write response: %v", err)
	}
}
