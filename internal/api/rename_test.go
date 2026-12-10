package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func rename(h *JobsHandler, jobID, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPatch, "/api/jobs/"+jobID, strings.NewReader(body))
	req.SetPathValue("id", jobID)
	rec := httptest.NewRecorder()
	h.Rename(rec, req)
	return rec
}

// Rejected before any query runs, so no database is needed.
func TestRenameRejectsBadRequests(t *testing.T) {
	h := &JobsHandler{DevelopmentUserID: testUserID}
	for label, c := range map[string]struct{ id, body string }{
		"bad id":       {"abc", `{"name":"x"}`},
		"bad JSON":     {testUserID, `name=x`},
		"missing name": {testUserID, `{}`},
		"blank name":   {testUserID, `{"name":"   "}`},
		"line break":   {testUserID, `{"name":"a\nb"}`},
		"null byte":    {testUserID, `{"name":"a\u0000b"}`},
		"too long":     {testUserID, `{"name":"` + strings.Repeat("é", 101) + `"}`},
	} {
		if rec := rename(h, c.id, c.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", label, rec.Code)
		}
	}
	if rec := rename(&JobsHandler{}, testUserID, `{"name":"x"}`); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("no identity: status = %d, want 503", rec.Code)
	}
}

func TestRenameSavesOwnJobOnly(t *testing.T) {
	h, _, stranger, jobID := resultsFixture(t)

	// Spaces at the ends are removed; 100 characters is still allowed.
	if rec := rename(h, jobID, `{"name":"`+strings.Repeat("é", 100)+`"}`); rec.Code != http.StatusOK {
		t.Errorf("100 characters: %d %s", rec.Code, rec.Body.String())
	}
	rec := rename(h, jobID, `{"name":"  Weekly report  "}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Weekly report"`) {
		t.Fatalf("rename: %d %s", rec.Code, rec.Body.String())
	}

	// Someone else's job -> 404, and the name is left alone.
	other := &JobsHandler{DB: h.DB, DevelopmentUserID: stranger}
	if rec := rename(other, jobID, `{"name":"stolen"}`); rec.Code != http.StatusNotFound {
		t.Errorf("stranger: %d, want 404", rec.Code)
	}

	var d struct{ Name, Status string }
	json.Unmarshal(get(h.Get, "/api/jobs/"+jobID, jobID).Body.Bytes(), &d)
	if d.Name != "Weekly report" || d.Status != "queued" {
		t.Errorf("job after rename = %+v", d)
	}
}
