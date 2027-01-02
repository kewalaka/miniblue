package storageaccounts

import "net/http"

func (h *Handler) GetTableServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.getServiceProperties(w, r, "tableServices")
}

func (h *Handler) SetTableServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.setServiceProperties(w, r, "tableServices")
}

func (h *Handler) PatchTableServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.patchServiceProperties(w, r, "tableServices")
}
