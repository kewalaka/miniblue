package sqldb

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
		log.Printf("sqldb write response: %v", err)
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
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.Sql/servers", func(r chi.Router) {
		r.Get("/", h.ListServers)
		r.Route("/{serverName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateServer)
			r.Get("/", h.GetServer)
			r.Delete("/", h.DeleteServer)
			r.Route("/databases", func(r chi.Router) {
				r.Get("/", h.ListDatabases)
				r.Route("/{dbName}", func(r chi.Router) {
					r.Put("/", h.CreateOrUpdateDatabase)
					r.Get("/", h.GetDatabase)
					r.Delete("/", h.DeleteDatabase)
				})
			})
		})
	})
}

func (h *Handler) serverKey(sub, rg, name string) string {
	return "sqldb:server:" + sub + ":" + rg + ":" + name
}

func (h *Handler) dbKey(sub, rg, server, db string) string {
	return "sqldb:db:" + sub + ":" + rg + ":" + server + ":" + db
}

func buildServerResponse(sub, rg, name string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Sql/servers/" + name

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	adminLogin := "miniblue"
	if props, ok := input["properties"].(map[string]interface{}); ok {
		if v, ok := props["administratorLogin"].(string); ok && v != "" {
			adminLogin = v
		}
	}

	return map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.Sql/servers",
		"location": location,
		"properties": map[string]interface{}{
			"fullyQualifiedDomainName": "localhost",
			"state":                    "Ready",
			"version":                  "12.0",
			"administratorLogin":       adminLogin,
			"provisioningState":        "Succeeded",
		},
	}
}

func buildDatabaseResponse(sub, rg, server, db string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Sql/servers/" + server + "/databases/" + db

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	return map[string]interface{}{
		"id":       id,
		"name":     db,
		"type":     "Microsoft.Sql/servers/databases",
		"location": location,
		"properties": map[string]interface{}{
			"status":                      "Online",
			"collation":                   "SQL_Latin1_General_CP1_CI_AS",
			"maxSizeBytes":                2147483648,
			"currentServiceObjectiveName": "Basic",
			"provisioningState":           "Succeeded",
		},
		"sku": map[string]interface{}{
			"name":     "Basic",
			"tier":     "Basic",
			"capacity": 5,
		},
	}
}

func (h *Handler) CreateOrUpdateServer(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "serverName")

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	srv := buildServerResponse(sub, rg, name, input)
	k := h.serverKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, srv); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, srv)
}

func (h *Handler) GetServer(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "serverName")

	v, ok, err := store.GetAs[any](h.store, h.serverKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Sql/servers", name)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteServer(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "serverName")

	deleted, err := h.store.Remove(h.serverKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Sql/servers", name)
		return
	}
	// Clean up databases under this server
	if _, err := h.store.RemovePrefix(h.dbKey(sub, rg, name, "")); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListServers(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, err := h.scanItems("sqldb:server:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateDatabase(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	dbName := chi.URLParam(r, "dbName")

	_, serverExists, err := h.store.Lookup(h.serverKey(sub, rg, server))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !serverExists {
		azerr.NotFound(w, "Microsoft.Sql/servers", server)
		return
	}

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}

	db := buildDatabaseResponse(sub, rg, server, dbName, input)
	k := h.dbKey(sub, rg, server, dbName)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, db); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, db)
}

func (h *Handler) GetDatabase(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	dbName := chi.URLParam(r, "dbName")

	v, ok, err := store.GetAs[any](h.store, h.dbKey(sub, rg, server, dbName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.Sql/servers/databases", dbName)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (h *Handler) DeleteDatabase(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	dbName := chi.URLParam(r, "dbName")

	deleted, err := h.store.Remove(h.dbKey(sub, rg, server, dbName))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.Sql/servers/databases", dbName)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListDatabases(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	items, err := h.scanItems(h.dbKey(sub, rg, server, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}
