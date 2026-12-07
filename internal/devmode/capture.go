//go:build tenondev

package devmode

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/smxgit/tenon/internal/devhook"
)

// SocketVar is the variable through which tenon dev gives its socket.
const SocketVar = "TENON_DEV_SOCKET"

// CapturedMail is what POST /mail on the dev socket carries: the envelope
// and the exact bytes of an e-mail.
type CapturedMail struct {
	From string   `json:"from"`
	To   []string `json:"to"`
	Raw  []byte   `json:"raw"`
}

// Capture returns the capture that posts e-mail to tenon dev's socket.
func Capture(socket string) devhook.CaptureFunc {
	client := &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		}},
	}
	return func(ctx context.Context, from string, to []string, raw []byte) error {
		body, err := json.Marshal(CapturedMail{From: from, To: to, Raw: raw})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, "POST", "http://tenon-dev/mail", bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			return fmt.Errorf("mail: tenon dev: %w", err)
		}
		defer res.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		if res.StatusCode/100 != 2 {
			return fmt.Errorf("mail: tenon dev: %s: %s", res.Status, bytes.TrimSpace(msg))
		}
		return nil
	}
}
