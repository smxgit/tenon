# 0022 — Stored files: two zones, server keys, the local disk by default

## Status

Accepted.

## Context

Applications receive files (avatars, attachments, scans) and make some
(exports, invoices). Some are for anyone, some only for their owner.
Uploaded files are a classic attack path: a name with `../`, an HTML page
or an SVG that runs script once served from the application's origin, a
link planted in the storage directory. Tenon is neutral about the
environment, so the local disk must work, and object storage must be
possible through a starter.

## Decision

- **Two zones, public and private**, each a directory under `files.dir`
  (`data/files`) opened with its own `os.Root`: no key, link or bug
  reaches outside it. The public zone is served by Tenon under
  `files.public-path` (`/files`), or by a CDN at `files.public-url`; the
  private zone has no route.
- **The server chooses keys**: `<shard>/<id>.<ext>`, 128 random bits in
  lowercase base32 and the extension of the detected type. Any other form
  is refused before touching the disk, so a URL cannot name a path. The
  client's name is kept by the application, for display only.
- **The type is detected from the content** again at `Save`, even for an
  `Upload` built by hand. Types a browser runs (HTML, XML, SVG) and types
  without a known extension are never stored.
- **Serving keeps the browser from running files**: `nosniff`, a CSP
  `default-src 'none'; sandbox` (without `sandbox` for PDF, which breaks
  PDF viewers), `inline` only for images, audio, video and PDF. Public
  files are immutable and cached a year; private ones are `no-store`.
- **Private files are a view.** `Store.Download` returns a `web.View`
  that is also an `http.Handler`: the router serves such a view as is,
  without the layout. A handler checks access, then returns the download.
  This keeps typed handlers (no `http.ResponseWriter`), and plain
  handlers call `ServeHTTP`.
- **Writes are atomic** (temporary file, sync, rename); a failed or
  cancelled write leaves nothing.
- **No orphan collection.** The application keeps keys in its tables; the
  documented pattern deletes the file when saving the row fails, and an
  old file after the commit that replaced it (`data.DB.AfterCommit`).
- **`Backend`** (`Put`, `Open`, `Delete`) is the slot for an S3 starter:
  `files.Module(files.WithBackend(b))`.
- **htmx never receives a file.** A boosted link to a file would make
  htmx swap the file's text into the page and process the htmx
  attributes in it, which the file's own CSP does not stop: a stored
  text file could then send authenticated requests. A request with
  `HX-Request: true` gets an `HX-Redirect` to the same URL, and the
  browser loads the file itself; responses vary on `HX-Request`.
- **Sending a file may take `files.download-timeout`** (30 minutes) in
  place of `server.write-timeout`, which would cut large files.
- **`tenon add files`** appends `/data/files/` (not `/data/`, which may be
  a Go package of the application) to `.gitignore` and says that a
  container needs a volume on `files.dir`; `tenon dev` ignores
  `data/files`.

## Consequences

- Several instances need a shared volume or another Backend.
- Keys are unguessable but public files are public: anyone with the URL
  can fetch them. Anything that needs a check goes in the private zone.
- No image resizing, no virus scanning, no quotas: an application adds
  them around `Save`.
