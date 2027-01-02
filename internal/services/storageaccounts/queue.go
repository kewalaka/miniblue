package storageaccounts

import "net/http"

func (h *Handler) GetQueueServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.getServiceProperties(w, r, "queueServices")
}

func (h *Handler) SetQueueServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.setServiceProperties(w, r, "queueServices")
}

func (h *Handler) PatchQueueServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.patchServiceProperties(w, r, "queueServices")
}
