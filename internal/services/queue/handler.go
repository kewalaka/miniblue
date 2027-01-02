package queue

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/kewalaka/miniblue/internal/azerr"
	"github.com/kewalaka/miniblue/internal/store"
)

type Message struct {
	MessageId      string `json:"messageId"`
	MessageText    string `json:"messageText"`
	InsertionTime  string `json:"insertionTime"`
	ExpirationTime string `json:"expirationTime"`
	PopReceipt     string `json:"popReceipt"`
	DequeueCount   int    `json:"dequeueCount"`
}

type Handler struct {
	store *store.Store
	msgId int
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
		log.Printf("queue write response: %v", err)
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
	r.Route("/queue/{accountName}", func(r chi.Router) {
		r.Get("/", h.ListQueues)
		r.Route("/{queueName}", func(r chi.Router) {
			r.Put("/", h.CreateQueue)
			r.Get("/", h.GetQueue)
			r.Delete("/", h.DeleteQueue)
			r.Route("/messages", func(r chi.Router) {
				r.Post("/", h.SendMessage)
				r.Get("/", h.ReceiveMessages)
				r.Delete("/", h.ClearMessages)
			})
		})
	})
}

func (h *Handler) queueKey(account, name string) string {
	return "queue:meta:" + account + ":" + name
}

func (h *Handler) msgPrefix(account, name string) string {
	return "queue:msg:" + account + ":" + name + ":"
}

func (h *Handler) CreateQueue(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	k := h.queueKey(account, name)
	_, exists, err := h.store.Lookup(k)
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if exists {
		azerr.Conflict(w, "StorageQueue", name)
		return
	}

	meta := map[string]interface{}{
		"name":    name,
		"created": time.Now().UTC().Format(time.RFC3339),
	}
	if err := h.store.Put(k, meta); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (h *Handler) GetQueue(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	_, exists, err := h.store.Lookup(h.queueKey(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "StorageQueue", name)
		return
	}
	entries, err := h.store.Scan(h.msgPrefix(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"name":                    name,
		"approximateMessageCount": len(entries),
	})
}

func (h *Handler) ListQueues(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	items, err := h.scanItems(h.queueKey(account, ""))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"queueUrls": items})
}

func (h *Handler) DeleteQueue(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	deleted, err := h.store.Remove(h.queueKey(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !deleted {
		azerr.NotFound(w, "StorageQueue", name)
		return
	}
	if _, err := h.store.RemovePrefix(h.msgPrefix(account, name)); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) SendMessage(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	_, exists, err := h.store.Lookup(h.queueKey(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "StorageQueue", name)
		return
	}

	var body struct {
		MessageText string `json:"messageText"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		azerr.BadRequest(w, "Invalid message body: "+err.Error())
		return
	}

	h.msgId++
	now := time.Now().UTC()
	msg := Message{
		MessageId:      fmt.Sprintf("%d", h.msgId),
		MessageText:    body.MessageText,
		InsertionTime:  now.Format(time.RFC3339),
		ExpirationTime: now.Add(7 * 24 * time.Hour).Format(time.RFC3339),
		PopReceipt:     fmt.Sprintf("pop-%d", h.msgId),
		DequeueCount:   0,
	}

	if err := h.store.Put(h.msgPrefix(account, name)+msg.MessageId, msg); err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, msg)
}

func (h *Handler) ReceiveMessages(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	_, exists, err := h.store.Lookup(h.queueKey(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "StorageQueue", name)
		return
	}

	items, err := h.scanItems(h.msgPrefix(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"messages": items})
}

func (h *Handler) ClearMessages(w http.ResponseWriter, r *http.Request) {
	account := chi.URLParam(r, "accountName")
	name := chi.URLParam(r, "queueName")

	_, exists, err := h.store.Lookup(h.queueKey(account, name))
	if err != nil {
		azerr.Write(w, err)
		return
	}
	if !exists {
		azerr.NotFound(w, "StorageQueue", name)
		return
	}

	if _, err := h.store.RemovePrefix(h.msgPrefix(account, name)); err != nil {
		azerr.Write(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
