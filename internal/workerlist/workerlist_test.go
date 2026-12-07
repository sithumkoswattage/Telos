package workerlist

// The database tests need a PostgreSQL database in TELOS_TEST_DATABASE_URL.
// Run them with: go test -p 1 ./...

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"telos/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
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

func TestDisplayStatus(t *testing.T) {
	cases := []struct {
		stored string
		active int
		want   string
	}{
		{"online", 0, Online},
		{"online", 2, Busy},
		{"offline", 0, Offline},
		{"offline", 1, Offline}, // lost worker still holding tasks
	}
	for _, c := range cases {
		if got := DisplayStatus(c.stored, c.active); got != c.want {
			t.Errorf("DisplayStatus(%q, %d) = %q, want %q", c.stored, c.active, got, c.want)
		}
	}
}

func TestListAndCount(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	var userID, jobID, busy, idle, gone string
	must(database.QueryRow(`INSERT INTO users (email, password_hash) VALUES ('w@test', 'x') RETURNING id`).Scan(&userID))
	must(database.QueryRow(`INSERT INTO jobs (user_id, name, type, status) VALUES ($1, 'report', 'text_processing', 'running') RETURNING id`, userID).Scan(&jobID))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash, status, last_heartbeat) VALUES ('b-busy', '', 'online', now() - interval '1 hour') RETURNING id`).Scan(&busy))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash, status) VALUES ('a-idle', '', 'online') RETURNING id`).Scan(&idle))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash, status) VALUES ('c-gone', '', 'offline') RETURNING id`).Scan(&gone))

	// b-busy: 2 done, 1 failed, and task 3 running now (newer than task 2's assignment).
	for i, s := range []struct {
		status   string
		assigned string
	}{{"done", "-10 minutes"}, {"done", "-9 minutes"}, {"failed", "-8 minutes"}, {"running", "-1 minute"}} {
		_, err := database.Exec(`
			INSERT INTO tasks (job_id, task_index, priority, status, worker_id, assigned_at)
			VALUES ($1, $2, 'normal', $3, $4, now() + $5::interval)`,
			jobID, i, s.status, busy, s.assigned)
		must(err)
	}
	// An event newer than b-busy's heartbeat: last seen should be the event.
	must(database.QueryRow(`INSERT INTO events (job_id, worker_id, type, created_at) VALUES ($1, $2, 'task.started', now() - interval '1 minute') RETURNING id`, jobID, busy).Err())

	list, err := List(ctx, database)
	must(err)
	if len(list) != 3 {
		t.Fatalf("got %d workers, want 3: %+v", len(list), list)
	}
	// Busy first, then online, then offline.
	if list[0].Name != "b-busy" || list[1].Name != "a-idle" || list[2].Name != "c-gone" {
		t.Fatalf("order = %s, %s, %s", list[0].Name, list[1].Name, list[2].Name)
	}

	b := list[0]
	if b.Status != Busy || b.ActiveTasks != 1 || b.DoneTasks != 2 || b.FailedTasks != 1 {
		t.Errorf("busy worker = %+v", b)
	}
	if b.CurrentJobID != jobID || b.CurrentJobName != "report" || b.CurrentTask == nil || *b.CurrentTask != 3 {
		t.Errorf("current task = %q %q %v", b.CurrentJobID, b.CurrentJobName, b.CurrentTask)
	}
	if b.LastSeen == nil || time.Since(*b.LastSeen) > 5*time.Minute {
		t.Errorf("last seen = %v, want the event about a minute ago (not the hour-old heartbeat)", b.LastSeen)
	}

	i := list[1]
	if i.Status != Online || i.ActiveTasks != 0 || i.CurrentJobID != "" || i.CurrentTask != nil || i.LastSeen != nil {
		t.Errorf("idle worker = %+v", i)
	}
	if list[2].Status != Offline {
		t.Errorf("offline worker = %+v", list[2])
	}

	if c := Count(list); c != (Counts{Total: 3, Online: 1, Busy: 1, Offline: 1}) {
		t.Errorf("counts = %+v", c)
	}
}

func TestListEmpty(t *testing.T) {
	list, err := List(context.Background(), openTestDB(t))
	if err != nil {
		t.Fatal(err)
	}
	if list == nil || len(list) != 0 {
		t.Errorf("want an empty (not nil) list, got %#v", list)
	}
}
