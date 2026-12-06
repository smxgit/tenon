// Reloads the page when the build state changes, so that it shows the
// running instance.
new EventSource("/_tenon/ui/events").addEventListener("state", () => location.reload());

// A search field with data-filter hides the rows of the next table that
// do not contain its text.
for (const input of document.querySelectorAll("input[data-filter]")) {
  const table = input.nextElementSibling;
  input.addEventListener("input", () => {
    const q = input.value.toLowerCase();
    for (const row of table.tBodies[0].rows) {
      row.hidden = q !== "" && !row.textContent.toLowerCase().includes(q);
    }
  });
}
