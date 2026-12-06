// Job Details page: shows one job and how far it has got.
//
// /user/job-details?id=<job id>  shows that job.
// /user/job-details              shows your newest job.
document.addEventListener("DOMContentLoaded", () => {
  const message = document.getElementById("job-message");
  const content = document.getElementById("job-content");
  let jobID = null; // remembered, so refreshing keeps showing the same job

  function show(id, text) {
    document.getElementById(id).textContent = text;
  }

  function capitalise(text) {
    return text ? text.charAt(0).toUpperCase() + text.slice(1) : "";
  }

  // count(1, "line") -> "1 line", count(3, "line") -> "3 lines"
  function count(n, word) {
    return `${n} ${word}${n === 1 ? "" : "s"}`;
  }

  function formatDate(value) {
    if (!value) return "—";
    const date = new Date(value);
    return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
  }

  function showMessage(text) {
    content.hidden = true;
    message.textContent = text;
  }

  async function getJSON(url) {
    const response = await fetch(url);
    const data = await response.json();
    if (!response.ok) throw new Error(data.error || "Unable to load the job.");
    return data;
  }

  // Which job? The one in the address, or else the newest one.
  async function findJobID() {
    const id = new URLSearchParams(window.location.search).get("id");
    if (id) return id;
    const jobs = await getJSON("/api/jobs"); // newest first
    return jobs.length > 0 ? jobs[0].id : null;
  }

  // Mark a step green (done) or grey (not yet).
  function setStep(id, done) {
    document.getElementById(id).classList.toggle("done", done);
  }

  // TEL-42: the progress bar. job.progress comes from the server (TEL-40)
  // and is counted from the job's tasks every time we ask, so it is never stale.
  function renderProgress(job) {
    const p = job.progress || { total: 0, done: 0, running: 0, assigned: 0, pending: 0, failed: 0, percent: 0 };

    let percent = Math.round(p.percent || 0);
    let label;
    if (p.total > 0) {
      label = `${p.done} of ${count(p.total, "task")} done`;
    } else if (job.status === "completed") {
      percent = 100; // finished without being split
      label = "Done";
    } else if (job.status === "queued") {
      label = "Waiting to be split into tasks";
    } else {
      label = "No tasks yet";
    }

    show("job-progress-label", label);
    show("job-progress-percent", `${percent}%`);

    const bar = document.getElementById("job-progress-bar");
    bar.setAttribute("aria-valuenow", String(percent));
    bar.setAttribute("aria-valuetext", `${percent}%, ${label}`);
    bar.classList.toggle("failed", job.status === "failed");
    document.getElementById("job-progress-fill").style.width = `${percent}%`;

    // "2 running, 1 waiting, 1 failed": only the parts that are not zero.
    const parts = [];
    if (p.running) parts.push(`${p.running} running`);
    if (p.assigned) parts.push(`${p.assigned} assigned to a worker`);
    if (p.pending) parts.push(`${p.pending} waiting`);
    if (p.failed) parts.push(`${p.failed} failed`);
    show("job-progress-tasks", parts.join(", "));
  }

  function render(job) {
    // Badge colour: these classes exist in app.css.
    const pillClass = { queued: "queued", running: "processing", completed: "completed" }[job.status] || "failed";
    const badge = document.getElementById("job-status");
    badge.className = `pill big ${pillClass}`;
    badge.textContent = capitalise(job.status);

    show("job-title", `${job.name} (${job.id.slice(0, 8)})`);
    show("job-type", job.type);
    show("job-priority", capitalise(job.priority));
    show("job-queue", job.queue);
    show("job-created", formatDate(job.created_at));
    show("job-updated", formatDate(job.updated_at));
    message.textContent = `Submitted ${formatDate(job.created_at)}`;

    // Progress steps.
    const finished = ["completed", "failed", "cancelled"].includes(job.status);
    setStep("step-submitted", true);
    setStep("step-started", Boolean(job.started_at));
    setStep("step-finished", finished);
    renderProgress(job);

    const notes = {
      queued: "Waiting in the queue.",
      running: job.started_at ? `Started ${formatDate(job.started_at)}. Waiting for a worker to finish it.` : "Starting...",
      completed: `Finished ${formatDate(job.completed_at)}.`,
      failed: `Failed ${formatDate(job.completed_at)}.`,
      cancelled: "This job was cancelled."
    };
    show("job-progress-note", notes[job.status] || "");

    // Error (failed jobs only).
    const error = document.getElementById("job-error");
    error.hidden = !(job.status === "failed" && job.error);
    error.textContent = `Error: ${job.error || ""}`;

    // Result summary (completed jobs only).
    const result = document.getElementById("job-result");
    result.hidden = !(job.status === "completed" && job.result);
    if (!result.hidden) {
      show("job-result-text", [
        count(job.result.words, "word"),
        count(job.result.lines, "line"),
        count(job.result.characters, "character")
      ].join(", "));
      document.getElementById("job-result-link").href =
        `/user/results?id=${encodeURIComponent(job.id)}`;
    }

    content.hidden = false;
  }

  // ---------- Polling ----------
  // While the job is queued or running we ask the server again every few
  // seconds. Polling stops once the job is finished, pauses while the tab is
  // hidden, and a failed refresh keeps the last good view and tries again.
  const POLL_MS = 3000;
  const MAX_RETRY_MS = 30000;
  let timer = null;
  let shown = false;    // has the job been rendered at least once?
  let finished = false; // completed, failed or cancelled: nothing more to poll
  let failures = 0;     // refreshes in a row that went wrong

  function schedule(delay) {
    clearTimeout(timer);
    timer = null;
    if (finished || document.hidden) return; // visibilitychange restarts it
    timer = setTimeout(load, delay);
  }

  let loading = false;  // a request is on its way: don't start another

  // ---------- Timeline (TEL-43) ----------
  // GET /api/jobs/{id}/events lists what happened to the job, oldest first.
  // The server sends a readable label for each event ("Task done").
  const EVENT_CLASS = {
    "job.completed": "completed", "task.completed": "completed",
    "job.failed": "failed", "task.failed": "failed",
    "job.started": "processing", "task.started": "processing"
  };

  function cell(text) {
    const td = document.createElement("td");
    td.textContent = text; // textContent, never innerHTML: messages come from the server
    return td;
  }

  function renderTimeline(list) {
    const body = document.getElementById("job-timeline");
    if (list.length === 0) {
      const row = document.createElement("tr");
      const td = cell("No events recorded for this job yet.");
      td.colSpan = 5;
      td.className = "empty";
      row.append(td);
      body.replaceChildren(row);
      return;
    }
    body.replaceChildren(...list.map((e) => {
      const row = document.createElement("tr");
      const pill = document.createElement("span");
      pill.className = `pill ${EVENT_CLASS[e.type] || "queued"}`;
      pill.textContent = e.label || e.type;
      const eventCell = document.createElement("td");
      eventCell.append(pill);
      row.append(
        cell(new Date(e.created_at).toLocaleTimeString()),
        eventCell,
        cell(e.task === undefined || e.task === null ? "—" : `Task ${e.task + 1}`), // task index starts at 0
        cell(e.worker || "—"),
        cell(e.message)
      );
      return row;
    }));
  }

  // The timeline is extra: if it cannot be loaded, the rest of the page
  // still works and the next refresh tries again.
  async function loadTimeline() {
    try {
      renderTimeline(await getJSON(`/api/jobs/${encodeURIComponent(jobID)}/events`));
    } catch (_) { /* keep the last timeline */ }
  }

  async function load() {
    clearTimeout(timer);
    timer = null;
    if (loading) return;
    loading = true;
    try {
      jobID = jobID || await findJobID();
      if (!jobID) {
        showMessage("You have not submitted any jobs yet.");
        return;
      }
      const job = await getJSON(`/api/jobs/${encodeURIComponent(jobID)}`);
      render(job);
      await loadTimeline();
      shown = true;
      failures = 0;
      show("job-refresh-note", "");
      finished = !(job.status === "queued" || job.status === "running");
      schedule(POLL_MS);
    } catch (error) {
      if (!shown) {
        showMessage(error.message); // nothing to show yet
        return;
      }
      // Keep what we already have and try again, waiting longer each time.
      failures++;
      const delay = Math.min(POLL_MS * 2 ** failures, MAX_RETRY_MS);
      show("job-refresh-note",
        `Could not refresh (${error.message}). Trying again in ${Math.round(delay / 1000)}s.`);
      schedule(delay);
    } finally {
      loading = false;
    }
  }

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden && shown && !finished && timer === null) load();
  });

  load();
});