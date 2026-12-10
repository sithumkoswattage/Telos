// Job Details page: shows one job and how far it has got.
//
// /user/job-details?id=<job id>  shows that job.
// /user/job-details              shows your newest job.
document.addEventListener("DOMContentLoaded", () => {
  const message = document.getElementById("job-message");
  const content = document.getElementById("job-content");
  const nameField = document.getElementById("job-name"); // click to edit (TEL-82)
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

    // Never overwrite a name the user is in the middle of editing.
    if (!nameField.inlineEdit.isEditing()) nameField.inlineEdit.setValue(job.name);
    show("job-short-id", `(${job.id.slice(0, 8)})`);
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

  // ---------- Renaming (TEL-82) ----------
  // Saving the click-to-edit name sends it to the server. If that fails, the
  // old name comes back. renames goes up when a save starts and when it ends,
  // so load() can tell that a reply it was waiting for may hold the old name.
  let renames = 0;

  nameField.addEventListener("inline-edit:save", async (event) => {
    renames++;
    show("job-rename-note", "");
    try {
      await renameJob(jobID, event.detail.value);
    } catch (error) {
      nameField.inlineEdit.setValue(event.detail.previous);
      show("job-rename-note", `Could not rename the job (${error.message}).`);
    } finally {
      renames++;
    }
  });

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
      const before = renames;
      const job = await getJSON(`/api/jobs/${encodeURIComponent(jobID)}`);
      if (renames !== before || renames % 2 === 1) { // renamed meanwhile: ask again
        schedule(500);
        return;
      }
      render(job);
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