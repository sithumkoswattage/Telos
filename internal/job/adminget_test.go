package job

import (
	"context"
	"errors"
	"testing"
)

// TEL-43: the admin job page can open any user's job, and sees who
// submitted it and which workers ran it. Get still checks the owner.
func TestAdminGetAnyOwner(t *testing.T) {
	database := openJobTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	var owner, other, jobID, w1, w2 string
	must(database.QueryRow(`INSERT INTO users (email, password_hash) VALUES ('owner@test', 'x') RETURNING id`).Scan(&owner))
	must(database.QueryRow(`INSERT INTO users (email, password_hash) VALUES ('other@test', 'x') RETURNING id`).Scan(&other))
	must(database.QueryRow(
		`INSERT INTO jobs (user_id, name, type, status) VALUES ($1, 'report', 'text_processing', 'running') RETURNING id`,
		owner).Scan(&jobID))

	// Not split yet: no workers.
	a, err := AdminGet(ctx, database, jobID)
	must(err)
	if a.ID != jobID || a.Name != "report" || a.Owner != "owner@test" || a.Workers != "" {
		t.Errorf("before tasks: %+v", a)
	}

	// Three tasks on two workers (one runs two of them): each name once.
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('laptop-1', 'x') RETURNING id`).Scan(&w1))
	must(database.QueryRow(`INSERT INTO workers (name, token_hash) VALUES ('laptop-2', 'x') RETURNING id`).Scan(&w2))
	for i, w := range []string{w1, w1, w2} {
		_, err := database.Exec(
			`INSERT INTO tasks (job_id, task_index, priority, status, worker_id) VALUES ($1, $2, 'normal', 'running', $3)`,
			jobID, i, w)
		must(err)
	}
	a, err = AdminGet(ctx, database, jobID)
	must(err)
	if a.Workers != "laptop-1, laptop-2" || a.Progress.Total != 3 || a.Progress.Running != 3 {
		t.Errorf("with tasks: workers %q, progress %+v", a.Workers, a.Progress)
	}

	// The owner check in Get is unchanged.
	if _, err := Get(ctx, database, jobID, other); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get by another user: err = %v, want ErrNotFound", err)
	}
	if _, err := Get(ctx, database, jobID, owner); err != nil {
		t.Errorf("Get by the owner: %v", err)
	}

	// Unknown and malformed ids.
	if _, err := AdminGet(ctx, database, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown id: err = %v, want ErrNotFound", err)
	}
	if _, err := AdminGet(ctx, database, "not-a-uuid"); !errors.Is(err, ErrInvalidJobID) {
		t.Errorf("bad id: err = %v, want ErrInvalidJobID", err)
	}
}
