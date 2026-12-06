package ci

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/yaml"
)

func TestInitFiles(t *testing.T) {
	paths := map[string]string{
		"github": ".github/workflows/ci.yml", "gitlab": ".gitlab-ci.yml", "forgejo": ".forgejo/workflows/ci.yml",
		"bitbucket": "bitbucket-pipelines.yml", "azure": "azure-pipelines.yml", "jenkins": "Jenkinsfile",
		"circleci": ".circleci/config.yml", "woodpecker": ".woodpecker.yaml", "shell": "ci.sh",
	}
	if len(Platforms) != len(paths) {
		t.Errorf("Platforms %q", Platforms)
	}
	fullFetch := []string{"fetch-depth: 0", "GIT_DEPTH: \"0\"", "depth: full", "fetchDepth: 0", "git fetch --tags", "tags: true"}
	for _, p := range Platforms {
		path, content, err := InitFile(p)
		if err != nil || path != paths[p] {
			t.Errorf("%s: %q, %v", p, path, err)
			continue
		}
		s := string(content)
		if !strings.Contains(s, "go tool tenon ci") {
			t.Errorf("%s does not run go tool tenon ci", p)
		}
		if !containsAny(s, fullFetch) {
			t.Errorf("%s does not fetch the tags:\n%s", p, s)
		}
		if n := strings.Count(s, "\n"); n > 45 {
			t.Errorf("%s has %d lines: the pipeline belongs in tenon ci", p, n)
		}
		if strings.HasSuffix(path, ".yml") || strings.HasSuffix(path, ".yaml") {
			if _, err := yaml.Parse(content); err != nil {
				t.Errorf("%s: %v\n%s", p, err, s)
			}
		}
	}
	if _, _, err := InitFile("travis"); err == nil || !strings.Contains(err.Error(), "github, gitlab") {
		t.Errorf("unknown platform: %v", err)
	}
	_, ghFile, _ := InitFile("github")
	for _, want := range []string{"contents: write", "packages: write", "GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}", "go-version-file: go.mod",
		"security-events: write", "github/codeql-action/upload-sarif@v4", "dist/reports/audit.sarif",
		"continue-on-error: true"} {
		if !strings.Contains(string(ghFile), want) {
			t.Errorf("github workflow lacks %q", want)
		}
	}
	_, fj, _ := InitFile("forgejo")
	if !strings.Contains(string(fj), "RELEASE_TOKEN: ${{ secrets.RELEASE_TOKEN }}") {
		t.Error("forgejo workflow does not pass RELEASE_TOKEN")
	}
	_, gl, _ := InitFile("gitlab")
	// A GitLab clone may have no .git/info: create it before excluding the Go cache.
	for _, want := range []string{"junit: dist/reports/junit.xml", "coverage_format: cobertura", "mkdir -p .git/info"} {
		if !strings.Contains(string(gl), want) {
			t.Errorf("gitlab file lacks %q", want)
		}
	}
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// TestTemplatesScheduleAndKey: GitHub and Forgejo run a daily audit and
// map the signing key on tags only; GitLab documents both.
func TestTemplatesScheduleAndKey(t *testing.T) {
	key := "RELEASE_SIGNING_KEY: ${{ startsWith(github.ref, 'refs/tags/') && secrets.RELEASE_SIGNING_KEY || '' }}"
	for _, name := range []string{"github.yml", "forgejo.yml"} {
		b, _ := templates.ReadFile("templates/" + name)
		for _, want := range []string{"  schedule:\n    - cron: \"23 4 * * *\"", key} {
			if !strings.Contains(string(b), want) {
				t.Errorf("%s lacks %q", name, want)
			}
		}
	}
	b, _ := templates.ReadFile("templates/gitlab.yml")
	for _, want := range []string{"RELEASE_SIGNING_KEY", "protected", "Pipeline schedules", "environment: release", "scoped to the release environment",
		"if: $CI_COMMIT_TAG\n", "if: $CI_COMMIT_TAG == null"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("gitlab.yml lacks %q", want)
		}
	}
}
