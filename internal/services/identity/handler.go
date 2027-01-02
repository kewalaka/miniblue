package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
	"github.com/kewalaka/miniblue/internal/token"
)

// tenantID is the constant emulator tenant.
const tenantID = token.DefaultTenantID

type TokenResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
	ExpiresOn   string `json:"expires_on"`
	Resource    string `json:"resource"`
	ClientID    string `json:"client_id,omitempty"`
}

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	// Managed Identity token endpoint (IMDS / App Service style)
	r.Get("/metadata/identity/oauth2/token", h.GetToken)
	// Token introspection for emulated services and tests
	r.Post("/metadata/identity/introspect", h.Introspect)
	// Instance Metadata Service
	r.Get("/metadata/instance", h.GetInstanceMetadata)

	// User-assigned managed identities (ARM resource)
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.ManagedIdentity/userAssignedIdentities", func(r chi.Router) {
		r.Get("/", h.ListIdentities)
		r.Route("/{identityName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateIdentity)
			r.Patch("/", h.UpdateIdentity)
			r.Get("/", h.GetIdentity)
			r.Delete("/", h.DeleteIdentity)
		})
	})
}

// ---------------------------------------------------------------------------
// userAssignedIdentities ARM resource
// ---------------------------------------------------------------------------

func identityKey(sub, rg, name string) string {
	return "msi:identity:" + sub + ":" + rg + ":" + name
}

func (h *Handler) CreateOrUpdateIdentity(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "identityName")

	_, rgExists, err := h.store.Lookup("rg:" + sub + ":" + rg)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !rgExists {
		azerr.WriteError(w, http.StatusNotFound, "ResourceGroupNotFound",
			"Resource group '"+rg+"' could not be found.")
		return
	}

	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	key := identityKey(sub, rg, name)
	_, exists, err := h.store.Lookup(key)
	if err != nil {
		azerr.Write(w, err)
		return
	}

	// Deterministic IDs keep principalId/clientId stable across updates and
	// across emulator resets, so role assignments in Terraform state don't drift.
	armID := identityARMID(sub, rg, name)
	rec := map[string]interface{}{
		"id":       armID,
		"name":     name,
		"type":     "Microsoft.ManagedIdentity/userAssignedIdentities",
		"location": location,
		"tags":     map[string]interface{}{},
		"properties": map[string]interface{}{
			"principalId": deterministicUUID(armID + ":principal"),
			"clientId":    deterministicUUID(armID + ":client"),
			"tenantId":    tenantID,
		},
	}
	if tags, ok := input["tags"].(map[string]interface{}); ok {
		rec["tags"] = tags
	}
	if err := h.store.Put(key, rec); err != nil {
		azerr.Write(w, err)
		return
	}

	status := http.StatusCreated
	if exists {
		status = http.StatusOK
	}
	writeJSON(w, status, rec)
}

func identityARMID(sub, rg, name string) string {
	return "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.ManagedIdentity/userAssignedIdentities/" + name
}

func deterministicUUID(seed string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(strings.ToLower(seed))).String()
}

// UpdateIdentity implements PATCH: only tags are mutable on a user-assigned identity.
func (h *Handler) UpdateIdentity(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "identityName")

	key := identityKey(sub, rg, name)
	rec, ok, err := store.GetAs[map[string]interface{}](h.store, key)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok || rec == nil {
		azerr.NotFound(w, "Microsoft.ManagedIdentity/userAssignedIdentities", name)
		return
	}

	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return
	}
	if tags, ok := patch["tags"].(map[string]interface{}); ok {
		// Readers hold the stored map unlocked: publish a copy, never mutate it.
		rec = maps.Clone(rec)
		rec["tags"] = tags
		if err := h.store.Put(key, rec); err != nil {
			azerr.Write(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *Handler) GetIdentity(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "identityName")

	rec, ok, err := store.GetAs[map[string]interface{}](h.store, identityKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.ManagedIdentity/userAssignedIdentities", name)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *Handler) ListIdentities(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	kvs, err := h.store.Scan("msi:identity:" + sub + ":" + rg + ":")
	if err != nil {
		azerr.Write(w, err)
		return
	}
	items := make([]map[string]interface{}, 0, len(kvs))
	for _, kv := range kvs {
		var item map[string]interface{}
		if err := json.Unmarshal(kv.Value, &item); err != nil {
			azerr.Write(w, err)
			return
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": items})
}

func (h *Handler) DeleteIdentity(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "identityName")

	deleted, err := h.store.Remove(identityKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "Microsoft.ManagedIdentity/userAssignedIdentities", name)
		return
	}
	// VMs referencing this identity keep the dangling reference (Azure
	// behavior); token issuance re-validates existence and will reject it.
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------------------
// Token endpoint
// ---------------------------------------------------------------------------

// oauthError writes an OAuth2-style error (the shape SDK credential chains
// expect from a managed-identity endpoint), as opposed to ARM's envelope.
func oauthError(w http.ResponseWriter, status int, code, description string) {
	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, status, map[string]string{
		"error":             code,
		"error_description": description,
	})
}

func (h *Handler) GetToken(w http.ResponseWriter, r *http.Request) {
	resource := r.URL.Query().Get("resource")
	if resource == "" {
		resource = "https://management.azure.com/"
	}

	secret := r.Header.Get("X-IDENTITY-HEADER")
	if secret == "" {
		// Legacy host-level flow: default-client token, no VM attestation.
		now := time.Now()
		exp := now.Add(24 * time.Hour)
		accessToken := token.Issue(token.Claims{
			OID:   token.DefaultClientOID,
			Sub:   token.DefaultClientOID,
			TID:   tenantID,
			AppID: token.DefaultClientID,
			Aud:   resource,
			Iss:   "https://sts.windows.net/" + tenantID + "/",
			IAT:   now.Unix(),
			NBF:   now.Unix(),
			Exp:   exp.Unix(),
		})
		resp := TokenResponse{
			AccessToken: accessToken,
			TokenType:   "Bearer",
			ExpiresIn:   86400,
			ExpiresOn:   exp.UTC().Format(time.RFC3339),
			Resource:    resource,
		}
		w.Header().Set("Content-Type", "application/json")
		writeJSON(w, http.StatusOK, resp)
		return
	}

	// VM-attested flow: resolve the VM via its per-VM secret, select among
	// its assigned identities, and issue a token naming both.
	idxRec, ok, err := store.GetAs[map[string]interface{}](h.store, "vmidsecret:"+secret)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "An internal error occurred.")
		return
	}
	if !ok {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "The identity header does not match any virtual machine.")
		return
	}
	vmStoreKey, _ := idxRec["vmKey"].(string)
	vmRec, ok, err := store.GetAs[map[string]interface{}](h.store, vmStoreKey)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "An internal error occurred.")
		return
	}
	if !ok {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "The virtual machine for this identity header no longer exists.")
		return
	}
	vmID, _ := vmRec["id"].(string)

	identityBlock, _ := vmRec["identity"].(map[string]interface{})
	assignments, _ := identityBlock["userAssignedIdentities"].(map[string]interface{})
	if len(assignments) == 0 {
		oauthError(w, http.StatusBadRequest, "invalid_request", "No managed identity assigned to this virtual machine.")
		return
	}

	clientIDParam := r.URL.Query().Get("client_id")
	miResID := r.URL.Query().Get("mi_res_id")

	var armID string
	var entry map[string]interface{}
	switch {
	case miResID != "":
		for k, v := range assignments {
			if strings.EqualFold(k, miResID) {
				armID = k
				entry, _ = v.(map[string]interface{})
			}
		}
		if armID == "" {
			oauthError(w, http.StatusBadRequest, "invalid_request", "The identity '"+miResID+"' is not assigned to this virtual machine.")
			return
		}
	case clientIDParam != "":
		for k, v := range assignments {
			e, _ := v.(map[string]interface{})
			if c, _ := e["clientId"].(string); strings.EqualFold(c, clientIDParam) {
				armID = k
				entry = e
			}
		}
		if armID == "" {
			oauthError(w, http.StatusBadRequest, "invalid_request", "No assigned identity matches client_id '"+clientIDParam+"'.")
			return
		}
	default:
		if len(assignments) > 1 {
			oauthError(w, http.StatusBadRequest, "invalid_request", "Multiple identities are assigned to this virtual machine; specify client_id or mi_res_id.")
			return
		}
		for k, v := range assignments {
			armID = k
			entry, _ = v.(map[string]interface{})
		}
	}

	// The identity must still exist: assignments can dangle after deletion.
	idKey, err := identityKeyFromARMID(armID)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "The managed identity '"+armID+"' no longer exists.")
		return
	}
	_, idExists, err := h.store.Lookup(idKey)
	if err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "An internal error occurred.")
		return
	}
	if !idExists {
		oauthError(w, http.StatusBadRequest, "invalid_request", "The managed identity '"+armID+"' no longer exists.")
		return
	}

	principalID, _ := entry["principalId"].(string)
	clientID, _ := entry["clientId"].(string)
	now := time.Now()
	exp := now.Add(24 * time.Hour)

	accessToken := token.Issue(token.Claims{
		OID:        principalID,
		Sub:        principalID,
		AppID:      clientID,
		XmsMirid:   armID,
		MiniblueVM: vmID,
		Aud:        resource,
		Iss:        "https://sts.windows.net/" + tenantID + "/",
		TID:        tenantID,
		IAT:        now.Unix(),
		NBF:        now.Unix(),
		Exp:        exp.Unix(),
	})

	if err := h.store.Put("msi:token:"+tokenHash(accessToken), map[string]interface{}{
		"identityId": armID,
		"vmId":       vmID,
		"clientId":   clientID,
		"expiresOn":  exp.UTC().Format(time.RFC3339),
	}); err != nil {
		oauthError(w, http.StatusInternalServerError, "server_error", "An internal error occurred.")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, http.StatusOK, TokenResponse{
		AccessToken: accessToken,
		TokenType:   "Bearer",
		ExpiresIn:   86400,
		ExpiresOn:   exp.UTC().Format(time.RFC3339),
		Resource:    resource,
		ClientID:    clientID,
	})
}

// identityKeyFromARMID converts a userAssignedIdentities ARM id to its store
// key. Kept in sync with the VM package's equivalent parser.
func identityKeyFromARMID(armID string) (string, error) {
	parts := strings.Split(strings.Trim(armID, "/"), "/")
	if len(parts) != 8 {
		return "", fmt.Errorf("'%s' is not a valid userAssignedIdentities resource id", armID)
	}
	return "msi:identity:" + parts[1] + ":" + parts[3] + ":" + parts[7], nil
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ---------------------------------------------------------------------------
// Introspection
// ---------------------------------------------------------------------------

func (h *Handler) Introspect(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || input.Token == "" {
		azerr.BadRequest(w, "The request body must contain a token field.")
		return
	}

	rec, ok, err := store.GetAs[map[string]interface{}](h.store, "msi:token:"+tokenHash(input.Token))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		writeJSON(w, http.StatusOK, map[string]interface{}{"active": false})
		return
	}
	if expStr, _ := rec["expiresOn"].(string); expStr != "" {
		if exp, err := time.Parse(time.RFC3339, expStr); err == nil && time.Now().After(exp) {
			if _, err := h.store.Remove("msi:token:" + tokenHash(input.Token)); err != nil {
				azerr.Write(w, err)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			writeJSON(w, http.StatusOK, map[string]interface{}{"active": false})
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"active":     true,
		"identityId": rec["identityId"],
		"vmId":       rec["vmId"],
		"clientId":   rec["clientId"],
		"expiresOn":  rec["expiresOn"],
	})
}

// ---------------------------------------------------------------------------
// Instance metadata
// ---------------------------------------------------------------------------

func (h *Handler) GetInstanceMetadata(w http.ResponseWriter, r *http.Request) {
	metadata := map[string]interface{}{
		"compute": map[string]interface{}{
			"location":          "eastus",
			"name":              "miniblue-vm",
			"resourceGroupName": "miniblue-rg",
			"subscriptionId":    "00000000-0000-0000-0000-000000000000",
			"vmId":              "miniblue-vm-id",
		},
	}
	w.Header().Set("Content-Type", "application/json")
	writeJSON(w, http.StatusOK, metadata)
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
		log.Printf("identity: write response: %v", err)
	}
}
