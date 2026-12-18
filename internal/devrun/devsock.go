package devrun

import (
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/smxgit/tenon/internal/devmail"
)

// capturedMail is what a dev build posts to /mail: the envelope and the
// exact bytes of an e-mail (internal/devmode.CapturedMail).
type capturedMail struct {
	From string   `json:"from"`
	To   []string `json:"to"`
	Raw  []byte   `json:"raw"`
}

// maxCaptured bounds the JSON of /mail: the raw bytes in base64, plus the
// envelope.
const maxCaptured = devmail.MaxMessage/3*4 + 1<<20

// listenDev listens on the dev socket, which dev builds get as
// TENON_DEV_SOCKET, and serves it until the returned stop.
func (r *runner) listenDev() (stop func(), err error) {
	r.devSock = filepath.Join(r.work, "dev.sock")
	ln, err := net.Listen("unix", r.devSock)
	if err != nil {
		return nil, err
	}
	// Windows has no modes: the private work directory guards the socket.
	if err := os.Chmod(r.devSock, 0o600); err != nil && runtime.GOOS != "windows" {
		ln.Close()
		return nil, err
	}
	srv := &http.Server{Handler: r.devHandler(), ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	return func() { srv.Close() }, nil
}

// devHandler takes what the application sends tenon dev: POST /mail, and
// POST /jobs when its jobs changed.
func (r *runner) devHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/jobs", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		r.ui.JobsChanged()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/mail", func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var m capturedMail
		err := json.UnmarshalRead(http.MaxBytesReader(w, req.Body, maxCaptured), &m)
		if _, tooBig := errors.AsType[*http.MaxBytesError](err); tooBig || err == nil && len(m.Raw) > devmail.MaxMessage {
			http.Error(w, "message over 25 MiB", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil {
			http.Error(w, "bad message: "+err.Error(), http.StatusBadRequest)
			return
		}
		r.ui.AddMail(devmail.Parse(m.From, m.To, m.Raw))
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}
