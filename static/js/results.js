// Results page (TEL-80, TEL-43): shows the result of a completed job and
// lets you download it.
//
// /user/results?id=<job id>  shows that job.
// /user/results              shows your newest completed job.
//
// The result comes from GET /api/jobs/{id}/result (TEL-41). The Download
// Result button points at the same address with ?format=pdf|docx|txt|json,
// and the server sends the result as that kind of file.
document.addEventListener("DOMContentLoaded", () => {
  const message = document.getElementById("results-message");
  const panel = document.getElementById("results-panel");
  const download = document.getElementById("result-download"); // format + button
  const downloadLink = document.getElementById("result-download-link");
  const format = document.getElementById("result-format");
  const picker = document.getElementById("results-picker");
  const select = document.getElementById("result-select");
  let timer = null;
  let currentJobID = null;

  // Remember the chosen format for next time (nice to have, so ignore errors).
  try {
    const saved = localStorage.getItem("telos.resultFormat");
    if (saved && [...format.options].some((o) => o.value === saved)) format.value = saved;
  } catch (_) { /* storage blocked */ }

  function updateDownloadLink() {
    if (!currentJobID) return;
    downloadLink.href =
      `/api/jobs/${encodeURIComponent(currentJobID)}/result?download=1&format=${format.value}`;
  }

  format.addEventListener("change", () => {
    try { localStorage.setItem("telos.resultFormat", format.value); } catch (_) { /* ignore */ }
    updateDownloadLink();
  });

  function show(id, text) {
    document.getElementById(id).textContent = text;
  }

  function capitalise(text) {
    return text ? text.charAt(0).toUpperCase() + text.slice(1) : "";
  }

  function shortName(job) {
    return `${job.name || "Job"} (${job.id.slice(0, 8)})`;
  }

  function showMessage(text) {
    panel.hidden = true;
    download.hidden = true;
    message.hidden = false;
    message.textContent = text;
  }

  // Like fetch().json(), but a 4xx/5xx reply becomes an error that keeps
  // the HTTP status and the reply body (the result endpoint says why).
  async function getJSON(url) {
    const response = await fetch(url);
    const data = await response.json().catch(() => ({}));
    if (!response.ok) {
      const error = new Error(data.error || "Unable to load the result.");
      error.status = response.status;
      error.body = data;
      throw error;
    }
    return data;
  }

  // Fill the drop-down with every completed job (newest first) so you can
  // switch between results without going back to My Jobs.
  function fillPicker(jobs, currentID) {
    const done = jobs.filter((job) => job.status === "completed");
    select.replaceChildren();
    for (const job of done) {
      const option = document.createElement("option");
      option.value = job.id;
      option.textContent = `${shortName(job)} · ${new Date(job.created_at).toLocaleString()}`;
      select.append(option);
    }
    // A job that is not completed yet is not in the list: say so instead of
    // silently selecting some other job.
    if (currentID && !done.some((job) => job.id === currentID)) {
      const option = document.createElement("option");
      option.value = currentID;
      option.textContent = `${currentID.slice(0, 8)} (not completed)`;
      select.prepend(option);
    }
    if (currentID) select.value = currentID;
    picker.hidden = select.options.length < 2;
    return done;
  }

  function renderResult(data) {
    show("result-job", shortName({ name: data.name, id: data.job_id }));
    show("result-type", data.type);
    show("result-finished", data.completed_at ? new Date(data.completed_at).toLocaleString() : "—");
    document.getElementById("result-details").href =
      `/user/job-details?id=${encodeURIComponent(data.job_id)}`;

    // Text jobs have words / lines / characters. Anything else is shown as
    // plain JSON so the page still works for other job types.
    const r = data.result || {};
    const isText = ["words", "lines", "characters"].every((k) => typeof r[k] === "number");
    document.getElementById("result-stats").hidden = !isText;
    const raw = document.getElementById("result-raw");
    raw.hidden = isText;
    if (isText) {
      show("result-words", r.words.toLocaleString());
      show("result-lines", r.lines.toLocaleString());
      show("result-characters", r.characters.toLocaleString());
    } else {
      raw.textContent = JSON.stringify(r, null, 2);
    }

    currentJobID = data.job_id;
    updateDownloadLink();
    download.hidden = false;
    message.hidden = true;
    panel.hidden = false;
  }

  async function load(id) {
    clearTimeout(timer);
    try {
      const jobs = await getJSON("/api/jobs"); // newest first
      if (!id) {
        const newest = jobs.find((job) => job.status === "completed");
        id = newest ? newest.id : null;
      }
      fillPicker(jobs, id);
      if (!id) {
        showMessage("No completed jobs yet. Submit a job and wait until My Jobs shows it as Completed.");
        return;
      }

      renderResult(await getJSON(`/api/jobs/${encodeURIComponent(id)}/result`));
    } catch (error) {
      if (error.status === 409) {
        // Not finished, failed or cancelled: the server explains which.
        const status = error.body.status;
        if (status === "queued" || status === "running") {
          showMessage(`This job is ${status}. The result appears here once it is completed.`);
          timer = setTimeout(() => load(id), 3000); // check again
        } else {
          showMessage(capitalise(error.message) + ".");
        }
        return;
      }
      showMessage(error.status === 404 ? "Job not found." : error.message);
    }
  }

  select.addEventListener("change", () => {
    const id = select.value;
    // Keep the address in step, so refreshing or sharing shows the same job.
    history.replaceState(null, "", `/user/results?id=${encodeURIComponent(id)}`);
    message.hidden = false;
    message.textContent = "Loading result...";
    load(id);
  });

  load(new URLSearchParams(window.location.search).get("id"));
});
