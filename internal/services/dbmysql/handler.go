package dbmysql

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	_ "github.com/go-sql-driver/mysql"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

var validName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.DBforMySQL/flexibleServers", func(r chi.Router) {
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
	return "dbmysql:server:" + sub + ":" + rg + ":" + name
}

func (h *Handler) dbKey(sub, rg, server, db string) string {
	return "dbmysql:db:" + sub + ":" + rg + ":" + server + ":" + db
}

func mysqlURL() string {
	return os.Getenv("MYSQL_URL")
}

func openAdmin() (*sql.DB, error) {
	return sql.Open("mysql", mysqlURL())
}

func hostPort() (string, string) {
	raw := mysqlURL()
	if raw == "" {
		return "localhost", "3306"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "localhost", "3306"
	}
	host := u.Hostname()
	port := u.Port()
	if host == "" {
		host = "localhost"
	}
	if port == "" {
		port = "3306"
	}
	return host, port
}

func execDDL(stmt string) error {
	db, err := openAdmin()
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf("dbmysql: close admin db: %v", closeErr)
		}
	}()
	_, err = db.Exec(stmt)
	return err
}

func dbExists(name string) (bool, error) {
	db, err := openAdmin()
	if err != nil {
		return false, err
	}
	defer func() {
		if closeErr := db.Close(); closeErr != nil {
			log.Printf("dbmysql: close admin db: %v", closeErr)
		}
	}()
	var exists bool
	err = db.QueryRow("SELECT EXISTS(SELECT SCHEMA_NAME FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = ?)", name).Scan(&exists)
	return exists, err
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("dbmysql: failed to write JSON response: %v", err)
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

func buildServerResponse(sub, rg, name string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.DBforMySQL/flexibleServers/" + name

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

	host, port := hostPort()
	fqdn := host
	if port != "3306" {
		fqdn = fmt.Sprintf("%s:%s", host, port)
	}

	return map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.DBforMySQL/flexibleServers",
		"location": location,
		"properties": map[string]interface{}{
			"fullyQualifiedDomainName": fqdn,
			"state":                    "Ready",
			"version":                  "8.0",
			"administratorLogin":       adminLogin,
			"storage": map[string]interface{}{
				"storageSizeGB": 20,
			},
			"provisioningState": "Succeeded",
		},
		"sku": map[string]interface{}{
			"name": "Standard_B1ms",
			"tier": "Burstable",
		},
	}
}

func buildDatabaseResponse(sub, rg, server, db string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.DBforMySQL/flexibleServers/" + server + "/databases/" + db

	charset := "utf8mb4"
	collation := "utf8mb4_0900_ai_ci"
	if props, ok := input["properties"].(map[string]interface{}); ok {
		if v, ok := props["charset"].(string); ok && v != "" {
			charset = v
		}
		if v, ok := props["collation"].(string); ok && v != "" {
			collation = v
		}
	}

	return map[string]interface{}{
		"id":   id,
		"name": db,
		"type": "Microsoft.DBforMySQL/flexibleServers/databases",
		"properties": map[string]interface{}{
			"charset":           charset,
			"collation":         collation,
			"provisioningState": "Succeeded",
		},
	}
}

func (h *Handler) CreateOrUpdateServer(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "serverName")

	if !validName.MatchString(name) {
		azerr.BadRequest(w, "Invalid server name.")
		return
	}

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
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

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, srv)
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
		azerr.NotFound(w, "Microsoft.DBforMySQL/flexibleServers", name)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) DeleteServer(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "serverName")

	k := h.serverKey(sub, rg, name)
	removed, err := h.store.Remove(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.DBforMySQL/flexibleServers", name)
		return
	}

	prefix := h.dbKey(sub, rg, name, "")
	if mysqlURL() != "" {
		kvs, err := h.store.Scan(prefix)
		if err != nil {
			azerr.Write(w, err)
			return
		}
		for _, kv := range kvs {
			var db struct {
				Name string `json:"name"`
			}
			if err := json.Unmarshal(kv.Value, &db); err != nil {
				azerr.Write(w, err)
				return
			}
			if db.Name != "" {
				if err := execDDL(fmt.Sprintf("DROP DATABASE IF EXISTS %s", quoteIdent(db.Name))); err != nil {
					log.Printf("dbmysql: warning: failed to drop database %s: %v", db.Name, err)
				}
			}
		}
	}

	if _, err := h.store.RemovePrefix(prefix); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListServers(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, ok := h.scanValues(w, "dbmysql:server:"+sub+":"+rg+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) CreateOrUpdateDatabase(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	dbName := chi.URLParam(r, "dbName")

	if !validName.MatchString(dbName) {
		azerr.BadRequest(w, "Invalid database name.")
		return
	}

	_, serverExists, err := h.store.Lookup(h.serverKey(sub, rg, server))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !serverExists {
		azerr.NotFound(w, "Microsoft.DBforMySQL/flexibleServers", server)
		return
	}

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	k := h.dbKey(sub, rg, server, dbName)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}

	if mysqlURL() != "" && !exists {
		already, err := dbExists(dbName)
		if err != nil {
			log.Printf("dbmysql: warning: could not check existence of %s: %v", dbName, err)
		}
		if !already {
			if err := execDDL(fmt.Sprintf("CREATE DATABASE %s", quoteIdent(dbName))); err != nil {
				azerr.WriteError(w, http.StatusInternalServerError, "InternalError",
					fmt.Sprintf("Failed to create database: %v", err))
				return
			}
		}
	}

	db := buildDatabaseResponse(sub, rg, server, dbName, input)
	if err := h.store.Put(k, db); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, db)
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
		azerr.NotFound(w, "Microsoft.DBforMySQL/flexibleServers/databases", dbName)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) DeleteDatabase(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	dbName := chi.URLParam(r, "dbName")

	k := h.dbKey(sub, rg, server, dbName)
	removed, err := h.store.Remove(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.DBforMySQL/flexibleServers/databases", dbName)
		return
	}

	if mysqlURL() != "" {
		if err := execDDL(fmt.Sprintf("DROP DATABASE IF EXISTS %s", quoteIdent(dbName))); err != nil {
			log.Printf("dbmysql: warning: failed to drop database %s: %v", dbName, err)
		}
	}

	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListDatabases(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	server := chi.URLParam(r, "serverName")
	items, ok := h.scanValues(w, h.dbKey(sub, rg, server, ""))
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func quoteIdent(s string) string {
	return "`" + strings.ReplaceAll(s, "`", "``") + "`"
}
