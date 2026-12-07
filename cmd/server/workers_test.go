package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"telos/internal/workerlist"
)

// TEL-44: the admin Workers page lists the registered workers.

func sampleWorkers(now time.Time) []workerlist.Worker {
	seen := now.Add(-2 * time.Minute)
	task := 1
	return []workerlist.Worker{
		{Name: "laptop 1", Status: workerlist.Busy, RegisteredAt: now.Add(-48 * time.Hour), LastSeen: &seen,
			ActiveTasks: 1, DoneTasks: 7, FailedTasks: 1,
			CurrentJobID: "1ff36e00-f3c5-43a0-8f15-a1598a487b67", CurrentJobName: "Report <draft>", CurrentTask: &task},
		{Name: "laptop-2", Status: workerlist.Online, RegisteredAt: now.Add(-time.Hour)},
		{Name: "old-pc", Status: workerlist.Offline, RegisteredAt: now.Add(-72 * time.Hour), LastSeen: &seen},
	}
}

func TestBuildWorkersData(t *testing.T) {
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	d := buildWorkersData(sampleWorkers(now), now)

	want := map[string]string{"Registered": "3", "Online": "1", "Busy": "1", "Offline": "1"}
	for _, s := range d.Stats {
		if want[s.Label] != s.Value {
			t.Errorf("stat %s = %s, want %s", s.Label, s.Value, want[s.Label])
		}
	}

	busy := d.Workers[0]
	if busy.Status != "Busy" || busy.StatusClass != "busy" || busy.Done != 7 || busy.Failed != 1 {
		t.Errorf("busy row = %+v", busy)
	}
	if busy.Job != "Report <draft> (1ff36e00) · Task 2" ||
		busy.JobURL != "/admin/jobs/details?id=1ff36e00-f3c5-43a0-8f15-a1598a487b67" {
		t.Errorf("current task = %q -> %q", busy.Job, busy.JobURL)
	}
	if busy.LastSeen != "2 min ago" || busy.LastSeenAt != "8 Dec 2026, 09:58:00" {
		t.Errorf("last seen = %q (%q)", busy.LastSeen, busy.LastSeenAt)
	}
	if busy.LogURL != "/worker/logs?worker=laptop+1" { // the name is escaped for the address
		t.Errorf("log url = %q", busy.LogURL)
	}

	idle := d.Workers[1]
	if idle.Job != "" || idle.LastSeen != "—" || idle.LastSeenAt != "" {
		t.Errorf("idle row = %+v", idle)
	}
}

func TestAdminWorkersTemplate(t *testing.T) {
	t.Chdir("../..") // templates/ is at the repository root
	now := time.Now()

	for _, c := range []struct {
		name string
		data AdminWorkersData
		want []string
	}{
		{"workers", buildWorkersData(sampleWorkers(now), now), []string{
			`<span class="pill busy">Busy</span>`, `<span class="pill offline">Offline</span>`,
			"Report &lt;draft&gt; (1ff36e00) · Task 2", "/admin/jobs/details?id=1ff36e00",
			"/worker/logs?worker=laptop&#43;1", "View log"}},
		{"none", buildWorkersData(nil, now), []string{"No workers have registered yet."}},
	} {
		rec := httptest.NewRecorder()
		render(rec, httptest.NewRequest(http.MethodGet, "/admin/workers", nil), "admin",
			"admin/workers.html", PageData{Title: "Workers", Data: c.data})
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", c.name, rec.Code, body)
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: page missing %q", c.name, w)
			}
		}
		if strings.Contains(body, "Report <draft>") {
			t.Errorf("%s: job name not escaped", c.name)
		}
	}
}
