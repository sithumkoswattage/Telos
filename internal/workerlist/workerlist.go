// Package workerlist is the admin's view of the registered workers (TEL-44):
// who they are, whether they are online or busy, what they are working on
// and how much they have done.
//
// Nothing here is stored separately: it is read from the workers, tasks and
// events tables every time, so it cannot go out of date.
package workerlist

import (
	"context"
	"database/sql"
	"time"
)

// Display statuses.
const (
	Online  = "online"  // registered and not holding a task
	Busy    = "busy"    // holding an assigned or running task
	Offline = "offline" // marked offline
)

// Worker is one registered worker.
type Worker struct {
	ID           string
	Name         string
	Status       string // Online, Busy or Offline (see DisplayStatus)
	RegisteredAt time.Time
	LastSeen     *time.Time // latest heartbeat or event, nil if never seen

	ActiveTasks int // assigned or running right now
	DoneTasks   int
	FailedTasks int

	// The task it is working on now (the newest one, if several).
	CurrentJobID   string
	CurrentJobName string
	CurrentTask    *int // task index, starting at 0
}

// DisplayStatus works out what to show from the stored status and how many
// tasks the worker holds. A worker marked offline is offline even if it
// still holds tasks: those are waiting to be put back in the queue.
func DisplayStatus(stored string, activeTasks int) string {
	switch {
	case stored == Offline:
		return Offline
	case activeTasks > 0:
		return Busy
	}
	return Online
}

// List returns every registered worker: busy first, then online, then
// offline, and by name within each group.
func List(ctx context.Context, db *sql.DB) ([]Worker, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT w.id::text, w.name, w.status, w.registered_at,
		       GREATEST(w.last_heartbeat,
		                (SELECT MAX(e.created_at) FROM events e WHERE e.worker_id = w.id)),
		       COUNT(t.id) FILTER (WHERE t.status IN ('assigned', 'running')),
		       COUNT(t.id) FILTER (WHERE t.status = 'done'),
		       COUNT(t.id) FILTER (WHERE t.status = 'failed'),
		       COALESCE(cur.job_id, ''), COALESCE(cur.job_name, ''), cur.task_index
		FROM workers w
		LEFT JOIN tasks t ON t.worker_id = w.id
		LEFT JOIN LATERAL (
			SELECT j.id::text AS job_id, j.name AS job_name, ct.task_index
			FROM tasks ct JOIN jobs j ON j.id = ct.job_id
			WHERE ct.worker_id = w.id AND ct.status IN ('assigned', 'running')
			ORDER BY ct.assigned_at DESC NULLS LAST
			LIMIT 1
		) cur ON true
		GROUP BY w.id, w.name, w.status, w.registered_at, w.last_heartbeat,
		         cur.job_id, cur.job_name, cur.task_index
		ORDER BY w.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []Worker{}
	for rows.Next() {
		var (
			w      Worker
			stored string
			seen   sql.NullTime
			index  sql.NullInt64
		)
		if err := rows.Scan(&w.ID, &w.Name, &stored, &w.RegisteredAt, &seen,
			&w.ActiveTasks, &w.DoneTasks, &w.FailedTasks,
			&w.CurrentJobID, &w.CurrentJobName, &index); err != nil {
			return nil, err
		}
		if seen.Valid {
			t := seen.Time
			w.LastSeen = &t
		}
		if index.Valid {
			i := int(index.Int64)
			w.CurrentTask = &i
		}
		w.Status = DisplayStatus(stored, w.ActiveTasks)
		list = append(list, w)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Busy, then online, then offline; the query already sorted by name and
	// the sort below keeps that order within a group.
	rank := map[string]int{Busy: 0, Online: 1, Offline: 2}
	sorted := make([]Worker, 0, len(list))
	for r := 0; r <= 2; r++ {
		for _, w := range list {
			if rank[w.Status] == r {
				sorted = append(sorted, w)
			}
		}
	}
	return sorted, nil
}

// Counts is how many workers are in each status.
type Counts struct {
	Total, Online, Busy, Offline int
}

// Count adds up the statuses of a list from List.
func Count(list []Worker) Counts {
	c := Counts{Total: len(list)}
	for _, w := range list {
		switch w.Status {
		case Online:
			c.Online++
		case Busy:
			c.Busy++
		case Offline:
			c.Offline++
		}
	}
	return c
}
