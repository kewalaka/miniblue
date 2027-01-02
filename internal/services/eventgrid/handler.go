package eventgrid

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

type Topic struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Type       string     `json:"type"`
	Location   string     `json:"location"`
	Properties TopicProps `json:"properties"`
}

type TopicProps struct {
	ProvisioningState string `json:"provisioningState"`
	Endpoint          string `json:"endpoint"`
}

type Handler struct {
	store *store.Store
}

func NewHandler(s *store.Store) *Handler {
	return &Handler{store: s}
}

func (h *Handler) Register(r chi.Router) {
	r.Route("/subscriptions/{subscriptionId}/resourceGroups/{resourceGroupName}/providers/Microsoft.EventGrid/topics", func(r chi.Router) {
		r.Get("/", h.ListTopics)
		r.Route("/{topicName}", func(r chi.Router) {
			r.Put("/", h.CreateOrUpdateTopic)
			r.Get("/", h.GetTopic)
			r.Delete("/", h.DeleteTopic)
			r.Post("/listKeys", h.ListKeys)
		})
	})
	r.Post("/eventgrid/{topicName}/events", h.PublishEvents)
}

func writeJSON(w http.ResponseWriter, v any) {
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("[eventgrid] failed to write JSON response: %v", err)
	}
}

func (h *Handler) topicKey(sub, rg, name string) string {
	return "eg:topic:" + sub + ":" + rg + ":" + name
}

func (h *Handler) CreateOrUpdateTopic(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "topicName")

	var topic Topic
	if err := json.NewDecoder(r.Body).Decode(&topic); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Invalid request body: "+err.Error())
		return
	}
	topic.ID = "/subscriptions/" + sub + "/resourceGroups/" + rg + "/providers/Microsoft.EventGrid/topics/" + name
	topic.Name = name
	topic.Type = "Microsoft.EventGrid/topics"
	topic.Properties.ProvisioningState = "Succeeded"
	topic.Properties.Endpoint = "https://" + name + ".eastus-1.eventgrid.azure.net/api/events"

	k := h.topicKey(sub, rg, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if err := h.store.Put(k, topic); err != nil {
		azerr.Write(w, err)
		return
	}

	if exists {
		w.WriteHeader(http.StatusOK)
	} else {
		w.WriteHeader(http.StatusCreated)
	}
	writeJSON(w, topic)
}

func (h *Handler) GetTopic(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "topicName")

	v, ok, err := store.GetAs[any](h.store, h.topicKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !ok {
		azerr.NotFound(w, "Microsoft.EventGrid/topics", name)
		return
	}
	writeJSON(w, v)
}

func (h *Handler) DeleteTopic(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "topicName")
	removed, err := h.store.Remove(h.topicKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !removed {
		azerr.NotFound(w, "Microsoft.EventGrid/topics", name)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (h *Handler) ListTopics(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	kvs, err := h.store.Scan("eg:topic:" + sub + ":" + rg + ":")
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

func (h *Handler) ListKeys(w http.ResponseWriter, r *http.Request) {
	sub := chi.URLParam(r, "subscriptionId")
	rg := chi.URLParam(r, "resourceGroupName")
	name := chi.URLParam(r, "topicName")
	_, exists, err := h.store.Lookup(h.topicKey(sub, rg, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "Microsoft.EventGrid/topics", name)
		return
	}
	writeJSON(w, map[string]interface{}{
		"key1": "miniblue-eventgrid-key1",
		"key2": "miniblue-eventgrid-key2",
	})
}

func (h *Handler) PublishEvents(w http.ResponseWriter, r *http.Request) {
	// Accept and store events
	var events []interface{}
	if err := json.NewDecoder(r.Body).Decode(&events); err != nil {
		azerr.BadRequest(w, "Invalid event payload: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusOK)
}
