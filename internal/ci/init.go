package ci

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed templates
var templates embed.FS

// Platforms are the platforms tenon ci init writes a file for.
var Platforms = []string{"github", "gitlab", "forgejo", "bitbucket", "azure", "jenkins", "circleci", "woodpecker", "shell"}

var initFiles = map[string][2]string{ // platform → template, path in the project
	"github":     {"github.yml", ".github/workflows/ci.yml"},
	"gitlab":     {"gitlab.yml", ".gitlab-ci.yml"},
	"forgejo":    {"forgejo.yml", ".forgejo/workflows/ci.yml"},
	"bitbucket":  {"bitbucket.yml", "bitbucket-pipelines.yml"},
	"azure":      {"azure.yml", "azure-pipelines.yml"},
	"jenkins":    {"jenkins.groovy", "Jenkinsfile"},
	"circleci":   {"circleci.yml", ".circleci/config.yml"},
	"woodpecker": {"woodpecker.yml", ".woodpecker.yaml"},
	"shell":      {"shell.sh", "ci.sh"},
}

// InitFile returns the CI file of a platform: its path in the project,
// slash-separated, and its content. Each file runs go tool tenon ci with
// the full history and tags checked out, and caches the Go caches where
// the platform allows.
func InitFile(platform string) (string, []byte, error) {
	f, ok := initFiles[platform]
	if !ok {
		return "", nil, fmt.Errorf("unknown platform %q: want one of %s", platform, strings.Join(Platforms, ", "))
	}
	b, err := templates.ReadFile("templates/" + f[0])
	return f[1], b, err
}
