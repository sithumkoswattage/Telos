// renameJob saves a job's new name on the server (TEL-82). Used by the pages
// with a click-to-edit job name. Throws an Error with a message to show if it
// could not be saved.
async function renameJob(id, name) {
  const response = await fetch(`/api/jobs/${encodeURIComponent(id)}`, {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ name })
  });
  const data = await response.json().catch(() => ({}));
  if (!response.ok) throw new Error(data.error || "the server did not accept it");
}
