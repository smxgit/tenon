package oci

import (
	"encoding/base64"
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// parseChallenge reads a WWW-Authenticate header: a scheme, lowercased,
// and its parameters, whose quoted values may hold commas.
func parseChallenge(h string) (string, map[string]string, error) {
	h = strings.TrimSpace(h)
	scheme, rest, _ := strings.Cut(h, " ")
	if scheme == "" {
		return "", nil, errors.New("empty authentication challenge")
	}
	params := map[string]string{}
	for rest = strings.TrimSpace(rest); rest != ""; {
		key, after, ok := strings.Cut(rest, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		if !ok || key == "" {
			return "", nil, errors.New("malformed authentication challenge")
		}
		after = strings.TrimSpace(after)
		var val string
		if strings.HasPrefix(after, `"`) {
			end := strings.IndexByte(after[1:], '"')
			if end < 0 {
				return "", nil, errors.New("unterminated quote in authentication challenge")
			}
			val, after = after[1:1+end], after[2+end:]
		} else {
			val, after, _ = strings.Cut(after, ",")
			after = "," + after
		}
		params[key] = strings.TrimSpace(val)
		after = strings.TrimSpace(after)
		rest = strings.TrimSpace(strings.TrimPrefix(after, ","))
	}
	return strings.ToLower(scheme), params, nil
}

// credentials for a registry: OCI_USERNAME and OCI_PASSWORD, else the
// auths of the docker configuration ($DOCKER_CONFIG or ~/.docker).
func credentials(registry string) (string, string) {
	if u := os.Getenv("OCI_USERNAME"); u != "" {
		return u, os.Getenv("OCI_PASSWORD")
	}
	dir := os.Getenv("DOCKER_CONFIG")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", ""
		}
		dir = filepath.Join(home, ".docker")
	}
	b, err := os.ReadFile(filepath.Join(dir, "config.json"))
	if err != nil {
		return "", ""
	}
	var cfg struct {
		Auths map[string]struct {
			Auth string `json:"auth"`
		} `json:"auths"`
	}
	if json.Unmarshal(b, &cfg) != nil {
		return "", ""
	}
	keys := []string{registry, "https://" + registry}
	if registry == dockerHub {
		keys = append(keys, "https://index.docker.io/v1/", "index.docker.io", "docker.io")
	}
	for _, k := range keys {
		if a, ok := cfg.Auths[k]; ok {
			raw, err := base64.StdEncoding.DecodeString(a.Auth)
			if err != nil {
				continue
			}
			if u, p, ok := strings.Cut(string(raw), ":"); ok {
				return u, p
			}
		}
	}
	return "", ""
}
