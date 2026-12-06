package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"telos/internal/events"
	"telos/internal/job"
	"telos/internal/model"
)

// TEL-43: what the admin job page shows, built from a job and its events.

func sampleAdminDetail(status string) job.AdminDetail {
	created := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)
	started := created.Add(5 * time.Second)
	completed := started.Add(65 * time.Second)
	d := job.AdminDetail{Owner: "dev@telos.local", Workers: "laptop-1, laptop-2"}
	d.ID = "1ff36e00-f3c5-43a0-8f15-a1598a487b67"
	d.Name = "Report <draft>"
	d.Type = "text_processing"
	d.Queue = "text-processing"
	d.Priority = "high"
	d.Status = status
	d.CreatedAt = created
	d.StartedAt = &started
	switch status {
	case "completed":
		d.CompletedAt = &completed
		d.Result = []byte(`{"characters":1000000,"lines":50000,"words":200000}`)
		d.Progress = model.Progress{Total: 4, Done: 4, Percent: 100}
	case "failed":
		d.CompletedAt = &completed
		d.Error = "task 2 failed: out of memory"
		d.Progress = model.Progress{Total: 4, Done: 2, Failed: 1, Running: 1, Percent: 50}
	default:
		d.Progress = model.Progress{Total: 4, Done: 1, Running: 2, Pending: 1, Percent: 25}
	}
	return d
}

func sampleEvents() []events.Entry {
	at := time.Date(2026, 12, 7, 10, 0, 7, 0, time.UTC)
	two := 1
	return []events.Entry{
		{Type: events.JobSubmitted, Label: "Submitted", Message: "Job submitted with high priority", CreatedAt: at},
		{Type: events.TaskCompleted, Label: "Task done", Message: "Task completed", Task: &two, Worker: "laptop-1", CreatedAt: at},
	}
}

func TestBuildJobDetailsRunning(t *testing.T) {
	d := buildJobDetails(sampleAdminDetail("running"), sampleEvents(), "logs", time.Date(2026, 12, 7, 10, 1, 0, 0, time.UTC))

	if d.Status != "Running" || d.StatusClass != "running" || d.Priority != "High" || d.ShortID != "1ff36e00" {
		t.Errorf("header = %+v", d)
	}
	if d.Percent != 25 || d.TasksDone != 1 || d.TasksTotal != 4 || d.TasksNote != "2 running, 1 waiting" {
		t.Errorf("progress: %d%% %d/%d %q", d.Percent, d.TasksDone, d.TasksTotal, d.TasksNote)
	}
	if !d.Steps[0].Done || !d.Steps[1].Done || d.Steps[2].Done {
		t.Errorf("steps = %+v, want submitted and started only", d.Steps)
	}
	if d.Elapsed != "55s" { // started 10:00:05, now 10:01:00
		t.Errorf("elapsed = %q", d.Elapsed)
	}
	if len(d.Logs) != 2 || d.Logs[0].Task != "" || d.Logs[1].Task != "Task 2" ||
		d.Logs[1].Class != "completed" || d.Logs[1].Worker != "laptop-1" || d.Logs[0].Class != "queued" {
		t.Errorf("logs = %+v", d.Logs)
	}
	if d.HasResult {
		t.Error("a running job has no result")
	}
}

func TestBuildJobDetailsCompleted(t *testing.T) {
	d := buildJobDetails(sampleAdminDetail("completed"), nil, "output", time.Now())
	if !d.HasResult || len(d.Counts) != 3 || d.Counts[0].Label != "Words" || d.Counts[0].Value != "200,000" {
		t.Errorf("counts = %+v", d.Counts)
	}
	if d.Elapsed != "1m 05s" || d.Percent != 100 || !d.Steps[2].Done {
		t.Errorf("elapsed %q percent %d steps %+v", d.Elapsed, d.Percent, d.Steps)
	}
	if d.DownloadURL != "/admin/jobs/result?download=1&id="+d.ID {
		t.Errorf("download url = %q", d.DownloadURL)
	}
}

func TestBuildJobDetailsOtherResultShownAsJSON(t *testing.T) {
	a := sampleAdminDetail("completed")
	a.Result = []byte(`{"rows":[[1,2]]}`)
	d := buildJobDetails(a, nil, "output", time.Now())
	if d.Counts != nil || !strings.Contains(d.RawResult, `"rows"`) {
		t.Errorf("counts %+v raw %q", d.Counts, d.RawResult)
	}
}

// TestAdminJobDetailsTemplate renders the real template for each tab and
// state, so a mistake in the template fails here instead of on the page.
func TestAdminJobDetailsTemplate(t *testing.T) {
	t.Chdir("../..") // templates/ is at the repository root

	cases := []struct {
		status, tab string
		want        []string
		notWant     []string
	}{
		{"running", "logs", []string{"Task done", "Task 2", "laptop-1", "1 of 4 tasks done", "2 running, 1 waiting"}, nil},
		{"running", "output", []string{"will appear here when the job is completed"}, []string{"Download Result"}},
		{"completed", "output", []string{"Download Result", "200,000", "/admin/jobs/result?download=1&amp;id=1ff36e00"}, nil},
		{"failed", "output", []string{"This job failed", "out of memory"}, []string{"Download Result"}},
	}
	for _, c := range cases {
		data := buildJobDetails(sampleAdminDetail(c.status), sampleEvents(), c.tab, time.Now())
		rec := httptest.NewRecorder()
		render(rec, httptest.NewRequest(http.MethodGet, "/admin/jobs/details", nil), "admin",
			"admin/job-details.html", PageData{Title: "Job Details", Data: data})
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s/%s: status %d: %s", c.status, c.tab, rec.Code, body)
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s/%s: page missing %q", c.status, c.tab, w)
			}
		}
		for _, w := range c.notWant {
			if strings.Contains(body, w) {
				t.Errorf("%s/%s: page should not contain %q", c.status, c.tab, w)
			}
		}
		// The job name is user input: it must be escaped.
		if strings.Contains(body, "Report <draft>") || !strings.Contains(body, "Report &lt;draft&gt;") {
			t.Errorf("%s/%s: job name not escaped", c.status, c.tab)
		}
	}
}
