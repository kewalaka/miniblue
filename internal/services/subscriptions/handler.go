package subscriptions

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type Subscription struct {
	ID                  string `json:"id"`
	SubscriptionId      string `json:"subscriptionId"`
	DisplayName         string `json:"displayName"`
	State               string `json:"state"`
	TenantId            string `json:"tenantId"`
	AuthorizationSource string `json:"authorizationSource"`
}

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Get("/subscriptions", h.ListSubscriptions)
	r.Get("/subscriptions/{subscriptionId}", h.GetSubscription)
	r.Get("/tenants", h.ListTenants)

	// Provider registration (Terraform calls this even with skip_provider_registration)
	r.Get("/subscriptions/{subscriptionId}/providers", h.ListProviders)
	r.Get("/subscriptions/{subscriptionId}/providers/{providerNamespace}", h.GetProvider)
	r.Post("/subscriptions/{subscriptionId}/providers/{providerNamespace}/register", h.RegisterProvider)
}

func (h *Handler) ListSubscriptions(w http.ResponseWriter, r *http.Request) {
	subs := []Subscription{defaultSub()}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": subs})
}

func (h *Handler) GetSubscription(w http.ResponseWriter, r *http.Request) {
	subId := chi.URLParam(r, "subscriptionId")
	sub := defaultSub()
	sub.ID = "/subscriptions/" + subId
	sub.SubscriptionId = subId
	writeJSON(w, http.StatusOK, sub)
}

func (h *Handler) ListTenants(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"value": []map[string]interface{}{
			{
				"id":          "/tenants/00000000-0000-0000-0000-000000000001",
				"tenantId":    "00000000-0000-0000-0000-000000000001",
				"displayName": "miniblue",
				"tenantType":  "AAD",
			},
		},
	})
}

func (h *Handler) ListProviders(w http.ResponseWriter, r *http.Request) {
	providers := []map[string]interface{}{}
	for _, ns := range supportedProviders {
		providers = append(providers, providerEntry(ns))
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"value": providers})
}

func (h *Handler) GetProvider(w http.ResponseWriter, r *http.Request) {
	ns := chi.URLParam(r, "providerNamespace")
	writeJSON(w, http.StatusOK, providerEntry(ns))
}

func (h *Handler) RegisterProvider(w http.ResponseWriter, r *http.Request) {
	ns := chi.URLParam(r, "providerNamespace")
	writeJSON(w, http.StatusOK, providerEntry(ns))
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
		log.Printf("subscriptions: write response: %v", err)
	}
}

func defaultSub() Subscription {
	return Subscription{
		ID:                  "/subscriptions/00000000-0000-0000-0000-000000000000",
		SubscriptionId:      "00000000-0000-0000-0000-000000000000",
		DisplayName:         "miniblue",
		State:               "Enabled",
		TenantId:            "00000000-0000-0000-0000-000000000001",
		AuthorizationSource: "Legacy",
	}
}

var supportedProviders = []string{
	"Microsoft.Resources",
	"Microsoft.Storage",
	"Microsoft.Network",
	"Microsoft.Compute",
	"Microsoft.KeyVault",
	"Microsoft.DocumentDB",
	"Microsoft.ServiceBus",
	"Microsoft.Web",
	"Microsoft.ContainerRegistry",
	"Microsoft.EventGrid",
	"Microsoft.ManagedIdentity",
	"Microsoft.AppConfiguration",
	"Microsoft.Sql",
	"Microsoft.DBforMySQL",
	"Microsoft.DBforPostgreSQL",
	"Microsoft.Cache",
	"Microsoft.ContainerInstance",
}

func providerEntry(namespace string) map[string]interface{} {
	return map[string]interface{}{
		"id":                "/subscriptions/00000000-0000-0000-0000-000000000000/providers/" + namespace,
		"namespace":         namespace,
		"registrationState": "Registered",
		"resourceTypes":     providerResourceTypes(namespace),
	}
}

func providerResourceTypes(namespace string) []interface{} {
	switch namespace {
	case "Microsoft.Storage":
		return []interface{}{
			map[string]interface{}{
				"resourceType": "storageAccounts",
				"locations":    []interface{}{"eastus", "westus2"},
				"apiVersions": []interface{}{
					"2023-05-01",
					"2023-01-01",
					"2022-05-01-preview",
				},
			},
		}
	case "Microsoft.KeyVault":
		return []interface{}{
			map[string]interface{}{
				"resourceType": "vaults",
				"locations":    []interface{}{"eastus", "westus2"},
				"apiVersions": []interface{}{
					"2023-07-01",
					"2023-02-01",
				},
			},
		}
	case "Microsoft.DocumentDB":
		return []interface{}{
			map[string]interface{}{
				"resourceType": "databaseAccounts",
				"locations":    []interface{}{"eastus", "westus2"},
				"apiVersions": []interface{}{
					"2023-04-15",
				},
			},
			map[string]interface{}{
				"resourceType": "databaseAccounts/tables",
				"locations":    []interface{}{"eastus", "westus2"},
				"apiVersions": []interface{}{
					"2023-04-15",
				},
			},
			map[string]interface{}{
				"resourceType": "databaseAccounts/sqlDatabases",
				"locations":    []interface{}{"eastus", "westus2"},
				"apiVersions": []interface{}{
					"2023-04-15",
				},
			},
		}
	default:
		return []interface{}{}
	}
}
