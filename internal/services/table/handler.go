package table

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kewalaka/miniblue/internal/storageauth"
	"github.com/kewalaka/miniblue/internal/store"
)

func init() {
	// Azure Table Storage uses the HTTP MERGE method for merge/upsert entity
	// operations. chi/v5 only pre-registers RFC 7231/5789 methods.
	chi.RegisterMethod("MERGE")
}

// TableRecord is persisted metadata for an Azure Table Storage table.
type TableRecord struct {
	TableName string `json:"TableName"`
	CreatedAt string `json:"CreatedAt"`
}

// EntityRecord is the persisted representation of a Table Storage entity.
// User properties (including optional "*@odata.type" annotations) live flat in
// Properties so JSON persistence and OData serialization round-trip cleanly.
type EntityRecord struct {
	PartitionKey string         `json:"PartitionKey"`
	RowKey       string         `json:"RowKey"`
	Timestamp    string         `json:"Timestamp"`
	ETag         string         `json:"ETag"`
	Properties   map[string]any `json:"Properties"`
}

// UnmarshalJSON decodes numbers inside Properties as json.Number so 64-bit
// integers larger than 2^53 survive store round-trips without float64 rounding.
func (r *EntityRecord) UnmarshalJSON(data []byte) error {
	type alias EntityRecord
	var aux alias
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&aux); err != nil {
		return err
	}
	*r = EntityRecord(aux)
	return nil
}

type metadataLevel int

const (
	metadataMinimal metadataLevel = iota
	metadataNone
	metadataFull
)

// Option configures a Table Storage data-plane Handler.
type Option func(*Handler)

// WithDisableSharedKeyAuth disables SharedKey signature checks on ARM-backed accounts.
func WithDisableSharedKeyAuth(disabled bool) Option {
	return func(h *Handler) {
		h.disableSharedKeyAuth = disabled
	}
}

// WithKeyResolver overrides how ARM storage account keys are looked up.
func WithKeyResolver(fn storageauth.KeyResolver) Option {
	return func(h *Handler) {
		if fn != nil {
			h.keyResolver = fn
		}
	}
}

type Handler struct {
	store                *store.Store
	disableSharedKeyAuth bool
	keyResolver          storageauth.KeyResolver
	tsMu                 sync.Mutex
	lastNS               int64
}

func NewHandler(s *store.Store, opts ...Option) *Handler {
	h := &Handler{
		store:       s,
		keyResolver: storageauth.StoreKeyResolver(s),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/table/{accountName}", func(r chi.Router) {
		r.Use(h.tableSharedKeyAuth)
		for _, m := range []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodPatch,
			"MERGE",
			http.MethodDelete,
			http.MethodHead,
		} {
			r.Method(m, "/", http.HandlerFunc(h.dispatchServiceRoot))
			r.Method(m, "/*", http.HandlerFunc(h.dispatch))
		}
	})
}

func (h *Handler) tableSharedKeyAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.disableSharedKeyAuth || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		account := chi.URLParam(r, "accountName")
		k1, k2, hasKeys, err := h.keyResolver(account)
		if err != nil {
			h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
			return
		}
		if !hasKeys {
			next.ServeHTTP(w, r)
			return
		}
		if storageauth.VerifyTableSharedKey(r, account, k1, k2) ||
			storageauth.VerifyBlobSharedKey(r, account, k1, k2) {
			next.ServeHTTP(w, r)
			return
		}
		h.writeODataError(w, r, http.StatusForbidden, "AuthenticationFailed",
			"Server failed to authenticate the request. Make sure the value of Authorization header is formed correctly including the signature.")
	})
}

func (h *Handler) tableMetaKey(account, tableName string) string {
	return "table:meta:" + account + ":" + strings.ToLower(tableName)
}

func (h *Handler) entityPrefix(account, tableName string) string {
	return "table:entity:" + account + ":" + strings.ToLower(tableName) + ":"
}

func (h *Handler) entityKey(account, tableName, pk, rk string) string {
	return h.entityPrefix(account, tableName) + url.QueryEscape(pk) + ":" + url.QueryEscape(rk)
}

func (h *Handler) nextTimestampAndETag() (string, string) {
	h.tsMu.Lock()
	now := time.Now().UTC().UnixNano()
	if now <= h.lastNS {
		now = h.lastNS + 100 // 100ns = 1 Azure tick (7 fractional digits)
	}
	h.lastNS = now
	h.tsMu.Unlock()

	ts := time.Unix(0, now).UTC().Format("2006-01-02T15:04:05.0000000Z")
	etag := fmt.Sprintf(`W/"datetime'%s'"`, url.QueryEscape(ts))
	return ts, etag
}

func (h *Handler) dispatchServiceRoot(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("restype") == "service" && q.Get("comp") == "properties" {
		h.setCommonHeaders(w, r)
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusOK)
			if r.Method == http.MethodGet {
				// Status and headers are already committed.
				_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><StorageServiceProperties><Logging><Version>1.0</Version><Read>false</Read><Write>false</Write><RetentionPolicy><Enabled>false</Enabled></RetentionPolicy></Logging><HourMetrics><Version>1.0</Version><Enabled>false</Enabled><RetentionPolicy><Enabled>false</Enabled></RetentionPolicy></HourMetrics><MinuteMetrics><Version>1.0</Version><Enabled>false</Enabled><RetentionPolicy><Enabled>false</Enabled></RetentionPolicy></MinuteMetrics><Cors /></StorageServiceProperties>`))
			}
			return
		case http.MethodPut:
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}
	h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	method := effectiveMethod(r)
	rest := extractAccountRest(r, account)

	// Tables management collection: /Tables, /Tables(), /Tables('{tableName}')
	if rest == "Tables" || rest == "Tables()" {
		switch method {
		case http.MethodPost:
			h.createTableOData(w, r, account)
		case http.MethodGet:
			h.listTablesOData(w, r, account)
		default:
			h.writeODataError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The resource doesn't support specified Http Verb.")
		}
		return
	}

	if tableName, ok, err := parseTablesKeyClause(rest); ok {
		if err != nil {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
			return
		}
		switch method {
		case http.MethodGet:
			h.getTableOData(w, r, account, tableName)
		case http.MethodDelete:
			h.deleteTableOData(w, r, account, tableName)
		default:
			h.writeODataError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The resource doesn't support specified Http Verb.")
		}
		return
	}

	// Entity resource with OData key clause: /{tableName}(PartitionKey='...',RowKey='...')
	// or collection with empty parens: /{tableName}()
	if idx := strings.IndexByte(rest, '('); idx > 0 && strings.HasSuffix(rest, ")") {
		rawTable := rest[:idx]
		tableName, err := url.PathUnescape(rawTable)
		if err != nil || tableName == "" {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Invalid table name in request URI.")
			return
		}
		inside := rest[idx+1 : len(rest)-1]
		if inside == "" {
			switch method {
			case http.MethodGet:
				h.queryEntitiesOData(w, r, account, tableName)
			case http.MethodPost:
				h.insertEntityOData(w, r, account, tableName)
			default:
				h.writeODataError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The resource doesn't support specified Http Verb.")
			}
			return
		}

		pk, rk, err := parseEntityKeyClause(inside)
		if err != nil {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
			return
		}
		switch method {
		case http.MethodGet:
			h.getEntityOData(w, r, account, tableName, pk, rk)
		case http.MethodPut:
			h.replaceEntityOData(w, r, account, tableName, pk, rk)
		case "MERGE", http.MethodPatch:
			h.mergeEntityOData(w, r, account, tableName, pk, rk)
		case http.MethodDelete:
			h.deleteEntityOData(w, r, account, tableName, pk, rk)
		default:
			h.writeODataError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The resource doesn't support specified Http Verb.")
		}
		return
	}

	// Single-segment /{tableName}
	if !strings.Contains(rest, "/") && rest != "" {
		tableName, err := url.PathUnescape(rest)
		if err != nil || tableName == "" {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Invalid table name in request URI.")
			return
		}
		switch method {
		case http.MethodPost:
			h.insertEntityOData(w, r, account, tableName)
		case http.MethodGet:
			h.queryEntitiesOData(w, r, account, tableName)
		default:
			h.writeODataError(w, r, http.StatusMethodNotAllowed, "UnsupportedHttpVerb", "The resource doesn't support specified Http Verb.")
		}
		return
	}

	h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
}

func effectiveMethod(r *http.Request) string {
	m := strings.ToUpper(r.Method)
	if m == http.MethodPost {
		if override := strings.ToUpper(strings.TrimSpace(r.Header.Get("X-HTTP-Method"))); override != "" {
			return override
		}
	}
	return m
}

// extractAccountRest returns the percent-encoded path tail after "/table/{accountName}/".
// Using EscapedPath preserves "%2F" inside OData entity keys so it is not split as a path separator.
func extractAccountRest(r *http.Request, account string) string {
	ep := r.URL.EscapedPath()
	// Strip leading "/table/" (case-insensitive on "table").
	trimmed := strings.TrimPrefix(ep, "/")
	parts := strings.SplitN(trimmed, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSuffix(parts[2], "/")
}

func parseTablesKeyClause(rest string) (string, bool, error) {
	if !strings.HasPrefix(rest, "Tables(") || !strings.HasSuffix(rest, ")") {
		return "", false, nil
	}
	inside := rest[len("Tables(") : len(rest)-1]
	if inside == "" {
		return "", false, nil
	}
	val, nextPos, err := readODataQuotedValue(inside, 0)
	if err != nil {
		return "", true, fmt.Errorf("invalid table key syntax: %w", err)
	}
	if strings.TrimSpace(inside[nextPos:]) != "" {
		return "", true, fmt.Errorf("unexpected trailing characters in Tables key")
	}
	return val, true, nil
}

// parseEntityKeyClause parses "PartitionKey='...',RowKey='...'" (in either order)
// from an escaped URL segment, handling URL percent-encoding and OData '' escaping.
func parseEntityKeyClause(inside string) (pk, rk string, err error) {
	var hasPK, hasRK bool
	pos := 0
	for pos < len(inside) {
		for pos < len(inside) && (inside[pos] == ' ' || inside[pos] == '\t') {
			pos++
		}
		eq := strings.IndexByte(inside[pos:], '=')
		if eq < 0 {
			return "", "", fmt.Errorf("expected key=value in entity key clause")
		}
		keyName := strings.TrimSpace(inside[pos : pos+eq])
		pos += eq + 1
		for pos < len(inside) && (inside[pos] == ' ' || inside[pos] == '\t') {
			pos++
		}
		val, nextPos, err := readODataQuotedValue(inside, pos)
		if err != nil {
			return "", "", err
		}
		pos = nextPos
		switch keyName {
		case "PartitionKey":
			pk = val
			hasPK = true
		case "RowKey":
			rk = val
			hasRK = true
		default:
			return "", "", fmt.Errorf("unexpected key property %q", keyName)
		}
		for pos < len(inside) && (inside[pos] == ' ' || inside[pos] == '\t') {
			pos++
		}
		if pos < len(inside) {
			if inside[pos] == ',' {
				pos++
			} else if strings.HasPrefix(strings.ToUpper(inside[pos:]), "%2C") {
				pos += 3
			} else {
				return "", "", fmt.Errorf("expected ',' between key properties")
			}
		}
	}
	if !hasPK || !hasRK {
		return "", "", fmt.Errorf("both PartitionKey and RowKey must be specified")
	}
	return pk, rk, nil
}

// readODataQuotedValue reads an OData single-quoted string from an escaped URL
// segment, supporting both literal "'" delimiters and "%27" encoded delimiters,
// percent-decoding the content, and unescaping OData doubled single quotes.
func readODataQuotedValue(s string, pos int) (string, int, error) {
	if pos >= len(s) {
		return "", pos, fmt.Errorf("unexpected end of key value")
	}
	if s[pos] == '\'' {
		pos++
		start := pos
		for pos < len(s) {
			if s[pos] == '\'' {
				if pos+1 < len(s) && s[pos+1] == '\'' {
					pos += 2
					continue
				}
				raw := s[start:pos]
				pos++
				decoded, err := url.PathUnescape(raw)
				if err != nil {
					return "", pos, fmt.Errorf("invalid percent-encoding in key: %w", err)
				}
				return strings.ReplaceAll(decoded, "''", "'"), pos, nil
			}
			pos++
		}
		return "", pos, fmt.Errorf("unterminated single-quoted key value")
	}
	if strings.HasPrefix(strings.ToUpper(s[pos:]), "%27") {
		pos += 3
		start := pos
		for pos < len(s) {
			if strings.HasPrefix(strings.ToUpper(s[pos:]), "%27") {
				if strings.HasPrefix(strings.ToUpper(s[pos+3:]), "%27") {
					pos += 6
					continue
				}
				raw := s[start:pos]
				pos += 3
				decoded, err := url.PathUnescape(raw)
				if err != nil {
					return "", pos, fmt.Errorf("invalid percent-encoding in key: %w", err)
				}
				return strings.ReplaceAll(decoded, "''", "'"), pos, nil
			}
			pos++
		}
		return "", pos, fmt.Errorf("unterminated percent-encoded single-quoted key value")
	}
	return "", pos, fmt.Errorf("expected single-quoted string in key clause")
}

// ----- Table Management -----

func (h *Handler) createTableOData(w http.ResponseWriter, r *http.Request, account string) {
	var body struct {
		TableName string `json:"TableName"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Request body is not valid JSON.")
		return
	}
	name := strings.TrimSpace(body.TableName)
	if name == "" {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "TableName is required.")
		return
	}
	metaKey := h.tableMetaKey(account, name)
	_, exists, err := h.store.Lookup(metaKey)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if exists {
		h.writeODataError(w, r, http.StatusConflict, "TableAlreadyExists", "The table specified already exists.")
		return
	}

	rec := TableRecord{
		TableName: name,
		CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	if err := h.store.Set(metaKey, rec); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	base := h.accountBaseURL(r, account)
	loc := fmt.Sprintf("%s/Tables('%s')", base, url.PathEscape(name))
	h.setCommonHeaders(w, r)
	w.Header().Set("Location", loc)

	if preferNoContent(r) {
		w.Header().Set("Preference-Applied", "return-no-content")
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	level := parseMetadataLevel(r)
	resp := h.formatTableResponse(rec, base, level, true)
	h.writeJSON(w, r, http.StatusCreated, level, resp)
}

func (h *Handler) getTableOData(w http.ResponseWriter, r *http.Request, account, tableName string) {
	rec, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
		return
	}
	level := parseMetadataLevel(r)
	resp := h.formatTableResponse(rec, h.accountBaseURL(r, account), level, true)
	h.writeJSON(w, r, http.StatusOK, level, resp)
}

func (h *Handler) listTablesOData(w http.ResponseWriter, r *http.Request, account string) {
	q := r.URL.Query()
	var filter filterExpr
	if f := q.Get("$filter"); f != "" {
		var err error
		filter, err = parseFilter(f)
		if err != nil {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
			return
		}
	}
	top := -1
	if topStr := q.Get("$top"); topStr != "" {
		n, err := strconv.Atoi(topStr)
		if err != nil || n < 1 {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "$top must be a positive integer.")
			return
		}
		top = n
	}

	kvs, err := h.store.Scan("table:meta:" + account + ":")
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	tables := make([]TableRecord, 0, len(kvs))
	for _, kv := range kvs {
		var rec TableRecord
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
			return
		}
		if rec.TableName != "" {
			tables = append(tables, rec)
		}
	}
	sort.Slice(tables, func(i, j int) bool {
		return tables[i].TableName < tables[j].TableName
	})

	nextTable := q.Get("NextTableName")
	base := h.accountBaseURL(r, account)
	level := parseMetadataLevel(r)

	matched := make([]TableRecord, 0, len(tables))
	for _, rec := range tables {
		if nextTable != "" && rec.TableName < nextTable {
			continue
		}
		if filter != nil {
			ok, err := filter.eval(func(prop string) (any, string, bool) {
				if prop == "TableName" {
					return rec.TableName, "Edm.String", true
				}
				return nil, "", false
			})
			if err != nil {
				h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
				return
			}
			if !ok {
				continue
			}
		}
		matched = append(matched, rec)
	}

	h.setCommonHeaders(w, r)
	if top >= 0 && len(matched) > top {
		w.Header().Set("x-ms-continuation-NextTableName", matched[top].TableName)
		matched = matched[:top]
	}

	values := make([]map[string]any, 0, len(matched))
	for _, rec := range matched {
		values = append(values, h.formatTableResponse(rec, base, level, false))
	}

	resp := map[string]any{"value": values}
	if level != metadataNone {
		resp["odata.metadata"] = base + "/$metadata#Tables"
	}
	h.writeJSON(w, r, http.StatusOK, level, resp)
}

func (h *Handler) deleteTableOData(w http.ResponseWriter, r *http.Request, account, tableName string) {
	metaKey := h.tableMetaKey(account, tableName)
	deleted, err := h.store.Remove(metaKey)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !deleted {
		h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
		return
	}
	if _, err := h.store.RemoveByPrefix(h.entityPrefix(account, tableName)); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	h.setCommonHeaders(w, r)
	w.Header().Del("Content-Type")
	w.WriteHeader(http.StatusNoContent)
}

// ----- Entity Operations (OData v3) -----

func (h *Handler) insertEntityOData(w http.ResponseWriter, r *http.Request, account, tableName string) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Failed to read request body.")
		return
	}
	h.insertEntityFromBytes(w, r, account, tableName, raw)
}

func (h *Handler) insertEntityFromBytes(w http.ResponseWriter, r *http.Request, account, tableName string, raw []byte) {
	tableRec, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	payload, err := decodeEntityPayload(raw)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
		return
	}

	pkRaw, hasPK := payload["PartitionKey"]
	rkRaw, hasRK := payload["RowKey"]
	pk, pkOK := pkRaw.(string)
	rk, rkOK := rkRaw.(string)
	if !hasPK || !hasRK || !pkOK || !rkOK {
		h.writeODataError(w, r, http.StatusBadRequest, "PropertiesNeedValue", "The values are not specified for all properties in the entity.")
		return
	}

	ek := h.entityKey(account, tableName, pk, rk)
	_, exists, err := h.store.Lookup(ek)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if exists {
		h.writeODataError(w, r, http.StatusConflict, "EntityAlreadyExists", "The specified entity already exists.")
		return
	}

	props := sanitizeUserProperties(payload)
	ts, etag := h.nextTimestampAndETag()
	rec := EntityRecord{
		PartitionKey: pk,
		RowKey:       rk,
		Timestamp:    ts,
		ETag:         etag,
		Properties:   props,
	}
	if err := h.store.Set(ek, rec); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	base := h.accountBaseURL(r, account)
	loc := entityEditURL(base, tableRec.TableName, pk, rk)
	h.setCommonHeaders(w, r)
	w.Header().Set("ETag", etag)
	w.Header().Set("Location", loc)

	if preferNoContent(r) {
		w.Header().Set("Preference-Applied", "return-no-content")
		w.Header().Del("Content-Type")
		w.WriteHeader(http.StatusNoContent)
		return
	}

	level := parseMetadataLevel(r)
	resp := h.formatEntity(rec, base, tableRec.TableName, level, nil, true)
	h.writeJSON(w, r, http.StatusCreated, level, resp)
}

func (h *Handler) getEntityOData(w http.ResponseWriter, r *http.Request, account, tableName, pk, rk string) {
	tableRec, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	rec, ok, err := store.GetAs[EntityRecord](h.store, h.entityKey(account, tableName, pk, rk))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
		return
	}

	selectSet := parseSelect(r.URL.Query().Get("$select"))
	level := parseMetadataLevel(r)
	h.setCommonHeaders(w, r)
	w.Header().Set("ETag", rec.ETag)
	resp := h.formatEntity(rec, h.accountBaseURL(r, account), tableRec.TableName, level, selectSet, true)
	h.writeJSON(w, r, http.StatusOK, level, resp)
}

func (h *Handler) replaceEntityOData(w http.ResponseWriter, r *http.Request, account, tableName, pk, rk string) {
	if _, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName)); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	} else if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	ek := h.entityKey(account, tableName, pk, rk)
	existing, exists, err := store.GetAs[EntityRecord](h.store, ek)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		if !exists {
			h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
			return
		}
		if ifMatch != "*" && ifMatch != existing.ETag {
			h.writeODataError(w, r, http.StatusPreconditionFailed, "UpdateConditionNotSatisfied", "The update condition specified in the request was not satisfied.")
			return
		}
	}

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Failed to read request body.")
		return
	}
	payload, err := decodeEntityPayload(raw)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
		return
	}

	ts, etag := h.nextTimestampAndETag()
	rec := EntityRecord{
		PartitionKey: pk,
		RowKey:       rk,
		Timestamp:    ts,
		ETag:         etag,
		Properties:   sanitizeUserProperties(payload),
	}
	if err := h.store.Set(ek, rec); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	h.setCommonHeaders(w, r)
	w.Header().Set("ETag", etag)
	w.Header().Del("Content-Type")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) mergeEntityOData(w http.ResponseWriter, r *http.Request, account, tableName, pk, rk string) {
	if _, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName)); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	} else if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	ek := h.entityKey(account, tableName, pk, rk)
	existing, exists, err := store.GetAs[EntityRecord](h.store, ek)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		if !exists {
			h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
			return
		}
		if ifMatch != "*" && ifMatch != existing.ETag {
			h.writeODataError(w, r, http.StatusPreconditionFailed, "UpdateConditionNotSatisfied", "The update condition specified in the request was not satisfied.")
			return
		}
	}

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "Failed to read request body.")
		return
	}
	payload, err := decodeEntityPayload(raw)
	if err != nil {
		h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
		return
	}

	merged := make(map[string]any, len(existing.Properties)+len(payload))
	if exists {
		for k, v := range existing.Properties {
			merged[k] = v
		}
	}
	incoming := sanitizeUserProperties(payload)
	for k, v := range incoming {
		if strings.HasSuffix(k, "@odata.type") {
			continue
		}
		merged[k] = v
		typeKey := k + "@odata.type"
		if tv, hasType := incoming[typeKey]; hasType {
			merged[typeKey] = tv
		} else {
			delete(merged, typeKey)
		}
	}

	ts, etag := h.nextTimestampAndETag()
	rec := EntityRecord{
		PartitionKey: pk,
		RowKey:       rk,
		Timestamp:    ts,
		ETag:         etag,
		Properties:   merged,
	}
	if err := h.store.Set(ek, rec); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}

	h.setCommonHeaders(w, r)
	w.Header().Set("ETag", etag)
	w.Header().Del("Content-Type")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) deleteEntityOData(w http.ResponseWriter, r *http.Request, account, tableName, pk, rk string) {
	if _, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName)); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	} else if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	ek := h.entityKey(account, tableName, pk, rk)
	existing, exists, err := store.GetAs[EntityRecord](h.store, ek)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !exists {
		h.writeODataError(w, r, http.StatusNotFound, "ResourceNotFound", "The specified resource does not exist.")
		return
	}

	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" && ifMatch != "*" && ifMatch != existing.ETag {
		h.writeODataError(w, r, http.StatusPreconditionFailed, "UpdateConditionNotSatisfied", "The update condition specified in the request was not satisfied.")
		return
	}

	if _, err := h.store.Remove(ek); err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	h.setCommonHeaders(w, r)
	w.Header().Del("Content-Type")
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) queryEntitiesOData(w http.ResponseWriter, r *http.Request, account, tableName string) {
	tableRec, ok, err := store.GetAs[TableRecord](h.store, h.tableMetaKey(account, tableName))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if !ok {
		h.writeODataError(w, r, http.StatusNotFound, "TableNotFound", "The table specified does not exist.")
		return
	}

	q := r.URL.Query()
	var filter filterExpr
	if f := q.Get("$filter"); f != "" {
		filter, err = parseFilter(f)
		if err != nil {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
			return
		}
	}

	top := -1
	if topStr := q.Get("$top"); topStr != "" {
		n, err := strconv.Atoi(topStr)
		if err != nil || n < 1 {
			h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", "$top must be a positive integer.")
			return
		}
		top = n
	}

	selectSet := parseSelect(q.Get("$select"))
	nextPK := q.Get("NextPartitionKey")
	nextRK := q.Get("NextRowKey")

	kvs, err := h.store.Scan(h.entityPrefix(account, tableName))
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	entities := make([]EntityRecord, 0, len(kvs))
	for _, kv := range kvs {
		var rec EntityRecord
		if err := json.Unmarshal(kv.Value, &rec); err != nil {
			h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
			return
		}
		entities = append(entities, rec)
	}

	// Azure Table Storage returns entities ordered by PartitionKey asc, RowKey asc.
	sort.Slice(entities, func(i, j int) bool {
		if entities[i].PartitionKey != entities[j].PartitionKey {
			return entities[i].PartitionKey < entities[j].PartitionKey
		}
		return entities[i].RowKey < entities[j].RowKey
	})

	matched := make([]EntityRecord, 0, len(entities))
	for _, rec := range entities {
		if nextPK != "" || nextRK != "" {
			if rec.PartitionKey < nextPK || (rec.PartitionKey == nextPK && rec.RowKey < nextRK) {
				continue
			}
		}
		if filter != nil {
			pass, err := filter.eval(entityPropertyLookup(rec))
			if err != nil {
				h.writeODataError(w, r, http.StatusBadRequest, "InvalidInput", err.Error())
				return
			}
			if !pass {
				continue
			}
		}
		matched = append(matched, rec)
	}

	h.setCommonHeaders(w, r)
	if top >= 0 && len(matched) > top {
		next := matched[top]
		w.Header().Set("x-ms-continuation-NextPartitionKey", next.PartitionKey)
		w.Header().Set("x-ms-continuation-NextRowKey", next.RowKey)
		matched = matched[:top]
	}

	base := h.accountBaseURL(r, account)
	level := parseMetadataLevel(r)
	values := make([]map[string]any, 0, len(matched))
	for _, rec := range matched {
		values = append(values, h.formatEntity(rec, base, tableRec.TableName, level, selectSet, false))
	}

	resp := map[string]any{"value": values}
	if level != metadataNone {
		resp["odata.metadata"] = base + "/$metadata#" + tableRec.TableName
	}
	h.writeJSON(w, r, http.StatusOK, level, resp)
}

// ----- Helpers -----

func decodeEntityPayload(raw []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("request body is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("invalid JSON entity payload: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("invalid JSON entity payload: trailing data")
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func sanitizeUserProperties(payload map[string]any) map[string]any {
	props := make(map[string]any, len(payload))
	for k, v := range payload {
		if k == "PartitionKey" || k == "RowKey" || k == "Timestamp" || strings.HasPrefix(k, "odata.") {
			continue
		}
		if v == nil {
			continue
		}
		props[k] = v
	}
	return props
}

func entityPropertyLookup(rec EntityRecord) propertyLookup {
	return func(name string) (any, string, bool) {
		switch name {
		case "PartitionKey":
			return rec.PartitionKey, "Edm.String", true
		case "RowKey":
			return rec.RowKey, "Edm.String", true
		case "Timestamp":
			return rec.Timestamp, "Edm.DateTime", true
		}
		v, ok := rec.Properties[name]
		if !ok {
			return nil, "", false
		}
		edmType, _ := rec.Properties[name+"@odata.type"].(string)
		return v, edmType, true
	}
}

func parseSelect(raw string) map[string]bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	set := make(map[string]bool)
	for _, p := range strings.Split(raw, ",") {
		name := strings.TrimSpace(p)
		if name != "" {
			set[name] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

func parseMetadataLevel(r *http.Request) metadataLevel {
	accept := strings.ToLower(r.Header.Get("Accept"))
	switch {
	case strings.Contains(accept, "odata=nometadata"):
		return metadataNone
	case strings.Contains(accept, "odata=fullmetadata"):
		return metadataFull
	default:
		return metadataMinimal
	}
}

func preferNoContent(r *http.Request) bool {
	return strings.Contains(strings.ToLower(r.Header.Get("Prefer")), "return-no-content")
}

func (h *Handler) accountBaseURL(r *http.Request, account string) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "127.0.0.1:4566"
	}
	return fmt.Sprintf("%s://%s/table/%s", scheme, host, account)
}

func entityEditURL(base, tableName, pk, rk string) string {
	escPK := url.PathEscape(strings.ReplaceAll(pk, "'", "''"))
	escRK := url.PathEscape(strings.ReplaceAll(rk, "'", "''"))
	return fmt.Sprintf("%s/%s(PartitionKey='%s',RowKey='%s')", base, url.PathEscape(tableName), escPK, escRK)
}

func (h *Handler) formatTableResponse(rec TableRecord, base string, level metadataLevel, single bool) map[string]any {
	out := map[string]any{"TableName": rec.TableName}
	if single && level != metadataNone {
		out["odata.metadata"] = base + "/$metadata#Tables/@Element"
	}
	if level == metadataFull {
		editLink := fmt.Sprintf("Tables('%s')", url.PathEscape(rec.TableName))
		out["odata.type"] = "Tables"
		out["odata.id"] = base + "/" + editLink
		out["odata.editLink"] = editLink
	}
	return out
}

func (h *Handler) formatEntity(rec EntityRecord, base, tableName string, level metadataLevel, selectSet map[string]bool, single bool) map[string]any {
	out := make(map[string]any, len(rec.Properties)+6)

	if single && level != metadataNone {
		out["odata.metadata"] = fmt.Sprintf("%s/$metadata#%s/@Element", base, tableName)
	}
	if level != metadataNone {
		out["odata.etag"] = rec.ETag
	}
	if level == metadataFull {
		escPK := url.PathEscape(strings.ReplaceAll(rec.PartitionKey, "'", "''"))
		escRK := url.PathEscape(strings.ReplaceAll(rec.RowKey, "'", "''"))
		editLink := fmt.Sprintf("%s(PartitionKey='%s',RowKey='%s')", tableName, escPK, escRK)
		out["odata.type"] = tableName
		out["odata.id"] = base + "/" + editLink
		out["odata.editLink"] = editLink
	}

	include := func(name string) bool {
		return selectSet == nil || selectSet[name]
	}

	if include("PartitionKey") {
		out["PartitionKey"] = rec.PartitionKey
	}
	if include("RowKey") {
		out["RowKey"] = rec.RowKey
	}
	if include("Timestamp") {
		out["Timestamp"] = rec.Timestamp
		if level == metadataFull {
			out["Timestamp@odata.type"] = "Edm.DateTime"
		}
	}

	for k, v := range rec.Properties {
		if strings.HasSuffix(k, "@odata.type") {
			if level == metadataNone {
				continue
			}
			propName := strings.TrimSuffix(k, "@odata.type")
			if include(propName) {
				out[k] = v
			}
			continue
		}
		if include(k) {
			out[k] = v
		}
	}
	return out
}

func (h *Handler) setCommonHeaders(w http.ResponseWriter, r *http.Request) {
	ver := r.Header.Get("x-ms-version")
	if ver == "" {
		ver = "2019-02-02"
	}
	w.Header().Set("x-ms-version", ver)
	if w.Header().Get("x-ms-request-id") == "" {
		w.Header().Set("x-ms-request-id", uuid.New().String())
	}
	w.Header().Set("DataServiceVersion", "3.0;")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
}

func contentTypeForLevel(level metadataLevel) string {
	switch level {
	case metadataNone:
		return "application/json;odata=nometadata;streaming=true;charset=utf-8"
	case metadataFull:
		return "application/json;odata=fullmetadata;streaming=true;charset=utf-8"
	default:
		return "application/json;odata=minimalmetadata;streaming=true;charset=utf-8"
	}
}

func (h *Handler) writeJSON(w http.ResponseWriter, r *http.Request, status int, level metadataLevel, body any) {
	h.setCommonHeaders(w, r)
	w.Header().Set("Content-Type", contentTypeForLevel(level))
	b, err := json.Marshal(body)
	if err != nil {
		h.writeODataError(w, r, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	// Status and headers are already committed.
	_, _ = w.Write(b)
}

type odataErrorMessage struct {
	Lang  string `json:"lang"`
	Value string `json:"value"`
}

type odataErrorBody struct {
	Code    string            `json:"code"`
	Message odataErrorMessage `json:"message"`
}

type odataErrorEnvelope struct {
	Error odataErrorBody `json:"odata.error"`
}

func (h *Handler) writeODataError(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	h.setCommonHeaders(w, r)
	reqID := w.Header().Get("x-ms-request-id")
	fullMsg := fmt.Sprintf("%s\nRequestId:%s\nTime:%s", msg, reqID, time.Now().UTC().Format("2006-01-02T15:04:05.0000000Z"))
	payload := odataErrorEnvelope{
		Error: odataErrorBody{
			Code: code,
			Message: odataErrorMessage{
				Lang:  "en-US",
				Value: fullMsg,
			},
		},
	}
	b, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, code, status)
		return
	}
	w.Header().Set("Content-Type", contentTypeForLevel(parseMetadataLevel(r)))
	w.Header().Set("x-ms-error-code", code)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	// Status and headers are already committed.
	_, _ = w.Write(b)
}

