package main

import (
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"telos/internal/api"
	"telos/internal/coordinator"
	"telos/internal/db"
	"telos/internal/events"
	"telos/internal/job"
	"telos/internal/queue"
	"telos/internal/resultfile"
	"telos/internal/workerlist"
	"time"

	"github.com/joho/godotenv"
)

type PageData struct {
	Title    string
	Active   string // current tab (settings or monitoring)
	Path     string // current address
	Section  string // second part of the address, e.g. "dashboard" (highlights the sidebar item)
	Initials string // letters shown in the top-right avatar
	Data     any    // page-specific data
}

// ---------- User dashboard data ----------

type Job struct {
	ID        string
	Name      string
	Status    string
	Class     string // processing, completed or failed (badge colour)
	Submitted string
	Action    string
	ActionURL string
	Percent   int
}

type DashboardData struct {
	Total, Completed, Processing, Failed int
	Jobs                                 []Job
}

// ---------- Job details data (used by the user and admin pages) ----------

type JobStep struct {
	Num   int
	Label string
	Done  bool // finished steps are drawn in green
}

// JobLog is one row of the admin job page's Logs tab (from the events table).
type JobLog struct {
	Time    string
	Event   string // e.g. "Task completed"
	Class   string // pill colour: completed, failed, processing or queued
	Task    string // "Task 2", or "" for job events
	Worker  string
	Message string
}

// JobDetailsData is the admin job page (TEL-43), built from the database.
type JobDetailsData struct {
	ID          string
	ShortID     string
	Name        string
	Status      string
	StatusClass string // queued, running, completed, failed or cancelled
	Owner       string
	Type        string
	Priority    string
	Queue       string
	Workers     string
	Submitted   string
	Elapsed     string
	Steps       []JobStep
	Percent     int
	TasksDone   int
	TasksTotal  int
	TasksNote   string // "2 running, 1 waiting"
	Logs        []JobLog
	Tab         string // "logs" or "output"
	// Output tab
	Error       string        // failed jobs
	Counts      []resultfile.Count // text jobs
	RawResult   string        // any other result, as indented JSON
	HasResult   bool
	DownloadURL string // without the format, e.g. "/admin/jobs/result?download=1&id=..."
}

// ---------- User submit job data ----------

type SubmitJobData struct {
	Step   int       // 1, 2 or 3
	Steps  []JobStep // the three step circles at the top
	Queues []string  // choices for the Queue dropdown
}

// ---------- User results data ----------

type ResultFile struct {
	Name string
}

type SummaryRow struct {
	Label string
	Value string
}

type JobResultsData struct {
	ID          string
	Name        string
	Completed   string
	Status      string
	StatusClass string
	Files       []ResultFile
	Summary     []SummaryRow
}

// ---------- Admin dashboard data ----------

type AdminStat struct {
	Label      string
	Value      string
	Trend      string
	TrendClass string // good (green) or bad (red)
	Class      string // card colour: "", completed, processing or failed
}

type RecentJob struct {
	ID          string // full UUID, used in the link
	ShortID     string // first 8 characters, shown on screen
	Name        string
	Status      string // e.g. "Running"
	StatusClass string // e.g. "running" (picks the badge colour)
}

type AdminDashboardData struct {
	Stats []AdminStat
	Jobs  []RecentJob
}

// ---------- Admin jobs list data ----------

// AdminJobRow is one row of the real admin Jobs List.
type AdminJobRow struct {
	ID            string // full UUID (shown when you hover)
	ShortID       string // first 8 characters, shown on screen
	Name          string
	Queue         string
	Priority      string // e.g. "High"
	PriorityClass string // high, normal or low (pill colour)
	Status        string // e.g. "Running"
	StatusClass   string // queued, running, completed, failed or cancelled
	Worker        string
	Duration      string
	Submitted     string
}

type AdminJobsData struct {
	Total    int
	Jobs     []AdminJobRow
	Query    string // text typed in the filter box
	Status   string // selected status ("" means all)
	Queue    string // selected queue ("" means all)
	Filtered bool   // true when any filter is active
}

// ---------- Admin workers data ----------

type SimpleStat struct {
	Label string
	Value string
}

// WorkerRow is one registered worker on the admin Workers page (TEL-44).
type WorkerRow struct {
	Name        string
	Status      string // Online, Busy or Offline
	StatusClass string // online, busy or offline (pill colour)
	Job         string // "report (1ff36e00) · Task 2", or "" when idle
	JobURL      string // admin job page of the current task
	Done        int
	Failed      int
	LastSeen    string // "2 min ago", or "—"
	LastSeenAt  string // exact time, shown on hover
	Registered  string
	LogURL      string // the worker's Logs page
}

type AdminWorkersData struct {
	Stats   []AdminStat
	Workers []WorkerRow
}

// ---------- Admin queues data ----------

type Queue struct {
	Name          string
	Priority      string
	PriorityClass string // high, normal or low
	Pending       int
	Workers       int
	Scheduling    string
}

type AdminQueuesData struct {
	Queues []Queue
}

// ---------- Admin monitoring: system overview data ----------

type Metric struct {
	Label  string
	Value  string
	Color  string // line colour
	Points string // ready-made SVG points for the line
}

type AdminMonitoringData struct {
	Metrics []Metric
}

// ---------- Admin monitoring: resource usage data ----------

type ResourceCard struct {
	Label   string
	Value   string
	Percent int    // drives the bar length
	Caption string // small text under the bar
}

type ResourceWorker struct {
	Name        string
	Status      string
	StatusClass string // online, busy or offline
	CPU         int
	Memory      int
	Disk        int
	Network     string
}

type AdminResourcesData struct {
	Cards   []ResourceCard
	Workers []ResourceWorker
}

// ---------- Admin monitoring: job performance data ----------

type PerfCard struct {
	Label      string
	Value      string
	Trend      string
	TrendClass string // good (green) or bad (red)
}

type HourBar struct {
	Hour    string
	Value   int
	Height  int  // bar height in pixels
	Current bool // the latest hour is drawn in a lighter colour
}

type QueueDuration struct {
	Name     string
	Duration string
	Percent  int // drives the bar length
}

type AdminPerformanceData struct {
	Cards  []PerfCard
	Hours  []HourBar
	Queues []QueueDuration
}

// ---------- Admin logs data ----------

type LogEntry struct {
	Time       string
	Level      string // INFO, WARN or ERROR
	LevelClass string // info, warn or error (pill colour)
	Message    string
}

type AdminLogsData struct {
	Logs     []LogEntry
	Level    string // selected level ("" means all)
	Query    string // text typed in the search box
	Filtered bool   // true when any filter is active
}

// ---------- Worker dashboard data ----------

type WorkerDashboardData struct {
	Status      string
	StatusClass string // online, busy or offline (pill colour)
	Stats       []SimpleStat
	TaskID      string
	TaskName    string
	Percent     int
	Started     string
	Duration    string
	TaskStatus  string
}

// ---------- Worker assigned tasks data ----------

type Task struct {
	ID          string
	Name        string
	Queue       string
	Status      string
	StatusClass string // processing, completed or failed (pill colour)
	Started     string
}

type WorkerTasksData struct {
	Tab   string // current, completed or failed
	Tasks []Task
}

// ---------- Worker resource usage data ----------

type UsageChart struct {
	Label  string
	Value  string
	Color  string // line colour
	Points string // ready-made SVG points for the line
}

type WorkerResourcesData struct {
	Range       string // 1h, 6h or 24h
	Charts      []UsageChart
	DiskValue   string
	DiskPercent int // drives the bar length
}

// ---------- Worker logs data ----------

// WorkerLogsData is the worker Logs page: one worker's event timeline (TEL-43).
type WorkerLogsData struct {
	Level   string   // selected level ("" means all)
	Worker  string   // whose log is shown
	Workers []string // registered workers, for the picker
	Logs    []WorkerLogRow
}

// WorkerLogRow is one event in a worker's log.
type WorkerLogRow struct {
	Time       string
	Level      string // INFO, WARN or ERROR
	LevelClass string // info, warn or error (pill colour)
	Event      string // e.g. "Task done"
	Job        string // "report (1ff36e00)", or "" for events not about a job
	Task       string // "Task 2", or ""
	Message    string
}

// sparkline turns a list of readings into SVG points (400 wide, 100 high).
// lo and hi are the lowest and highest value the chart should show.
func sparkline(values []int, lo, hi int) string {
	var b strings.Builder
	step := 400.0 / float64(len(values)-1)
	for i, v := range values {
		x := float64(i) * step
		y := 92 - float64(v-lo)/float64(hi-lo)*84
		if i > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%.1f,%.1f", x, y)
	}
	return b.String()
}

var initials = map[string]string{"admin": "AD", "user": "DU", "worker": "W3"}

// render builds base.html + the role's sidebar + one page template
func render(w http.ResponseWriter, r *http.Request, role, file string, p PageData) {
	tmpl, err := template.ParseFiles(
		"templates/base.html",
		"templates/sidebars/"+role+".html",
		"templates/partials/logo.html",
		"templates/partials/settings-tabs.html",
		"templates/partials/monitoring-tabs.html",
		"templates/"+file,
	)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	p.Path = r.URL.Path
	if parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/"); len(parts) >= 2 {
		p.Section = parts[1]
	}
	p.Initials = initials[role]
	if err := tmpl.ExecuteTemplate(w, "base.html", p); err != nil {
		log.Println(err)
	}
}

func page(title, role, file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		render(w, r, role, file, PageData{Title: title})
	}
}

func settingsPage(title, tab, file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		render(w, r, "admin", file, PageData{Title: title, Active: tab})
	}
}

// loginPage renders a standalone page (no base layout, no sidebar)
func loginPage(file string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tmpl, err := template.ParseFiles("templates/" + file)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := tmpl.Execute(w, nil); err != nil {
			log.Println(err)
		}
	}
}

// authPage renders the user sign-in or sign-up page (standalone, no sidebar)
func authPage(signup bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tmpl, err := template.ParseFiles("templates/user/login.html")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if err := tmpl.Execute(w, struct{ Signup bool }{signup}); err != nil {
			log.Println(err)
		}
	}
}

// ======================= User pages =======================

func userDashboard(w http.ResponseWriter, r *http.Request) {
	render(w, r, "user", "user/dashboard.html", PageData{Title: "Dashboard"})
}

func userJobDetails(w http.ResponseWriter, r *http.Request) {
	render(w, r, "user", "user/job-details.html", PageData{Title: "Job Details"})
}

// userSubmitJob shows the 3-step form: /user/submit-job?step=1 (or 2, 3)
func userSubmitJob(w http.ResponseWriter, r *http.Request) {
	step := 1
	switch r.URL.Query().Get("step") {
	case "2":
		step = 2
	case "3":
		step = 3
	}

	labels := []string{"Basic Info", "Input", "Review"}
	steps := make([]JobStep, len(labels))
	for i, l := range labels {
		steps[i] = JobStep{Num: i + 1, Label: l, Done: i+1 <= step}
	}

	data := SubmitJobData{
		Step:   step,
		Steps:  steps,
		Queues: []string{"image-processing", "data-analysis", "video-encoding", "email-sending", "default"},
	}
	render(w, r, "user", "user/submit-job.html", PageData{Title: "Submit New Job", Data: data})
}

func userResults(w http.ResponseWriter, r *http.Request) {
	render(w, r, "user", "user/results.html", PageData{Title: "Job Results"})
}

// ======================= Admin pages =======================

// adminDashboard shows real job counts and the latest jobs from the
// database, across all users. With an empty database every count is 0.
func adminDashboard(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		overview, err := job.AdminOverview(r.Context(), database, 10)
		if err != nil {
			log.Printf("admin dashboard: %v", err)
			http.Error(w, "Could not load the dashboard", http.StatusInternalServerError)
			return
		}

		count := func(status string) string { return strconv.Itoa(overview.ByStatus[status]) }
		data := AdminDashboardData{
			Stats: []AdminStat{
				{Label: "Total Jobs", Value: strconv.Itoa(overview.Total)},
				{Label: "Queued", Value: count("queued"), Class: "queued"},
				{Label: "Running", Value: count("running"), Class: "processing"},
				{Label: "Completed", Value: count("completed"), Class: "completed"},
				{Label: "Failed", Value: count("failed"), Class: "failed"},
			},
		}
		for _, j := range overview.Recent {
			name := j.Name
			if name == "" {
				name = "Unnamed job"
			}
			data.Jobs = append(data.Jobs, RecentJob{
				ID:          j.ID,
				ShortID:     j.ID[:8],
				Name:        name,
				Status:      strings.ToUpper(j.Status[:1]) + j.Status[1:],
				StatusClass: j.Status,
			})
		}
		render(w, r, "admin", "admin/dashboard.html", PageData{Title: "Dashboard", Data: data})
	}
}

// adminJobs shows every user's jobs from the database, newest first, with
// the filters from the address (?q=...&status=...&queue=...).
func adminJobs(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		filter := job.AdminFilter{
			Search: strings.TrimSpace(r.URL.Query().Get("q")),
			Status: r.URL.Query().Get("status"),
			Queue:  r.URL.Query().Get("queue"),
			Limit:  100,
		}
		rows, total, err := job.AdminList(r.Context(), database, filter)
		if err != nil {
			log.Printf("admin jobs: %v", err)
			http.Error(w, "Could not load jobs", http.StatusInternalServerError)
			return
		}

		data := AdminJobsData{
			Total:    total,
			Query:    filter.Search,
			Status:   filter.Status,
			Queue:    filter.Queue,
			Filtered: filter.Search != "" || filter.Status != "" || filter.Queue != "",
		}
		now := time.Now()
		for _, j := range rows {
			worker := j.Worker
			if worker == "" {
				worker = "—"
			}
			data.Jobs = append(data.Jobs, AdminJobRow{
				ID:            j.ID,
				ShortID:       j.ID[:8],
				Name:          j.Name,
				Queue:         j.Queue,
				Priority:      capitalise(j.Priority),
				PriorityClass: j.Priority,
				Status:        capitalise(j.Status),
				StatusClass:   j.Status,
				Worker:        worker,
				Duration:      jobDuration(j.StartedAt, j.CompletedAt, now),
				Submitted:     timeAgo(j.CreatedAt, now),
			})
		}
		render(w, r, "admin", "admin/jobs.html", PageData{Title: "Jobs List", Data: data})
	}
}

// capitalise turns "running" into "Running".
func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// jobDuration is how long a job has been running ("1m 05s"), or how long it
// took once finished. "—" if it has not started yet.
func jobDuration(started, completed *time.Time, now time.Time) string {
	if started == nil {
		return "—"
	}
	end := now
	if completed != nil {
		end = *completed
	}
	d := end.Sub(*started).Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}

// timeAgo turns a time into "just now", "5 min ago", "3 h ago" or a date.
func timeAgo(t, now time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return t.Format("2 Jan 2006")
	}
}

// adminJobDetails shows any user's job from the database (TEL-43):
// /admin/jobs/details?id=<job id>&tab=logs|output
//
//	Logs   - the job's event timeline (submitted, tasks assigned/done, ...)
//	Output - the result with a Download Result button, or why there is none
func adminJobDetails(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		d, err := job.AdminGet(r.Context(), database, id)
		if err != nil {
			status := api.JobErrorStatus(err)
			if status == http.StatusInternalServerError {
				log.Printf("admin job details: %v", err)
			}
			http.Error(w, http.StatusText(status), status)
			return
		}
		list, err := events.ForJob(r.Context(), database, d.ID)
		if err != nil {
			log.Printf("admin job events: %v", err)
			http.Error(w, "Could not load the job's events", http.StatusInternalServerError)
			return
		}

		tab := r.URL.Query().Get("tab")
		if tab != "output" {
			tab = "logs"
		}
		render(w, r, "admin", "admin/job-details.html",
			PageData{Title: "Job Details", Data: buildJobDetails(d, list, tab, time.Now())})
	}
}

// buildJobDetails turns a job and its events into what the admin job page
// shows. It does no database work, so it can be tested on its own.
func buildJobDetails(d job.AdminDetail, list []events.Entry, tab string, now time.Time) JobDetailsData {
	p := d.Progress
	data := JobDetailsData{
		ID:          d.ID,
		ShortID:     d.ID[:8],
		Name:        d.Name,
		Status:      capitalise(d.Status),
		StatusClass: d.Status,
		Owner:       d.Owner,
		Type:        d.Type,
		Priority:    capitalise(d.Priority),
		Queue:       d.Queue,
		Workers:     d.Workers,
		Submitted:   d.CreatedAt.Format("2 Jan 2006, 15:04:05"),
		Elapsed:     jobDuration(d.StartedAt, d.CompletedAt, now),
		Percent:     int(p.Percent + 0.5),
		TasksDone:   p.Done,
		TasksTotal:  p.Total,
		Tab:         tab,
		Error:       d.Error,
		DownloadURL: "/admin/jobs/result?download=1&id=" + d.ID,
	}
	if data.Workers == "" {
		data.Workers = "—"
	}
	if d.Status == "completed" && p.Total == 0 {
		data.Percent = 100 // finished without being split
	}

	var notes []string
	for _, n := range []struct {
		count int
		text  string
	}{{p.Running, "running"}, {p.Assigned, "assigned"}, {p.Pending, "waiting"}, {p.Failed, "failed"}} {
		if n.count > 0 {
			notes = append(notes, fmt.Sprintf("%d %s", n.count, n.text))
		}
	}
	data.TasksNote = strings.Join(notes, ", ")

	finished := d.Status == "completed" || d.Status == "failed" || d.Status == "cancelled"
	data.Steps = []JobStep{
		{Num: 1, Label: "Submitted", Done: true},
		{Num: 2, Label: "Started", Done: d.StartedAt != nil},
		{Num: 3, Label: "Finished", Done: finished},
	}

	for _, e := range list {
		row := JobLog{
			Time:    e.CreatedAt.Format("15:04:05"),
			Event:   e.Label,
			Class:   eventClass(e.Type),
			Worker:  e.Worker,
			Message: e.Message,
		}
		if e.Task != nil {
			row.Task = fmt.Sprintf("Task %d", *e.Task+1) // task_index starts at 0
		}
		data.Logs = append(data.Logs, row)
	}

	if d.Status == "completed" && len(d.Result) > 0 {
		data.HasResult = true
		if counts, ok := resultfile.Counts(d.Result); ok {
			data.Counts = counts
		} else {
			data.RawResult = resultfile.Pretty(d.Result)
		}
	}
	return data
}

// eventClass picks the pill colour for an event type.
func eventClass(typ string) string {
	switch typ {
	case events.JobCompleted, events.TaskCompleted:
		return "completed"
	case events.JobFailed, events.TaskFailed:
		return "failed"
	case events.JobStarted, events.TaskStarted:
		return "processing"
	}
	return "queued" // submitted, assigned, retry, ...
}

// adminJobResult downloads any user's result, in the same formats as the
// user API: /admin/jobs/result?id=<job id>&format=pdf|docx|txt|json
func adminJobResult(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, err := job.AdminGet(r.Context(), database, r.URL.Query().Get("id"))
		if err != nil {
			status := api.JobErrorStatus(err)
			if status == http.StatusInternalServerError {
				log.Printf("admin job result: %v", err)
			}
			http.Error(w, http.StatusText(status), status)
			return
		}
		api.SendResult(w, r, d.Detail)
	}
}

// adminWorkers lists the registered workers from the database (TEL-44).
func adminWorkers(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := workerlist.List(r.Context(), database)
		if err != nil {
			log.Printf("admin workers: %v", err)
			http.Error(w, "Could not load workers", http.StatusInternalServerError)
			return
		}
		render(w, r, "admin", "admin/workers.html",
			PageData{Title: "Workers", Data: buildWorkersData(list, time.Now())})
	}
}

// buildWorkersData turns the worker list into the page's stats and rows.
func buildWorkersData(list []workerlist.Worker, now time.Time) AdminWorkersData {
	c := workerlist.Count(list)
	data := AdminWorkersData{
		Stats: []AdminStat{
			{Label: "Registered", Value: strconv.Itoa(c.Total)},
			{Label: "Online", Value: strconv.Itoa(c.Online), Class: "completed"},
			{Label: "Busy", Value: strconv.Itoa(c.Busy), Class: "processing"},
			{Label: "Offline", Value: strconv.Itoa(c.Offline), Class: "failed"},
		},
	}
	for _, wk := range list {
		row := WorkerRow{
			Name:        wk.Name,
			Status:      capitalise(wk.Status),
			StatusClass: wk.Status,
			Done:        wk.DoneTasks,
			Failed:      wk.FailedTasks,
			LastSeen:    "—",
			Registered:  wk.RegisteredAt.Format("2 Jan 2006, 15:04"),
			LogURL:      "/worker/logs?worker=" + url.QueryEscape(wk.Name),
		}
		if wk.LastSeen != nil {
			row.LastSeen = timeAgo(*wk.LastSeen, now)
			row.LastSeenAt = wk.LastSeen.Format("2 Jan 2006, 15:04:05")
		}
		if wk.CurrentJobID != "" {
			name := wk.CurrentJobName
			if name == "" {
				name = "Job"
			}
			row.Job = fmt.Sprintf("%s (%s)", name, wk.CurrentJobID[:8])
			if wk.CurrentTask != nil {
				row.Job += fmt.Sprintf(" · Task %d", *wk.CurrentTask+1) // task_index starts at 0
			}
			row.JobURL = "/admin/jobs/details?id=" + wk.CurrentJobID
		}
		data.Workers = append(data.Workers, row)
	}
	return data
}

// adminQueues shows sample data for now; the database will replace it later
func adminQueues(w http.ResponseWriter, r *http.Request) {
	data := AdminQueuesData{
		Queues: []Queue{
			{"image-processing", "High", "high", 12, 3, "Round Robin"},
			{"data-analysis", "High", "high", 8, 2, "Round Robin"},
			{"video-encoding", "Normal", "normal", 6, 2, "Round Robin"},
			{"email-sending", "Normal", "normal", 4, 1, "Round Robin"},
			{"default", "Low", "low", 2, 1, "Round Robin"},
		},
	}
	render(w, r, "admin", "admin/queues.html", PageData{Title: "Queues", Data: data})
}

// adminMonitoring shows sample readings for now; real metrics will replace them later
func adminMonitoring(w http.ResponseWriter, r *http.Request) {
	data := AdminMonitoringData{
		Metrics: []Metric{
			{"CPU Usage", "42%", "#0d9488", sparkline([]int{20, 26, 16, 34, 30, 42, 32, 46, 38, 52, 46}, 0, 60)},
			{"Memory Usage", "68%", "#5fe0a0", sparkline([]int{30, 34, 36, 40, 38, 45, 43, 48, 46, 52, 54}, 0, 70)},
			{"Network I/O", "12 MB/s", "#134e4a", sparkline([]int{10, 40, 25, 50, 22, 34, 18, 46, 30, 38, 26}, 0, 55)},
			{"Disk Usage", "55%", "#0d9488", sparkline([]int{50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60}, 0, 100)},
		},
	}
	render(w, r, "admin", "admin/monitoring/overview.html", PageData{Title: "Monitoring", Active: "overview", Data: data})
}

// adminResources shows sample data for now; the database will replace it later
func adminResources(w http.ResponseWriter, r *http.Request) {
	data := AdminResourcesData{
		Cards: []ResourceCard{
			{"CPU Usage", "42%", 42, "Cluster average"},
			{"Memory Usage", "68%", 68, "Cluster average"},
			{"Disk Usage", "55%", 55, "Cluster average"},
			{"Network I/O", "12 MB/s", 12, "of 100 MB/s capacity"},
		},
		Workers: []ResourceWorker{
			{"worker-1", "Online", "online", 38, 45, 30, "1.5 MB/s"},
			{"worker-2", "Online", "online", 26, 22, 28, "1.0 MB/s"},
			{"worker-3", "Busy", "busy", 72, 61, 62, "3.2 MB/s"},
			{"worker-4", "Online", "online", 33, 40, 35, "1.3 MB/s"},
			{"worker-5", "Busy", "busy", 81, 68, 58, "3.8 MB/s"},
			{"worker-6", "Offline", "offline", 0, 0, 0, "—"},
			{"worker-7", "Online", "online", 29, 35, 33, "1.2 MB/s"},
		},
	}
	render(w, r, "admin", "admin/monitoring/resources.html", PageData{Title: "Monitoring", Active: "resources", Data: data})
}

// adminPerformance shows sample data for now; the database will replace it later
func adminPerformance(w http.ResponseWriter, r *http.Request) {
	hours := []string{"08", "09", "10", "11", "12", "13", "14", "15", "16", "17", "18", "19"}
	counts := []int{38, 45, 52, 41, 36, 48, 55, 47, 40, 44, 51, 42}

	bars := make([]HourBar, len(hours))
	for i := range hours {
		bars[i] = HourBar{
			Hour:    hours[i],
			Value:   counts[i],
			Height:  counts[i] * 150 / 55, // the tallest bar (55) is 150px high
			Current: i == len(hours)-1,
		}
	}

	data := AdminPerformanceData{
		Cards: []PerfCard{
			{"Avg. job duration", "3m 12s", "▼ 6% vs last week", "good"},
			{"Success rate", "93.1%", "▲ 1.2% vs last week", "good"},
			{"Avg. queue wait", "18s", "▼ 4s vs last week", "good"},
			{"Throughput", "42 jobs/hour", "▲ 8% vs last week", "good"},
		},
		Hours: bars,
		Queues: []QueueDuration{
			{"image-processing", "3m 24s", 41},
			{"data-analysis", "2m 11s", 26},
			{"video-encoding", "5m 02s", 60},
			{"email-sending", "1m 12s", 14},
			{"default", "3m 37s", 43},
		},
	}
	render(w, r, "admin", "admin/monitoring/performance.html", PageData{Title: "Monitoring", Active: "performance", Data: data})
}

// sample log lines for now; real logs will replace this later
var allLogs = []LogEntry{
	{"2026-10-16 14:32", "INFO", "info", "Job #J-10431 completed successfully"},
	{"2026-10-16 14:28", "WARN", "warn", "Worker-5 high memory usage (71%)"},
	{"2026-10-16 14:25", "ERROR", "error", "Job #J-10428 failed: out of memory"},
	{"2026-10-16 14:20", "INFO", "info", "Worker-3 connected"},
	{"2026-10-16 14:15", "INFO", "info", "New job submitted: #J-10433"},
	{"2026-10-16 14:10", "INFO", "info", "Queue \"video-encoding\" scaled"},
}

// adminLogs shows the log list and applies the filters from the address,
// for example /admin/logs?level=ERROR&q=memory
func adminLogs(w http.ResponseWriter, r *http.Request) {
	level := r.URL.Query().Get("level")
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	var shown []LogEntry
	for _, l := range allLogs {
		if level != "" && l.Level != level {
			continue
		}
		if q != "" {
			text := strings.ToLower(l.Time + " " + l.Message)
			if !strings.Contains(text, strings.ToLower(q)) {
				continue
			}
		}
		shown = append(shown, l)
	}

	data := AdminLogsData{
		Logs:     shown,
		Level:    level,
		Query:    q,
		Filtered: level != "" || q != "",
	}
	render(w, r, "admin", "admin/logs.html", PageData{Title: "Logs", Data: data})
}

// ======================= Worker pages =======================

// workerDashboard shows sample data for now; real worker data will replace it later
func workerDashboard(w http.ResponseWriter, r *http.Request) {
	data := WorkerDashboardData{
		Status: "Online", StatusClass: "online",
		Stats: []SimpleStat{
			{"CPU", "8%"},
			{"Memory", "4%"},
			{"Disk", "6%"},
			{"Uptime", "12h 34m"},
		},
		TaskID: "#J-10432", TaskName: "Generate thumbnails",
		Percent:    70,
		Started:    "14:32",
		Duration:   "6m 12s",
		TaskStatus: "Processing",
	}
	render(w, r, "worker", "worker/dashboard.html", PageData{Title: "Worker Dashboard", Data: data})
}

// sample tasks for now; the scheduler will provide real ones later
var allTasks = []Task{
	{"#J-10432", "Generate thumbnails", "image-processing", "Processing", "processing", "14:32"},
	{"#J-10428", "Process image", "image-processing", "Completed", "completed", "13:45"},
	{"#J-10421", "Analyze dataset", "data-analysis", "Completed", "completed", "12:10"},
	{"#J-10415", "Encode video", "video-encoding", "Completed", "completed", "10:22"},
	{"#J-10403", "Send email", "email-sending", "Failed", "failed", "09:18"},
}

// workerTasks shows the worker's tasks: /worker/tasks?tab=current (or completed, failed)
func workerTasks(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if tab != "completed" && tab != "failed" {
		tab = "current"
	}

	var shown []Task
	for _, t := range allTasks {
		switch tab {
		case "completed":
			if t.Status != "Completed" {
				continue
			}
		case "failed":
			if t.Status != "Failed" {
				continue
			}
		}
		shown = append(shown, t)
	}

	render(w, r, "worker", "worker/tasks.html",
		PageData{Title: "Assigned Tasks", Data: WorkerTasksData{Tab: tab, Tasks: shown}})
}

// workerResources shows sample readings for now; the worker node will report real ones later.
// The time range comes from the address: /worker/resources?range=6h
func workerResources(w http.ResponseWriter, r *http.Request) {
	rng := r.URL.Query().Get("range")
	if rng != "6h" && rng != "24h" {
		rng = "1h"
	}

	cpu := map[string][]int{
		"1h":  {20, 28, 18, 34, 26, 40, 30, 44, 36, 48, 38, 46},
		"6h":  {30, 34, 28, 40, 36, 32, 44, 38, 30, 36, 42, 34},
		"24h": {18, 24, 30, 26, 38, 44, 40, 34, 28, 32, 36, 32},
	}
	mem := map[string][]int{
		"1h":  {36, 37, 38, 39, 38, 40, 39, 41, 40, 42, 41, 42},
		"6h":  {34, 36, 35, 38, 37, 39, 38, 40, 41, 40, 42, 43},
		"24h": {32, 34, 36, 35, 38, 40, 39, 41, 40, 42, 44, 45},
	}

	data := WorkerResourcesData{
		Range: rng,
		Charts: []UsageChart{
			{"CPU Usage", "32%", "#0d9488", sparkline(cpu[rng], 0, 60)},
			{"Memory Usage", "45%", "#5fe0a0", sparkline(mem[rng], 30, 50)},
		},
		DiskValue:   "62%",
		DiskPercent: 62,
	}
	render(w, r, "worker", "worker/resources.html", PageData{Title: "Resource Usage", Data: data})
}

// workerLogs shows one worker's event timeline from the database (TEL-43):
// /worker/logs?worker=<name>&level=INFO (or WARN, ERROR)
//
// There is no worker sign-in yet, so the worker is picked from a list; by
// default the one that did something most recently.
func workerLogs(database *sql.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		names, err := events.WorkerNames(r.Context(), database)
		if err != nil {
			log.Printf("worker logs: %v", err)
			http.Error(w, "Could not load workers", http.StatusInternalServerError)
			return
		}
		data := WorkerLogsData{Level: r.URL.Query().Get("level"), Workers: names}
		data.Worker = r.URL.Query().Get("worker")
		if data.Worker == "" && len(names) > 0 {
			data.Worker = names[0]
		}

		if data.Worker != "" {
			list, err := events.ForWorker(r.Context(), database, data.Worker, 500)
			if err != nil {
				log.Printf("worker logs: %v", err)
				http.Error(w, "Could not load the worker's events", http.StatusInternalServerError)
				return
			}
			data.Logs = workerLogRows(list, data.Level)
		}
		render(w, r, "worker", "worker/logs.html", PageData{Title: "Logs", Data: data})
	}
}

// workerLogRows turns a worker's events into log rows, keeping only the
// chosen level ("" keeps all).
func workerLogRows(list []events.WorkerEntry, level string) []WorkerLogRow {
	var rows []WorkerLogRow
	for _, e := range list {
		lvl := events.Level(e.Type)
		if level != "" && lvl != level {
			continue
		}
		row := WorkerLogRow{
			Time:       e.CreatedAt.Format("2 Jan 15:04:05"),
			Level:      lvl,
			LevelClass: strings.ToLower(lvl),
			Event:      e.Label,
			Message:    e.Message,
		}
		if e.JobID != "" {
			name := e.JobName
			if name == "" {
				name = "Job"
			}
			row.Job = fmt.Sprintf("%s (%s)", name, e.JobID[:8])
		}
		if e.Task != nil {
			row.Task = fmt.Sprintf("Task %d", *e.Task+1) // task_index starts at 0
		}
		rows = append(rows, row)
	}
	return rows
}

// ======================= Routes =======================

func main() {
	// 1. Load environment variables from .env
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found; falling back to system environment variables")
	}

	// 2. Connect to PostgreSQL
	database, err := db.Connect()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer database.Close()

	// 3. Create tables if they don't exist yet
	if err := db.Migrate(database); err != nil {
		log.Fatalf("Failed to apply database schema: %v", err)
	}

	// API routes
	var developmentUserID string
	if db.DevelopmentIdentityEnabled(os.Getenv("TELOS_ENV")) {
		developmentUserID, err = db.SeedDevelopmentUser(
			context.Background(),
			database,
			os.Getenv("TELOS_DEV_USER_EMAIL"),
			os.Getenv("TELOS_DEV_USER_NAME"),
			os.Getenv("TELOS_DEV_USER_PASSWORD"),
		)
		if err != nil {
			log.Fatalf("Failed to seed development user: %v", err)
		}
		log.Println("Development identity enabled")
	} else {
		log.Println("Development identity disabled; production requires real authentication")
	}

	jobsHandler := &api.JobsHandler{
		DB: database, DevelopmentUserID: developmentUserID,
	}
	http.HandleFunc("POST /api/jobs", jobsHandler.Submit)
	http.HandleFunc("GET /api/jobs", jobsHandler.List)
	http.HandleFunc("GET /api/jobs/{id}", jobsHandler.Get)
	http.HandleFunc("PATCH /api/jobs/{id}", jobsHandler.Rename)      // TEL-82
	http.HandleFunc("GET /api/jobs/{id}/result", jobsHandler.Result) // TEL-41
	http.HandleFunc("GET /api/jobs/{id}/events", jobsHandler.Events) // TEL-41

	// Worker API (TEL-80): workers register, take tasks and send results.
	workQueue := queue.New(database)
	workerHandler := &api.WorkerHandler{DB: database, Queue: workQueue}
	http.HandleFunc("POST /api/workers/register", workerHandler.RegisterWorker)
	http.HandleFunc("POST /api/worker/tasks/claim", workerHandler.Claim)
	http.HandleFunc("POST /api/worker/tasks/{id}/start", workerHandler.Start)
	http.HandleFunc("POST /api/worker/tasks/{id}/complete", workerHandler.Complete)
	http.HandleFunc("POST /api/worker/tasks/{id}/fail", workerHandler.Fail)

	// Coordinator (TEL-80): turns queued jobs into tasks and completes jobs
	// whose tasks are done. Runs in the background for as long as the server.
	go coordinator.New(database).Run(context.Background(), time.Second)

	// Public pages (standalone, no sidebar)
	http.HandleFunc("/{$}", loginPage("home.html"))
	http.HandleFunc("/choose-role", loginPage("choose-role.html"))
	http.Handle("/login", http.RedirectHandler("/choose-role", http.StatusFound))

	// Admin login
	http.HandleFunc("GET /admin/login", loginPage("admin/login.html"))
	// Temporary: real authentication comes later. For now, Sign In just opens the dashboard.
	http.Handle("POST /admin/login", http.RedirectHandler("/admin/dashboard", http.StatusSeeOther))

	// Admin
	http.Handle("/admin/{$}", http.RedirectHandler("/admin/dashboard", http.StatusFound))
	http.HandleFunc("/admin/dashboard", adminDashboard(database))
	http.HandleFunc("/admin/jobs", adminJobs(database))
	http.HandleFunc("/admin/jobs/details", adminJobDetails(database))
	http.HandleFunc("/admin/jobs/result", adminJobResult(database)) // TEL-43
	http.HandleFunc("/admin/workers", adminWorkers(database))
	http.HandleFunc("/admin/queues", adminQueues)
	http.HandleFunc("/admin/logs", adminLogs)

	// Admin monitoring (with tabs)
	http.Handle("/admin/monitoring", http.RedirectHandler("/admin/monitoring/overview", http.StatusFound))
	http.HandleFunc("/admin/monitoring/overview", adminMonitoring)
	http.HandleFunc("/admin/monitoring/resources", adminResources)
	http.HandleFunc("/admin/monitoring/performance", adminPerformance)

	// Admin settings (with tabs)
	http.Handle("/admin/settings", http.RedirectHandler("/admin/settings/general", http.StatusFound))
	http.HandleFunc("/admin/settings/general", settingsPage("System Settings", "general", "admin/settings/general.html"))
	http.HandleFunc("/admin/settings/workers", settingsPage("System Settings", "workers", "admin/settings/workers.html"))
	http.HandleFunc("/admin/settings/queues", settingsPage("System Settings", "queues", "admin/settings/queues.html"))
	http.HandleFunc("/admin/settings/security", settingsPage("System Settings", "security", "admin/settings/security.html"))
	http.HandleFunc("/admin/settings/notifications", settingsPage("System Settings", "notifications", "admin/settings/notifications.html"))

	// User
	http.HandleFunc("GET /user/login", authPage(false))
	http.HandleFunc("GET /user/signup", authPage(true))
	// Temporary: real authentication comes later. For now, both buttons just open the dashboard.
	http.Handle("POST /user/login", http.RedirectHandler("/user/dashboard", http.StatusSeeOther))
	http.Handle("POST /user/signup", http.RedirectHandler("/user/dashboard", http.StatusSeeOther))
	http.Handle("/user/{$}", http.RedirectHandler("/user/dashboard", http.StatusFound))
	http.HandleFunc("/user/dashboard", userDashboard)
	http.HandleFunc("/user/submit-job", userSubmitJob)
	http.HandleFunc("/user/job-details", userJobDetails)
	http.HandleFunc("/user/results", userResults)
	http.HandleFunc("/user/my-jobs", page("My Jobs", "user", "user/my-jobs.html"))

	// Worker
	http.HandleFunc("GET /worker/login", loginPage("worker/login.html"))
	// Temporary: real authentication comes later. For now, Sign In just opens the dashboard.
	http.Handle("POST /worker/login", http.RedirectHandler("/worker/dashboard", http.StatusSeeOther))
	http.Handle("/worker/{$}", http.RedirectHandler("/worker/dashboard", http.StatusFound))
	http.HandleFunc("/worker/dashboard", workerDashboard)
	http.HandleFunc("/worker/tasks", workerTasks)
	http.HandleFunc("/worker/resources", workerResources)
	http.HandleFunc("/worker/logs", workerLogs(database))

	// CSS and images
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Server running on http://localhost:%s\n", port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
