package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"telos/internal/events"
)

// TEL-43: the worker Logs page shows one worker's real events.

func sampleWorkerEvents() []events.WorkerEntry {
	at := time.Date(2026, 12, 7, 10, 0, 7, 0, time.UTC)
	one, two := 0, 1
	mk := func(typ, label, msg string, task *int, jobID, jobName string) events.WorkerEntry {
		e := events.WorkerEntry{JobID: jobID, JobName: jobName}
		e.Type, e.Label, e.Message, e.Task, e.Worker, e.CreatedAt = typ, label, msg, task, "laptop-1", at
		return e
	}
	job := "1ff36e00-f3c5-43a0-8f15-a1598a487b67"
	return []events.WorkerEntry{
		mk(events.TaskFailed, "Task failed", "out of memory", &two, job, "Report <draft>"),
		mk(events.TaskRetry, "Task retrying", "will retry", &two, job, "Report <draft>"),
		mk(events.TaskCompleted, "Task done", "Task completed", &one, job, ""),
		mk(events.WorkerRegistered, "Worker registered", "Worker registered", nil, "", ""),
	}
}

func TestWorkerLogRows(t *testing.T) {
	rows := workerLogRows(sampleWorkerEvents(), "")
	if len(rows) != 4 {
		t.Fatalf("got %d rows, want 4", len(rows))
	}
	if rows[0].Level != "ERROR" || rows[0].LevelClass != "error" || rows[0].Task != "Task 2" ||
		rows[0].Job != "Report <draft> (1ff36e00)" {
		t.Errorf("failed row = %+v", rows[0])
	}
	if rows[1].Level != "WARN" || rows[2].Level != "INFO" {
		t.Errorf("levels = %s, %s", rows[1].Level, rows[2].Level)
	}
	if rows[2].Job != "Job (1ff36e00)" { // job without a name
		t.Errorf("unnamed job = %q", rows[2].Job)
	}
	if rows[3].Job != "" || rows[3].Task != "" {
		t.Errorf("worker event should have no job or task: %+v", rows[3])
	}
	if rows[0].Time != "7 Dec 10:00:07" {
		t.Errorf("time = %q", rows[0].Time)
	}

	// The level filter keeps only that level.
	if got := workerLogRows(sampleWorkerEvents(), "ERROR"); len(got) != 1 || got[0].Event != "Task failed" {
		t.Errorf("ERROR only = %+v", got)
	}
	if got := workerLogRows(sampleWorkerEvents(), "WARN"); len(got) != 1 || got[0].Event != "Task retrying" {
		t.Errorf("WARN only = %+v", got)
	}
}

func TestWorkerLogsTemplate(t *testing.T) {
	t.Chdir("../..") // templates/ is at the repository root

	cases := []struct {
		name string
		data WorkerLogsData
		want []string
	}{
		{"events", WorkerLogsData{Worker: "laptop-1", Workers: []string{"laptop-1", "laptop-2"},
			Logs: workerLogRows(sampleWorkerEvents(), "")},
			[]string{"Task failed", "Task 2", "Report &lt;draft&gt; (1ff36e00)", `<option value="laptop-1" selected>`, "laptop-2"}},
		{"no workers", WorkerLogsData{}, []string{"No workers have registered yet."}},
		{"idle worker", WorkerLogsData{Worker: "laptop-2", Workers: []string{"laptop-2"}},
			[]string{"laptop-2 has not done anything yet."}},
		{"empty level", WorkerLogsData{Worker: "laptop-1", Workers: []string{"laptop-1"}, Level: "ERROR"},
			[]string{"No ERROR events for laptop-1."}},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		render(rec, httptest.NewRequest(http.MethodGet, "/worker/logs", nil), "worker",
			"worker/logs.html", PageData{Title: "Logs", Data: c.data})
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
