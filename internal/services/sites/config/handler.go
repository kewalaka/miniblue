package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/storageauth"
	"github.com/kewalaka/miniblue/internal/store"
)

type Handler struct {
	store *store.Store
}

func NewHandler(store *store.Store) *Handler {
	return &Handler{store: store}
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
		log.Printf("sites/config write response: %v", err)
	}
}

func decodeOptionalBody(w http.ResponseWriter, r *http.Request) (map[string]interface{}, bool) {
	var input map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "The request content was invalid: "+err.Error())
		return nil, false
	}
	return input, true
}

func (h *Handler) requireSite(w http.ResponseWriter, sub, rg, name, resourceType string) bool {
	_, ok, err := h.store.Lookup(h.siteKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return false
	}
	if !ok {
		azerr.NotFound(w, resourceType, name)
		return false
	}
	return true
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/config", func(r chi.Router) {
		r.Get("/web", h.GetConfig)
		r.Put("/web", h.UpdateConfig)
		r.Get("/appSettings", h.GetAppSettings)
		r.Put("/appSettings", h.UpdateAppSettings)
		r.Get("/appSettings/list", h.ListAppSettings)
		r.Post("/appSettings/list", h.ListAppSettings)
		r.Get("/azurestorageaccounts", h.GetAzureStorageAccounts)
		r.Put("/azurestorageaccounts", h.UpdateAzureStorageAccounts)
		r.Post("/azurestorageaccounts/list", h.ListAzureStorageAccounts)
		r.Get("/authsettings", h.GetAuthSettings)
		r.Put("/authsettings", h.UpdateAuthSettings)
		r.Get("/authsettings/list", h.ListAuthSettings)
		r.Put("/authsettings/list", h.UpdateAuthSettings)
		r.Post("/authsettings/list", h.ListAuthSettings)
		r.Get("/authsettingsV2", h.GetAuthSettingsV2)
		r.Put("/authsettingsV2", h.UpdateAuthSettingsV2)
		r.Get("/authsettingsV2/list", h.ListAuthSettingsV2)
		r.Post("/authsettingsV2/list", h.ListAuthSettingsV2)
		r.Get("/backup", h.GetBackupSettings)
		r.Put("/backup", h.UpdateBackupSettings)
		r.Get("/logs", h.GetLogsSettings)
		r.Put("/logs", h.UpdateLogsSettings)
		r.Get("/metadata", h.GetMetadata)
		r.Put("/metadata", h.UpdateMetadata)
		r.Get("/connectionstrings", h.GetConnectionStrings)
		r.Put("/connectionstrings", h.UpdateConnectionStrings)
		r.Get("/connectionStrings/list", h.ListConnectionStrings)
		r.Post("/connectionStrings/list", h.ListConnectionStrings)
		r.Get("/pushsettings", h.GetPushSettings)
		r.Put("/pushsettings", h.UpdatePushSettings)
		r.Get("/slotConfigNames", h.GetSlotConfigNames)
		r.Put("/slotConfigNames", h.UpdateSlotConfigNames)
		r.Get("/publishingcredentials/list", h.ListPublishingCredentials)
		r.Post("/publishingcredentials/list", h.ListPublishingCredentials)
	})
}

func (h *Handler) GetConfig(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	site, ok, err := store.GetAs[map[string]interface{}](h.store, h.siteKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok || site == nil {
		azerr.NotFound(w, "Microsoft.Web/sites/config", name)
		return
	}

	props, _ := site["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	siteConfig, _ := props["siteConfig"].(map[string]interface{})
	if siteConfig == nil {
		siteConfig = map[string]interface{}{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/web",
		"name":       name + "/config/web",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": siteConfig,
	})
}

func (h *Handler) UpdateConfig(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	site, ok, err := store.GetAs[map[string]interface{}](h.store, h.siteKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok || site == nil {
		azerr.NotFound(w, "Microsoft.Web/sites/config", name)
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := site["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	var siteConfig map[string]interface{}
	if input["properties"] != nil {
		siteConfig, _ = input["properties"].(map[string]interface{})
	}
	if siteConfig == nil {
		siteConfig = map[string]interface{}{}
	}

	props["siteConfig"] = siteConfig
	site["properties"] = props
	if err := h.store.Put(h.siteKey(sub, rg, name), site); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/web",
		"name":       name + "/config/web",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": siteConfig,
	})
}

func (h *Handler) GetAppSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	site, ok, err := store.GetAs[map[string]interface{}](h.store, h.siteKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok || site == nil {
		azerr.NotFound(w, "Microsoft.Web/sites/config", name)
		return
	}

	props, _ := site["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	appSettings, _ := props["appSettings"].(map[string]interface{})
	if appSettings == nil {
		appSettings = map[string]interface{}{}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/appsettings",
		"name":       name + "/appsettings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": appSettings,
	})
}

func (h *Handler) ListAppSettings(w http.ResponseWriter, r *http.Request) {
	h.GetAppSettings(w, r)
}

func (h *Handler) UpdateAppSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	site, ok, err := store.GetAs[map[string]interface{}](h.store, h.siteKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok || site == nil {
		azerr.NotFound(w, "Microsoft.Web/sites/config", name)
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := site["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	var appSettings map[string]interface{}
	if input["properties"] != nil {
		appSettings, _ = input["properties"].(map[string]interface{})
	}
	if appSettings == nil {
		appSettings = map[string]interface{}{}
	}

	props["appSettings"] = appSettings
	site["properties"] = props
	if err := h.store.Put(h.siteKey(sub, rg, name), site); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/appsettings",
		"name":       name + "/appsettings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": appSettings,
	})
}

func (h *Handler) GetAzureStorageAccounts(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	storageAccounts := map[string]interface{}{}
	entries, err := h.store.Scan(h.azureStorageAccountsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	for _, kv := range entries {
		var sa map[string]interface{}
		if err := json.Unmarshal(kv.Value, &sa); err != nil {
			azerr.Write(w, err)
			return
		}
		accountName, _ := sa["accountName"].(string)
		if accountName != "" {
			storageAccounts[accountName] = sa
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/azurestorageaccounts",
		"name":       name + "/azurestorageaccounts",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": map[string]interface{}{"azurestorageaccounts": storageAccounts},
	})
}

func (h *Handler) ListAzureStorageAccounts(w http.ResponseWriter, r *http.Request) {
	h.GetAzureStorageAccounts(w, r)
}

func (h *Handler) UpdateAzureStorageAccounts(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	inputProps, _ := input["properties"].(map[string]interface{})
	inputStorageAccounts, _ := inputProps["azurestorageaccounts"].(map[string]interface{})

	storageAccounts := map[string]interface{}{}
	for accountName, config := range inputStorageAccounts {
		accountConfig, ok := config.(map[string]interface{})
		if !ok {
			continue
		}

		accountKey := storageauth.DeterministicAccountKey(sub, rg, accountName, "1")
		connectionString := fmt.Sprintf(
			"DefaultEndpointsProtocol=https;AccountName=%s;AccountKey=%s;EndpointSuffix=core.windows.net",
			accountName, accountKey,
		)

		storageEntry := map[string]interface{}{
			"value":                connectionString,
			"type":                 accountConfig["type"],
			"accountName":          accountName,
			"accessKey":            accountKey,
			"blobStorageEndpoint":  fmt.Sprintf("https://%s.blob.core.windows.net/", accountName),
			"fileStorageEndpoint":  fmt.Sprintf("https://%s.file.core.windows.net/", accountName),
			"queueStorageEndpoint": fmt.Sprintf("https://%s.queue.core.windows.net/", accountName),
			"tableStorageEndpoint": fmt.Sprintf("https://%s.table.core.windows.net/", accountName),
		}

		if mountPath, ok := accountConfig["mountPath"].(string); ok {
			storageEntry["mountPath"] = mountPath
		}

		storageAccounts[accountName] = storageEntry

		if err := h.store.Put(h.azureStorageAccountsKey(sub, rg, name)+":"+accountName, storageEntry); err != nil {
			azerr.Write(w, err)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/azurestorageaccounts",
		"name":       name + "/azurestorageaccounts",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": map[string]interface{}{"azurestorageaccounts": storageAccounts},
	})
}

func (h *Handler) siteKey(sub, rg, name string) string {
	return "func:" + sub + ":" + rg + ":" + name
}

func (h *Handler) azureStorageAccountsKey(sub, rg, site string) string {
	return "webapp:storage:" + sub + ":" + rg + ":" + site
}

func (h *Handler) authSettingsKey(sub, rg, site string) string {
	return "webapp:auth:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetAuthSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	authSettings, ok, err := store.GetAs[any](h.store, h.authSettingsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		authSettings = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/authsettings",
			"name": name + "/authsettings",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"enabled":                     false,
				"unauthenticatedClientAction": "RedirectToLoginPage",
				"tokenStoreEnabled":           false,
				"allowedExternalRedirectUrls": []interface{}{},
				"defaultProvider":             "AzureActiveDirectory",
				"tokenRefreshExtensionHours":  0,
				"validateNonce":               true,
				"excludedPaths":               []interface{}{},
				"requireHttps":                true,
				"httpApi":                     map[string]interface{}{"enabled": false},
			},
		}
	}

	writeJSON(w, http.StatusOK, authSettings)
}

func (h *Handler) ListAuthSettings(w http.ResponseWriter, r *http.Request) {
	h.GetAuthSettings(w, r)
}

func (h *Handler) UpdateAuthSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"enabled":                     false,
			"unauthenticatedClientAction": "RedirectToLoginPage",
			"tokenStoreEnabled":           false,
			"allowedExternalRedirectUrls": []interface{}{},
			"defaultProvider":             "AzureActiveDirectory",
			"httpApi":                     map[string]interface{}{"enabled": false},
		}
	}

	authSettings := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/authsettings",
		"name":       name + "/authsettings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.authSettingsKey(sub, rg, name), authSettings); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, authSettings)
}

func (h *Handler) backupSettingsKey(sub, rg, site string) string {
	return "webapp:backup:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetBackupSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	backupSettings, ok, err := store.GetAs[any](h.store, h.backupSettingsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		backupSettings = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/backup",
			"name": name + "/backup",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"enabled":               false,
				"backupSchedule":        map[string]interface{}{"frequencyInterval": 0, "frequencyUnit": "Day"},
				"retentionPeriodInDays": 0,
				"storageAccountUrl":     "",
				"databases":             []interface{}{},
			},
		}
	}

	writeJSON(w, http.StatusOK, backupSettings)
}

func (h *Handler) UpdateBackupSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"enabled":               false,
			"backupSchedule":        map[string]interface{}{"frequencyInterval": 0, "frequencyUnit": "Day"},
			"retentionPeriodInDays": 0,
			"databases":             []interface{}{},
		}
	}

	backupSettings := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/backup",
		"name":       name + "/backup",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.backupSettingsKey(sub, rg, name), backupSettings); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, backupSettings)
}

func (h *Handler) logsSettingsKey(sub, rg, site string) string {
	return "webapp:logs:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetLogsSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	logsSettings, ok, err := store.GetAs[any](h.store, h.logsSettingsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		logsSettings = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/logs",
			"name": name + "/logs",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"applicationLogs": map[string]interface{}{
					"fileSystem":        map[string]interface{}{"level": "Off"},
					"azureTableStorage": map[string]interface{}{"level": "Off"},
					"azureBlobStorage":  map[string]interface{}{"level": "Off"},
				},
				"httpLogs": map[string]interface{}{
					"fileSystem":       map[string]interface{}{"enabled": false},
					"azureBlobStorage": map[string]interface{}{"enabled": false},
				},
				"failedRequestsTracingEnabled": false,
				"detailedErrorMessagesEnabled": false,
			},
		}
	}

	writeJSON(w, http.StatusOK, logsSettings)
}

func (h *Handler) UpdateLogsSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"applicationLogs": map[string]interface{}{
				"fileSystem":        map[string]interface{}{"level": "Off"},
				"azureTableStorage": map[string]interface{}{"level": "Off"},
				"azureBlobStorage":  map[string]interface{}{"level": "Off"},
			},
			"httpLogs": map[string]interface{}{
				"fileSystem":       map[string]interface{}{"enabled": false},
				"azureBlobStorage": map[string]interface{}{"enabled": false},
			},
			"failedRequestsTracingEnabled": false,
			"detailedErrorMessagesEnabled": false,
		}
	}

	logsSettings := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/logs",
		"name":       name + "/logs",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.logsSettingsKey(sub, rg, name), logsSettings); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, logsSettings)
}

func (h *Handler) slotConfigNamesKey(sub, rg, site string) string {
	return "webapp:slotconfignames:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetSlotConfigNames(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	slotConfigNames, ok, err := store.GetAs[any](h.store, h.slotConfigNamesKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		slotConfigNames = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/slotConfigNames",
			"name": name + "/slotConfigNames",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"azureStoragePaths":     nil,
				"connectionStringNames": []interface{}{},
				"appSettingNames":       []interface{}{},
				"handlerMappingNames":   []interface{}{},
			},
		}
	}

	writeJSON(w, http.StatusOK, slotConfigNames)
}

func (h *Handler) UpdateSlotConfigNames(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"azureStoragePaths":     nil,
			"connectionStringNames": []interface{}{},
			"appSettingNames":       []interface{}{},
			"handlerMappingNames":   []interface{}{},
		}
	}

	slotConfigNames := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/slotConfigNames",
		"name":       name + "/slotConfigNames",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.slotConfigNamesKey(sub, rg, name), slotConfigNames); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, slotConfigNames)
}

func (h *Handler) metadataKey(sub, rg, site string) string {
	return "webapp:metadata:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetMetadata(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	metadata, ok, err := store.GetAs[any](h.store, h.metadataKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		metadata = map[string]interface{}{
			"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/metadata",
			"name":       name + "/metadata",
			"type":       "Microsoft.Web/sites/config",
			"kind":       nil,
			"properties": map[string]interface{}{},
		}
	}

	writeJSON(w, http.StatusOK, metadata)
}

func (h *Handler) UpdateMetadata(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	metadata := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/metadata",
		"name":       name + "/metadata",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.metadataKey(sub, rg, name), metadata); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, metadata)
}

func (h *Handler) connectionStringsKey(sub, rg, site string) string {
	return "webapp:connectionstrings:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetConnectionStrings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	connectionStrings := map[string]interface{}{}
	entries, err := h.store.Scan(h.connectionStringsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	for _, kv := range entries {
		var cs map[string]interface{}
		if err := json.Unmarshal(kv.Value, &cs); err != nil {
			azerr.Write(w, err)
			return
		}
		csName, _ := cs["name"].(string)
		if csName != "" {
			connectionStrings[csName] = cs
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/connectionstrings",
		"name":       name + "/connectionstrings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": map[string]interface{}{"connectionStrings": connectionStrings},
	})
}

func (h *Handler) ListConnectionStrings(w http.ResponseWriter, r *http.Request) {
	h.GetConnectionStrings(w, r)
}

func (h *Handler) UpdateConnectionStrings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	inputConnectionStrings, _ := props["connectionStrings"].(map[string]interface{})

	connectionStrings := map[string]interface{}{}
	for connName, connConfig := range inputConnectionStrings {
		connInfo, ok := connConfig.(map[string]interface{})
		if !ok {
			continue
		}
		connectionStrings[connName] = map[string]interface{}{
			"type":  connInfo["type"],
			"value": connInfo["value"],
		}
		if err := h.store.Put(h.connectionStringsKey(sub, rg, name)+":"+connName, connectionStrings[connName]); err != nil {
			azerr.Write(w, err)
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/connectionstrings",
		"name":       name + "/connectionstrings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": map[string]interface{}{"connectionStrings": connectionStrings},
	})
}

func (h *Handler) pushSettingsKey(sub, rg, site string) string {
	return "webapp:pushsettings:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetPushSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	pushSettings, ok, err := store.GetAs[any](h.store, h.pushSettingsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		pushSettings = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/pushsettings",
			"name": name + "/pushsettings",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"isPushEnabled":     false,
				"dynamicTagsJson":   "",
				"tagWhitelistJson":  "",
				"tagsRequiringAuth": "",
			},
		}
	}

	writeJSON(w, http.StatusOK, pushSettings)
}

func (h *Handler) UpdatePushSettings(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"isPushEnabled":     false,
			"dynamicTagsJson":   "",
			"tagWhitelistJson":  "",
			"tagsRequiringAuth": "",
		}
	}

	pushSettings := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/pushsettings",
		"name":       name + "/pushsettings",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.pushSettingsKey(sub, rg, name), pushSettings); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, pushSettings)
}

func (h *Handler) authSettingsV2Key(sub, rg, site string) string {
	return "webapp:authv2:" + sub + ":" + rg + ":" + site
}

func (h *Handler) GetAuthSettingsV2(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	authSettingsV2, ok, err := store.GetAs[any](h.store, h.authSettingsV2Key(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		authSettingsV2 = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/authsettingsV2",
			"name": name + "/authsettingsV2",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"globalValidation": map[string]interface{}{
					"requireAuthentication":       false,
					"unauthenticatedClientAction": "AllowAnonymous",
					"excludedPaths":               []interface{}{},
				},
				"httpSettings": map[string]interface{}{
					"requireHttps": true,
					"routes":       map[string]interface{}{"apiPrefix": ""},
					"forwardProxy": map[string]interface{}{"convention": "NoProxy"},
				},
				"identityProviders": map[string]interface{}{
					"azureActiveDirectory": map[string]interface{}{"enabled": false},
					"facebook":             map[string]interface{}{"enabled": false},
					"gitHub":               map[string]interface{}{"enabled": false},
					"google":               map[string]interface{}{"enabled": false},
					"twitter":              map[string]interface{}{"enabled": false},
					"apple":                map[string]interface{}{"enabled": false},
				},
				"login": map[string]interface{}{
					"routes": map[string]interface{}{"logoutEndpoint": ""},
					"tokenStore": map[string]interface{}{
						"enabled": false,
					},
					"cookieExpiration": map[string]interface{}{
						"convention": "FixedTime",
					},
				},
				"platform": map[string]interface{}{
					"enabled":        false,
					"runtimeVersion": "",
				},
			},
		}
	}

	writeJSON(w, http.StatusOK, authSettingsV2)
}

func (h *Handler) ListAuthSettingsV2(w http.ResponseWriter, r *http.Request) {
	h.GetAuthSettingsV2(w, r)
}

func (h *Handler) UpdateAuthSettingsV2(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	input, ok := decodeOptionalBody(w, r)
	if !ok {
		return
	}

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{
			"globalValidation": map[string]interface{}{
				"requireAuthentication":       false,
				"unauthenticatedClientAction": "AllowAnonymous",
				"excludedPaths":               []interface{}{},
			},
			"httpSettings": map[string]interface{}{
				"requireHttps": true,
				"routes":       map[string]interface{}{"apiPrefix": ""},
				"forwardProxy": map[string]interface{}{"convention": "NoProxy"},
			},
			"identityProviders": map[string]interface{}{
				"azureActiveDirectory": map[string]interface{}{"enabled": false},
				"facebook":             map[string]interface{}{"enabled": false},
				"gitHub":               map[string]interface{}{"enabled": false},
				"google":               map[string]interface{}{"enabled": false},
				"twitter":              map[string]interface{}{"enabled": false},
				"apple":                map[string]interface{}{"enabled": false},
			},
			"login": map[string]interface{}{
				"routes":           map[string]interface{}{"logoutEndpoint": ""},
				"tokenStore":       map[string]interface{}{"enabled": false},
				"cookieExpiration": map[string]interface{}{"convention": "FixedTime"},
			},
			"platform": map[string]interface{}{
				"enabled":        false,
				"runtimeVersion": "",
			},
		}
	}

	authSettingsV2 := map[string]interface{}{
		"id":         "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/authsettingsV2",
		"name":       name + "/authsettingsV2",
		"type":       "Microsoft.Web/sites/config",
		"kind":       nil,
		"properties": props,
	}

	if err := h.store.Put(h.authSettingsV2Key(sub, rg, name), authSettingsV2); err != nil {
		azerr.Write(w, err)
		return
	}

	writeJSON(w, http.StatusOK, authSettingsV2)
}

func (h *Handler) publishingCredentialsKey(sub, rg, site string) string {
	return "webapp:publishingcredentials:" + sub + ":" + rg + ":" + site
}

func (h *Handler) ListPublishingCredentials(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	if !h.requireSite(w, sub, rg, name, "Microsoft.Web/sites") {
		return
	}

	publishingCredentials, ok, err := store.GetAs[any](h.store, h.publishingCredentialsKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		publishingCredentials = map[string]interface{}{
			"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.Web/sites/" + name + "/config/publishingcredentials",
			"name": name + "/publishingcredentials",
			"type": "Microsoft.Web/sites/config",
			"kind": nil,
			"properties": map[string]interface{}{
				"publishingUsername":          "$" + name,
				"publishingPassword":          "",
				"passwordHash":                nil,
				"passwordSalt":                nil,
				"activeDirectoryUserTenantId": nil,
				"activeDirectoryUserId":       nil,
			},
		}
	}

	writeJSON(w, http.StatusOK, publishingCredentials)
}
