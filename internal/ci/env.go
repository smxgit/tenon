// Package ci runs the pipeline of tenon ci: the CI environment, test
// reports, and the files of tenon ci init.
package ci

import (
	"cmp"
	"net/url"
	"strings"
)

// Env is the CI environment, normalized across platforms.
type Env struct {
	// Platform is github, gitlab, forgejo, bitbucket, azure, jenkins,
	// circleci or woodpecker; empty outside CI.
	Platform string
	// Tag is set on a tag pipeline, Branch on a branch one.
	Tag, Branch, Commit string
	// Scheduled is set on a scheduled pipeline (GitHub, Forgejo, GitLab):
	// tenon ci then audits the latest release.
	Scheduled bool
	// Repository is owner/name, or group/project on GitLab.
	Repository string
	// ServerURL is the forge's web address, APIURL its API.
	ServerURL, APIURL string
	// ProjectID is the GitLab project ID.
	ProjectID string
	// RunURL is the web page of the pipeline run; empty when unknown.
	RunURL string
	// Token authenticates to the forge's API; empty when none is given.
	Token string
	// Registry is the forge's image registry host, with the credentials
	// the pipeline gives for it.
	Registry, RegistryUser, RegistryPassword string
}

// Detect reads the CI environment through getenv (os.Getenv).
func Detect(getenv func(string) string) Env {
	is := func(k string) bool { return getenv(k) != "" }
	var e Env
	switch {
	case is("FORGEJO_ACTIONS") || is("GITEA_ACTIONS"):
		// Forgejo and Gitea also set GITHUB_ACTIONS and the GITHUB_
		// variables: test them first.
		e = actions(getenv, "forgejo")
		e.APIURL = cmp.Or(getenv("GITHUB_API_URL"), strings.TrimSuffix(e.ServerURL, "/")+"/api/v1")
		// RELEASE_TOKEN is the secret the workflow of tenon ci init maps;
		// FORGEJO_TOKEN and GITHUB_TOKEN are the runner's automatic token,
		// which cannot push packages.
		e.Token = cmp.Or(getenv("RELEASE_TOKEN"), getenv("FORGEJO_TOKEN"), getenv("GITHUB_TOKEN"))
		if u, err := url.Parse(e.ServerURL); err == nil {
			e.Registry = u.Host
		}
		if e.Token != "" {
			e.RegistryUser = getenv("GITHUB_ACTOR")
		}
		e.RegistryPassword = e.Token
	case is("GITHUB_ACTIONS"):
		e = actions(getenv, "github")
		e.ServerURL = cmp.Or(e.ServerURL, "https://github.com")
		e.APIURL = cmp.Or(getenv("GITHUB_API_URL"), "https://api.github.com")
		e.Token = getenv("GITHUB_TOKEN")
		// ghcr.io belongs to github.com: the token of a GitHub Enterprise
		// Server never goes there.
		if strings.TrimSuffix(e.ServerURL, "/") == "https://github.com" {
			e.Registry = "ghcr.io"
			if e.Token != "" {
				e.RegistryUser = getenv("GITHUB_ACTOR")
			}
			e.RegistryPassword = e.Token
		}
	case is("GITLAB_CI"):
		e = Env{Platform: "gitlab", Tag: getenv("CI_COMMIT_TAG"), Branch: getenv("CI_COMMIT_BRANCH"), Commit: getenv("CI_COMMIT_SHA"),
			Repository: getenv("CI_PROJECT_PATH"), ProjectID: getenv("CI_PROJECT_ID"), ServerURL: getenv("CI_SERVER_URL"),
			APIURL: getenv("CI_API_V4_URL"), Token: getenv("CI_JOB_TOKEN"), Registry: getenv("CI_REGISTRY"),
			RegistryUser: getenv("CI_REGISTRY_USER"), RegistryPassword: getenv("CI_REGISTRY_PASSWORD"),
			Scheduled: getenv("CI_PIPELINE_SOURCE") == "schedule"}
	case getenv("CI") == "woodpecker":
		e = Env{Platform: "woodpecker", Tag: getenv("CI_COMMIT_TAG"), Branch: getenv("CI_COMMIT_BRANCH"), Commit: getenv("CI_COMMIT_SHA"),
			Repository: getenv("CI_REPO")}
	case is("BITBUCKET_BUILD_NUMBER"):
		e = Env{Platform: "bitbucket", Tag: getenv("BITBUCKET_TAG"), Branch: getenv("BITBUCKET_BRANCH"), Commit: getenv("BITBUCKET_COMMIT"),
			Repository: getenv("BITBUCKET_REPO_FULL_NAME")}
	case is("TF_BUILD"):
		e = Env{Platform: "azure", Commit: getenv("BUILD_SOURCEVERSION"), Repository: getenv("BUILD_REPOSITORY_NAME")}
		e.Tag, e.Branch = ref(getenv("BUILD_SOURCEBRANCH"))
	case is("JENKINS_URL"):
		e = Env{Platform: "jenkins", Tag: getenv("TAG_NAME"), Commit: getenv("GIT_COMMIT")}
		if e.Tag == "" {
			e.Branch = getenv("BRANCH_NAME")
		}
	case is("CIRCLECI"):
		e = Env{Platform: "circleci", Tag: getenv("CIRCLE_TAG"), Branch: getenv("CIRCLE_BRANCH"), Commit: getenv("CIRCLE_SHA1")}
		if o, r := getenv("CIRCLE_PROJECT_USERNAME"), getenv("CIRCLE_PROJECT_REPONAME"); o != "" && r != "" {
			e.Repository = o + "/" + r
		}
	}
	e.RunURL = runURL(e.Platform, getenv)
	return e
}

// runURL builds the web page of the run from the platform's variables:
// empty when one of them is missing.
func runURL(platform string, getenv func(string) string) string {
	join := func(keys ...string) string {
		var b strings.Builder
		for i, k := range keys {
			if i%2 == 1 { // a literal between variables
				b.WriteString(k)
				continue
			}
			v := getenv(k)
			if v == "" {
				return ""
			}
			if i+1 < len(keys) {
				v = strings.TrimSuffix(v, "/")
			}
			b.WriteString(v)
		}
		return b.String()
	}
	switch platform {
	case "github":
		return join("GITHUB_SERVER_URL", "/", "GITHUB_REPOSITORY", "/actions/runs/", "GITHUB_RUN_ID")
	case "forgejo":
		// Forgejo pages a run by its number in the repository.
		return join("GITHUB_SERVER_URL", "/", "GITHUB_REPOSITORY", "/actions/runs/", "GITHUB_RUN_NUMBER")
	case "gitlab":
		return getenv("CI_JOB_URL")
	case "woodpecker":
		return getenv("CI_PIPELINE_URL")
	case "circleci":
		return getenv("CIRCLE_BUILD_URL")
	case "jenkins":
		return getenv("BUILD_URL")
	case "azure":
		return join("SYSTEM_COLLECTIONURI", "/", "SYSTEM_TEAMPROJECT", "/_build/results?buildId=", "BUILD_BUILDID")
	case "bitbucket":
		return join("BITBUCKET_GIT_HTTP_ORIGIN", "/pipelines/results/", "BITBUCKET_BUILD_NUMBER")
	}
	return ""
}

// actions reads the variables GitHub Actions and Forgejo Actions share.
func actions(getenv func(string) string, platform string) Env {
	e := Env{Platform: platform, Commit: getenv("GITHUB_SHA"), Repository: getenv("GITHUB_REPOSITORY"), ServerURL: getenv("GITHUB_SERVER_URL"),
		Scheduled: getenv("GITHUB_EVENT_NAME") == "schedule"}
	e.Tag, e.Branch = ref(getenv("GITHUB_REF"))
	if e.Tag == "" && e.Branch == "" {
		switch getenv("GITHUB_REF_TYPE") {
		case "tag":
			e.Tag = getenv("GITHUB_REF_NAME")
		case "branch":
			e.Branch = getenv("GITHUB_REF_NAME")
		}
	}
	return e
}

// ref splits a git ref into a tag or a branch name.
func ref(r string) (tag, branch string) {
	if t, ok := strings.CutPrefix(r, "refs/tags/"); ok {
		return t, ""
	}
	if b, ok := strings.CutPrefix(r, "refs/heads/"); ok {
		return "", b
	}
	return "", ""
}
