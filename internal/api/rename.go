package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"telos/internal/job"
)

// Rename handles PATCH /api/jobs/{id} (TEL-82: click-to-edit job name).
//
// Request:  {"name":"Weekly report"}
// Response: 200 {"id":"<uuid>","name":"Weekly report"}
//
//	400 the name is empty, too long or not one line
//	404 no such job for this user
func (h *JobsHandler) Rename(w http.ResponseWriter, r *http.Request) {
	userID, ok := h.userID(w)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10) // a name is short
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	id := r.PathValue("id")
	name, err := job.Rename(r.Context(), h.DB, id, userID, req.Name)
	if errors.Is(err, job.ErrInvalidName) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id, "name": name})
}
