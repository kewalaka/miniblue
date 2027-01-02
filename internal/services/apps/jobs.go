package apps

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
)

func (h *Handler) jobKey(sub, rg, name string) string {
	return "containerjob:" + sub + ":" + rg + ":" + name
}

func (h *Handler) RegisterJobs(r chi.Router) {
	r.Get("/subscriptions/{subscriptionId}/providers/Microsoft.App/jobs", h.ListJobsBySubscription)

	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.App/jobs", func(r chi.Router) {
		r.Get("/", h.ListJobs)
		r.Patch("/{name}", h.UpdateJob)
		r.Route("/{name}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateJob)
			r.Get("/", h.GetJob)
			r.Get("/detectorProperties/{apiName}", h.ProxyGet)
			r.Get("/detectors", h.ListDetectors)
			r.Get("/detectors/{detectorName}", h.GetDetector)
			r.Post("/listSecrets", h.ListSecrets)
			r.Post("/start", h.StartJob)
			r.Post("/stop", h.StopJob)
			r.Post("/stopExecution", h.StopExecution)
			r.Post("/stopMultipleExecutions", h.StopMultipleExecutions)
			r.Delete("/", h.DeleteJob)
		})
	})
}

func (h *Handler) buildJobResponse(sub, rg, name string, input map[string]interface{}) map[string]interface{} {
	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/jobs/" + name

	props, _ := input["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}

	location, _ := input["location"].(string)
	if location == "" {
		location = "eastus"
	}

	tags, _ := input["tags"].(map[string]interface{})
	if tags == nil {
		tags = map[string]interface{}{}
	}

	environmentID := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/managedEnvironments/default"
	if envID, ok := props["environmentId"].(string); ok && envID != "" {
		environmentID = envID
	}

	return map[string]interface{}{
		"id":       id,
		"name":     name,
		"type":     "Microsoft.App/jobs",
		"location": location,
		"tags":     tags,
		"properties": map[string]interface{}{
			"provisioningState":   "Succeeded",
			"environmentId":       environmentID,
			"configuration":       props["configuration"],
			"template":            props["template"],
			"workloadProfileName": props["workloadProfileName"],
		},
	}
}

func (h *Handler) CreateOrUpdateJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	var input map[string]interface{}
	if !decodeOptionalJSON(w, r, &input) {
		return
	}

	job := h.buildJobResponse(sub, rg, name, input)
	k := h.jobKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, job); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, job)
}

func (h *Handler) GetJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	job, ok := h.getMap(w, h.jobKey(sub, rg, name), "Microsoft.App/jobs", name)
	if !ok {
		return
	}
	writeJSON(w, job)
}

func (h *Handler) DeleteJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	removed, err := h.store.Remove(h.jobKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.App/jobs", name)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (h *Handler) ListJobs(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	items, ok := h.scanValues(w, "containerjob:"+sub+":"+rg+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) StartJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.jobKey(sub, rg, name)
	job, ok := h.getMap(w, key, "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	props, _ := job["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Running"
	job["properties"] = props
	if err := h.store.Put(key, job); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, job)
}

func (h *Handler) StopJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.jobKey(sub, rg, name)
	job, ok := h.getMap(w, key, "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	props, _ := job["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Stopped"
	job["properties"] = props
	if err := h.store.Put(key, job); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, job)
}

func (h *Handler) ListJobsBySubscription(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	items, ok := h.scanValues(w, "containerjob:"+sub+":")
	if !ok {
		return
	}
	writeJSON(w, map[string]interface{}{"value": items})
}

func (h *Handler) ListSecrets(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	job, ok := h.getMap(w, h.jobKey(sub, rg, name), "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	props, _ := job["properties"].(map[string]interface{})
	config, _ := props["configuration"].(map[string]interface{})
	secrets, _ := config["secrets"].([]interface{})

	secretList := []map[string]interface{}{}
	for _, s := range secrets {
		if secret, ok := s.(map[string]interface{}); ok {
			secretList = append(secretList, map[string]interface{}{
				"name": secret["name"],
			})
		}
	}
	writeJSON(w, map[string]interface{}{"value": secretList})
}

func (h *Handler) UpdateJob(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.jobKey(sub, rg, name)
	job, ok := h.getMap(w, key, "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	var patch map[string]interface{}
	if !decodeOptionalJSON(w, r, &patch) {
		return
	}

	if tags, ok := patch["tags"].(map[string]interface{}); ok {
		job["tags"] = tags
	}
	if identity, ok := patch["identity"]; ok {
		job["identity"] = identity
	}
	if props, ok := patch["properties"].(map[string]interface{}); ok {
		jobProps, _ := job["properties"].(map[string]interface{})
		if jobProps == nil {
			jobProps = map[string]interface{}{}
		}
		for k, v := range props {
			jobProps[k] = v
		}
		job["properties"] = jobProps
	}

	if err := h.store.Put(key, job); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusOK)
	writeJSON(w, job)
}

func (h *Handler) GetDetector(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")
	detectorName := chi.URLParam(r, "detectorName")

	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/jobs/" + name + "/detectors/" + detectorName

	writeJSON(w, map[string]interface{}{
		"id":   id,
		"name": detectorName,
		"type": "Microsoft.App/jobs/detectors",
		"properties": map[string]interface{}{
			"metadata": map[string]interface{}{
				"id":          detectorName,
				"name":        detectorName,
				"description": "Detector data for Container App Job",
				"author":      "",
				"category":    "Availability and Performance",
				"type":        "Detector",
				"score":       0,
			},
			"status": map[string]interface{}{
				"statusId": 3,
			},
		},
	})
}

func (h *Handler) ListDetectors(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	id := "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.App/jobs/" + name

	writeJSON(w, map[string]interface{}{
		"value": []map[string]interface{}{
			{
				"id":   id + "/detectors/containerappjobnetworkIO",
				"name": "containerappjobnetworkIO",
				"type": "Microsoft.App/jobs/detectors",
			},
		},
	})
}

func (h *Handler) ProxyGet(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	job, ok := h.getMap(w, h.jobKey(sub, rg, name), "Microsoft.App/jobs", name)
	if !ok {
		return
	}
	writeJSON(w, job)
}

func (h *Handler) StopExecution(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.jobKey(sub, rg, name)
	job, ok := h.getMap(w, key, "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	props, _ := job["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Stopped"
	job["properties"] = props
	if err := h.store.Put(key, job); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, job)
}

func (h *Handler) StopMultipleExecutions(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "name")

	key := h.jobKey(sub, rg, name)
	job, ok := h.getMap(w, key, "Microsoft.App/jobs", name)
	if !ok {
		return
	}

	props, _ := job["properties"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["provisioningState"] = "Stopped"
	job["properties"] = props
	if err := h.store.Put(key, job); err != nil {
		azerr.Write(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
	writeJSON(w, map[string]interface{}{
		"value": []interface{}{job},
	})
}
