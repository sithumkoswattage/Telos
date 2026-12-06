package events

// Database tests. They use the telos_test database and are skipped without
// TELOS_TEST_DATABASE_URL. Run them with: go test -p 1 ./...

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"

	"telos/internal/db"
)

func openEventsTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TELOS_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TELOS_TEST_DATABASE_URL not set; skipping database tests")
	}
	database, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`TRUNCATE events, tasks, jobs, workers, users CASCADE`); err != nil {
		t.Fatal(err)
	}
	return database
}

func TestRecordAndReadTimeline(t *testing.T) {
	database := openEventsTestDB(t)
	ctx := context.Background()

	var userID, jobID, otherJobID, taskID, workerID string
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(database.QueryRow(`INSERT INTO users (email, password_hash) VALUES ('e@test', 'x') RETURNING id`).Scan(&userID))
	must(database.QueryRow(`INSERT INTO jobs (user_id, name, type) VALUES ($1, 'a', 'text_processing') RETURNING id`, userID).Scan(&jobID))
	must(database.QueryRow(`INSERT INTO jobs (user_id, name, type) VALUES ($1, 'b', 'text_processing') RETURNING id`, userID).Scan(&otherJobID))
	must(database.QueryRow(`INSERT INTO tasks (job_id, task_index, priority) VALUES ($1, 2, 'normal') RETURNING id`, jobID).Scan(&taskID))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('laptop-1', '') RETURNING id`).Scan(&workerID))

	Job(ctx, database, jobID, "", JobSubmitted, "Job submitted")
	Task(ctx, database, taskID, workerID, TaskAssigned, "Task assigned") // job looked up from the task
	Job(ctx, database, otherJobID, "", JobSubmitted, "other job")        // must not show up below
	Worker(ctx, database, workerID, WorkerRegistered, "Worker registered")
	// An unknown task writes nothing (and does not crash).
	Task(ctx, database, "00000000-0000-0000-0000-000000000000", "", TaskStarted, "nothing")

	list, err := ForJob(ctx, database, jobID)
	must(err)
	if len(list) != 2 {
		t.Fatalf("got %d events, want 2: %+v", len(list), list)
	}
	if list[0].Type != JobSubmitted || list[0].Task != nil || list[0].Worker != "" {
		t.Errorf("first event = %+v", list[0])
	}
	if list[0].Label != "Submitted" || list[1].Label != "Task assigned" {
		t.Errorf("labels = %q, %q", list[0].Label, list[1].Label)
	}
	second := list[1]
	if second.Type != TaskAssigned || second.Task == nil || *second.Task != 2 || second.Worker != "laptop-1" {
		t.Errorf("second event = %+v, want task.assigned for task 2 by laptop-1", second)
	}

	var workerEvents int
	must(database.QueryRow(`SELECT COUNT(*) FROM events WHERE type = $1 AND job_id IS NULL`, WorkerRegistered).Scan(&workerEvents))
	if workerEvents != 1 {
		t.Errorf("worker.registered events without a job = %d, want 1", workerEvents)
	}
}

func TestForJobWithNoEventsIsEmpty(t *testing.T) {
	database := openEventsTestDB(t)
	list, err := ForJob(context.Background(), database, "00000000-0000-0000-0000-000000000000")
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list) != 0 {
		t.Errorf("want an empty (not nil) list, got %#v", list)
	}
}

func TestLabel(t *testing.T) {
	if got := Label(TaskCompleted); got != "Task done" {
		t.Errorf("Label(task.completed) = %q", got)
	}
	if got := Label("something.new"); got != "something.new" {
		t.Errorf("unknown types should come back unchanged, got %q", got)
	}
}

// TEL-43: the worker Logs page shows one worker's events, newest first,
// with the job each one was about.
func TestForWorker(t *testing.T) {
	database := openEventsTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	var userID, jobID, taskID, busy, idle, other string
	must(database.QueryRow(`INSERT INTO users (email, password_hash) VALUES ('w@test', 'x') RETURNING id`).Scan(&userID))
	must(database.QueryRow(`INSERT INTO jobs (user_id, name, type) VALUES ($1, 'report', 'text_processing') RETURNING id`, userID).Scan(&jobID))
	must(database.QueryRow(`INSERT INTO tasks (job_id, task_index, priority) VALUES ($1, 0, 'normal') RETURNING id`, jobID).Scan(&taskID))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('busy', '') RETURNING id`).Scan(&busy))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('idle', '') RETURNING id`).Scan(&idle))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('other', '') RETURNING id`).Scan(&other))

	Worker(ctx, database, other, WorkerRegistered, "Worker registered")
	Task(ctx, database, taskID, busy, TaskAssigned, "Task assigned (attempt 1)")
	Task(ctx, database, taskID, busy, TaskRetry, "Task failed, will retry")
	Task(ctx, database, taskID, busy, TaskCompleted, "Task completed")
	Job(ctx, database, jobID, "", JobCompleted, "Job completed") // no worker: not in anyone's log

	list, err := ForWorker(ctx, database, "busy", 0)
	must(err)
	if len(list) != 3 {
		t.Fatalf("got %d events, want 3: %+v", len(list), list)
	}
	first := list[0] // newest first
	if first.Type != TaskCompleted || first.Label != "Task done" || first.JobID != jobID ||
		first.JobName != "report" || first.Task == nil || *first.Task != 0 || first.Worker != "busy" {
		t.Errorf("newest event = %+v", first)
	}
	if list[2].Type != TaskAssigned {
		t.Errorf("oldest event = %+v, want task.assigned", list[2])
	}

	// A worker event that is not about a job still shows, without a job.
	list, err = ForWorker(ctx, database, "other", 0)
	must(err)
	if len(list) != 1 || list[0].JobID != "" || list[0].Label != "Worker registered" {
		t.Errorf("other worker = %+v", list)
	}

	// The limit keeps the newest events.
	list, _ = ForWorker(ctx, database, "busy", 1)
	if len(list) != 1 || list[0].Type != TaskCompleted {
		t.Errorf("limit 1 = %+v", list)
	}

	// Unknown worker: empty, not nil.
	list, err = ForWorker(ctx, database, "nobody", 0)
	must(err)
	if list == nil || len(list) != 0 {
		t.Errorf("unknown worker = %#v", list)
	}

	// Most recently active first, workers with no events last.
	names, err := WorkerNames(ctx, database)
	must(err)
	if strings.Join(names, ",") != "busy,other,idle" {
		t.Errorf("worker names = %v, want busy,other,idle", names)
	}
}

func TestLevel(t *testing.T) {
	for typ, want := range map[string]string{TaskFailed: "ERROR", JobFailed: "ERROR",
		TaskRetry: "WARN", TaskCompleted: "INFO", JobSubmitted: "INFO"} {
		if got := Level(typ); got != want {
			t.Errorf("Level(%s) = %s, want %s", typ, got, want)
		}
	}
}
