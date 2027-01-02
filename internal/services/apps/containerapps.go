package apps

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
)

func sanitizeEmptyStrings(v any) any {
	switch val := v.(type) {
	case map[string]any:
		result := make(map[string]any)
		for k, v := range val {
			result[k] = sanitizeEmptyStrings(v)
		}
		return result
	case []any:
		result := make([]any, len(val))
		for i, v := range val {
			result[i] = sanitizeEmptyStrings(v)
		}
		return result
	case string:
		if val == "" {
			return nil
		}
		return val
	default:
		return v
	}
}

func (h *Handler) containerAppKey(sub, rg, name string) string {
	return "containerapp:" + sub + ":" + rg + ":" + name
}

func (h *Handler) RegisterContainerApps(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.App/containerApps", func(r chi.Router) {
		r.Get("/", h.ListContainerApps)
		r.Route("/{name}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateContainerApp)
			r.Patch("/", h.UpdateContainerApp)
			r.Get("/", h.GetContainerApp)
			r.Delete("/", h.DeleteContainerApp)

			r.Post("/getAuthToken", h.GetAuthToken)
			r.Post("/analyzeCustomDomain", h.AnalyzeCustomDomain)

			r.Route("/revisions", func(r chi.Router) {
				r.Get("/", h.ListRevisions)
				r.Route("/{revisionName}", func(r chi.Router) {
					r.Get("/", h.GetRevision)
				})
			})

			r.Route("/listSecrets", func(r chi.Router) {
				r.Get("/", h.ListContainerAppSecrets)
				r.Post("/", h.CreateContainerAppSecrets)
			})

			r.Post("/start", h.StartContainerApp)
			r.Post("/stop", h.StopContainerApp)
		})
	})

	r.Route("/subscriptions/{subscriptionId}/providers/Microsoft.App/containerApps", func(r chi.Router) {
		r.Get("/", h.ListContainerAppsBySubscription)
	})
}

func (h *Handler) buildContainerAppResponse(sub, rg, name string, input map[string]any) map[string]any {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/containerApps/" + name

	props, _ := input["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	tags, _ := input["tags"].(map[string]any)
	if tags == nil {
		tags = map[string]any{}
	}

	environmentID := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/managedEnvironments/default"
	if envID, ok := props["managedEnvironmentId"].(string); ok && envID != "" {
		environmentID = envID
	}

	provisioningState := "Succeeded"
	if state, ok := props["provisioningState"].(string); ok && state != "" {
		provisioningState = state
	}

	fqdn := name + ".hashed.eastus.containerApps.k4apps.io"
	if inputFqdn, ok := props["fqdn"].(string); ok && inputFqdn != "" {
		fqdn = inputFqdn
	}

	response := map[string]any{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.App/containerApps",
		"location": location,
		"tags":     tags,
		"properties": map[string]any{
			"provisioningState":          provisioningState,
			"managedEnvironmentId":       environmentID,
			"latestRevisionName":         name + "-v1",
			"latestRevisionFqdn":         fqdn,
			"fqdn":                       fqdn,
			"exposedPort":                props["exposedPort"],
			"customDomainVerificationId": "miniblue",
			"configuration":              props["configuration"],
			"template":                   props["template"],
			"managedBy":                  props["managedBy"],
			"workloadProfileName":        props["workloadProfileName"],
		},
	}

	return sanitizeEmptyStrings(response).(map[string]any)
}

func (h *Handler) CreateOrUpdateContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	app := h.buildContainerAppResponse(sub, rg, name, input)
	k := h.containerAppKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, app); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, app)
}

func (h *Handler) GetContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	app, ok := h.getMap(w, h.containerAppKey(sub, rg, name), "Microsoft.App/containerApps", name)
	if !ok {
		return
	}
	writeJSON(w, app)
}

func (h *Handler) DeleteContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	removed, err := h.store.Remove(h.containerAppKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.App/containerApps", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListContainerApps(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, ok := h.scanValues(w, "containerapp:"+sub+":"+rg+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) ListRevisions(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	app, ok := h.getMap(w, h.containerAppKey(sub, rg, name), "Microsoft.App/containerApps/revisions", name)
	if !ok {
		return
	}

	props, _ := app["properties"].(map[string]interface{})
	revisionName, _ := props["latestRevisionName"].(string)
	revisionFqdn, _ := props["latestRevisionFqdn"].(string)

	revision := map[string]interface{}{
		"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/containerApps/" + name + "/revisions/" + revisionName,
		"name": revisionName,
		"type": "Microsoft.App/containerApps/revisions",
		"properties": map[string]interface{}{
			"createdTime":    "2024-01-01T00:00:00Z",
			"lastActiveTime": "2024-01-01T00:00:00Z",
			"fqdn":           revisionFqdn,
			"active":         true,
			"replicas":       1,
			"runningState":   "Running",
		},
	}

	writeJSON(w, map[string]interface{}{"value": []interface{}{revision}})
}

func (h *Handler) GetRevision(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")
	revisionName := chi.URLParam(r, "revisionName")

	app, ok := h.getMap(w, h.containerAppKey(sub, rg, name), "Microsoft.App/containerApps/revisions", revisionName)
	if !ok {
		return
	}

	props, _ := app["properties"].(map[string]interface{})
	revisionFqdn, _ := props["latestRevisionFqdn"].(string)

	revision := map[string]interface{}{
		"id":   "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/containerApps/" + name + "/revisions/" + revisionName,
		"name": revisionName,
		"type": "Microsoft.App/containerApps/revisions",
		"properties": map[string]interface{}{
			"createdTime":    "2024-01-01T00:00:00Z",
			"lastActiveTime": "2024-01-01T00:00:00Z",
			"fqdn":           revisionFqdn,
			"active":         true,
			"replicas":       1,
			"runningState":   "Running",
		},
	}

	writeJSON(w, revision)
}

func (h *Handler) StartContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.containerAppKey(sub, rg, name)
	app, ok := h.getMap(w, key, "Microsoft.App/containerApps", name)
	if !ok {
		return
	}

	props, _ := app["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Succeeded"
	app["properties"] = props
	if err := h.store.Put(key, app); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, app)
}

func (h *Handler) StopContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.containerAppKey(sub, rg, name)
	app, ok := h.getMap(w, key, "Microsoft.App/containerApps", name)
	if !ok {
		return
	}

	props, _ := app["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Degraded"
	app["properties"] = props
	if err := h.store.Put(key, app); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, app)
}

func (h *Handler) UpdateContainerApp(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.containerAppKey(sub, rg, name)
	app, ok := h.getMap(w, key, "Microsoft.App/containerApps", name)
	if !ok {
		return
	}

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	if tags, ok := input["tags"].(map[string]interface{}); ok {
		app["tags"] = tags
	}

	if props, ok := input["properties"].(map[string]interface{}); ok {
		existingProps, _ := app["properties"].(map[string]interface{})
		if existingProps == nil {
			existingProps = map[string]interface{}{}
		}
		for k, v := range props {
			if v != nil {
				existingProps[k] = v
			}
		}
		app["properties"] = existingProps
	}

	if err := h.store.Put(key, app); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
	writeJSON(w, app)
}

func (h *Handler) GetAuthToken(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	_, ok, err := h.store.Lookup(h.containerAppKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.App/containerApps", name)
		return
	}

	token := map[string]interface{}{
		"token":            "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.miniblue-token",
		"expiresOn":        "2027-01-01T00:00:00Z",
		"containerAppName": name,
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, token)
}

func (h *Handler) AnalyzeCustomDomain(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	_, ok, err := h.store.Lookup(h.containerAppKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.App/containerApps", name)
		return
	}

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	hostname, _ := input["hostname"].(string)
	if hostname == "" {
		hostname = name + ".custom.example.com"
	}

	analysis := map[string]interface{}{
		"hostname":                       hostname,
		"isApiHostname":                  true,
		"isSslEnabled":                   true,
		"customDomainVerificationResult": "Verified",
		"certificateNotAfter":            "2027-01-01T00:00:00Z",
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, analysis)
}

func (h *Handler) ListContainerAppSecrets(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	app, ok := h.getMap(w, h.containerAppKey(sub, rg, name), "Microsoft.App/containerApps", name)
	if !ok {
		return
	}

	props, _ := app["properties"].(map[string]any)
	config, _ := props["configuration"].(map[string]any)

	var secrets []map[string]any
	if secretsVal, ok := config["secrets"].([]any); ok {
		for _, s := range secretsVal {
			if secret, ok := s.(map[string]any); ok {
				secrets = append(secrets, map[string]any{
					"name":  secret["name"],
					"value": "***",
					"type":  secret["type"],
				})
			}
		}
	}

	if secrets == nil {
		secrets = []map[string]any{}
	}

	writeJSON(w, map[string]any{"value": secrets})
}

func (h *Handler) ListContainerAppsBySubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, ok := h.scanValues(w, "containerapp:"+sub+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]any{"value": items})
}

func (h *Handler) CreateContainerAppSecrets(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.containerAppKey(sub, rg, name)
	app, ok := h.getMap(w, key, "Microsoft.App/containerApps", name)
	if !ok {
		return
	}

	var input struct {
		Properties struct {
			Secrets []map[string]any `json:"secrets"`
		} `json:"properties"`
	}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	secrets := input.Properties.Secrets
	if secrets == nil {
		secrets = []map[string]any{}
	}

	props, _ := app["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
	}
	config, _ := props["configuration"].(map[string]any)

	if config == nil {
		config = map[string]any{}
	}

	config["secrets"] = secrets
	props["configuration"] = config
	app["properties"] = props
	if err := h.store.Put(key, app); err != nil {
		azerr.Write(w, err)
		return
	}

	var response []map[string]any
	for _, s := range secrets {
		response = append(response, map[string]any{
			"name":  s["name"],
			"value": "***",
			"type":  s["type"],
		})
	}

	writeJSON(w, map[string]any{"value": response})
}
