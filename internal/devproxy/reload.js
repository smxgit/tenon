// Tenon dev mode: reloads the page when the application changes.
(() => {
  if (window.__tenonDev) return;
  window.__tenonDev = true;
  let gen = null;
  const es = new EventSource("/_tenon/events");
  es.addEventListener("hello", (e) => {
    if (gen !== null && e.data !== gen) location.reload();
    gen = e.data;
  });
  es.addEventListener("reload", () => location.reload());
  es.addEventListener("css", (e) => {
    gen = e.data;
    for (const link of document.querySelectorAll('link[rel="stylesheet"]')) {
      const u = new URL(link.href, location.href);
      if (u.origin !== location.origin) continue;
      u.searchParams.set("_tenon", e.data);
      link.href = u.toString();
    }
  });
})();
