package storageaccounts

import "net/http"

func (h *Handler) GetFileServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.getServiceProperties(w, r, "fileServices")
}

func (h *Handler) SetFileServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.setServiceProperties(w, r, "fileServices")
}

func (h *Handler) PatchFileServiceProperties(w http.ResponseWriter, r *http.Request) {
	h.patchServiceProperties(w, r, "fileServices")
}
