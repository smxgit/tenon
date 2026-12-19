# Uploads and files

The `files` module stores the files people send and the files your
application makes: in a **public** zone, served to anyone at a URL, or
a **private** one, sent only by a handler that checked who asks. The
server chooses every file name, reads each file's type from its
content, and serves files so that a browser never runs them.

## Install the module

<<< @/code/examples/files/main.go#wire

Files go to the `files.dir` folder (`data/files` by default). In a
container, mount a volume there. `files.WithBackend` stores them
elsewhere, such as an object storage.

## Receive a file

<<< @/code/examples/files/main.go#upload

A `web.Upload` field reads a file of a `multipart/form-data` form, the
kind `<form enctype="multipart/form-data">` sends. `tenon generate`
requires `maxsize` and `types` on it, and `max` on a list:

| Rule | Checks |
| --- | --- |
| `maxsize=2MB` | the largest size accepted |
| `types=image/png image/jpeg` | the types accepted, read from the content |
| `required` | that a file was sent |
| `max=5` | for `[]web.Upload`, the number of files |

The type comes from the file's first bytes; the name only tells apart
formats of the same family (a `.csv` is text, a `.docx` a zip), and no
name turns text into HTML or an image. An HTML page named `photo.png`
is refused with `422 this type of file is not accepted`, and a file over
its size with `422 must be at most 2 MB`, or `413` when the whole
request exceeds `maxsize` plus `server.max-body-bytes`. `Upload.Name`, the name the visitor gave,
is for display only.

`Save` stores the file under a new random key, such as
`ab/abq3….png`, and `store.URL(key)` gives its address, under
`files.public-path` (`/files`). Keep the key in your own table.

## How files are served

Public files are served by Tenon with:

| Header | Value |
| --- | --- |
| `Cache-Control` | `public, max-age=31536000, immutable`: a key never changes content |
| `Content-Type` | from the stored type |
| `X-Content-Type-Options` | `nosniff` |
| `Content-Security-Policy` | `default-src 'none'; sandbox` (without `sandbox` for PDF, which it breaks) |
| `Content-Disposition` | `inline` for images, audio, video and PDF, `attachment` for the rest |

The store refuses the types a browser would run, such as HTML and SVG,
with `files.ErrType`, even when you write the file yourself. With a CDN
in front, `files.public-url` makes `URL` return the CDN's address.

## Write a file the application makes

<<< @/code/examples/files/main.go#write

`Write` stores what a reader gives, with the type and the display name
you choose: an export, an invoice, a resized image.

## Send a private file

A private file has no URL. A handler checks who asks, then returns
`Download`:

<<< @/code/examples/files/main.go#download

The owner gets the file as an attachment named `invoice-7.csv`, with
`Cache-Control: private, no-store`. Anyone else gets the same `404` as
for an invoice that does not exist, so the answer reveals nothing.
`files.Inline()` shows an image or a PDF in the browser instead of
downloading it. Sending a file may take `files.download-timeout`
(30 minutes), in place of `server.write-timeout`, which would cut a
large download.

## Files and database rows

The application keeps keys in its own tables. Write the file first,
then the row; if saving the row fails, delete the file. When you delete
the row, delete the file with `store.Delete`. The
[tutorial](../tutorial/08-covers) does it for book covers.

## Full code

::: details main.go
<<< @/code/examples/files/main.go
:::
