// Reloads the page when the build state changes, so that it shows the
// running instance.
new EventSource("/_tenon/ui/events").addEventListener("state", () => location.reload());
