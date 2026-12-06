package ci

import "testing"

func TestDetect(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want Env
	}{
		{"local", nil, Env{}},
		{"github tag", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/tags/v1.2.0", "GITHUB_REF_TYPE": "tag", "GITHUB_REF_NAME": "v1.2.0",
			"GITHUB_SHA": "abc", "GITHUB_REPOSITORY": "acme/shop", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_API_URL": "https://api.github.com",
			"GITHUB_TOKEN": "gh", "GITHUB_ACTOR": "bob"},
			Env{Platform: "github", Tag: "v1.2.0", Commit: "abc", Repository: "acme/shop", ServerURL: "https://github.com", APIURL: "https://api.github.com",
				Token: "gh", Registry: "ghcr.io", RegistryUser: "bob", RegistryPassword: "gh"}},
		{"github branch", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REF": "refs/heads/main", "GITHUB_REF_TYPE": "branch", "GITHUB_REF_NAME": "main"},
			Env{Platform: "github", Branch: "main", Registry: "ghcr.io", APIURL: "https://api.github.com", ServerURL: "https://github.com"}},
		{"forgejo", map[string]string{"GITHUB_ACTIONS": "true", "FORGEJO_ACTIONS": "true", "GITHUB_REF": "refs/tags/v1.0.0", "GITHUB_SHA": "f",
			"GITHUB_REPOSITORY": "sam/demo", "GITHUB_SERVER_URL": "https://codeberg.org", "GITHUB_API_URL": "https://codeberg.org/api/v1",
			"GITHUB_TOKEN": "auto", "FORGEJO_TOKEN": "auto", "RELEASE_TOKEN": "pat", "GITHUB_ACTOR": "sam"},
			Env{Platform: "forgejo", Tag: "v1.0.0", Commit: "f", Repository: "sam/demo", ServerURL: "https://codeberg.org", APIURL: "https://codeberg.org/api/v1",
				Token: "pat", Registry: "codeberg.org", RegistryUser: "sam", RegistryPassword: "pat"}},
		{"gitea", map[string]string{"GITEA_ACTIONS": "true", "GITHUB_REF": "refs/heads/dev", "GITHUB_SERVER_URL": "https://git.example.com:3000"},
			Env{Platform: "forgejo", Branch: "dev", ServerURL: "https://git.example.com:3000", APIURL: "https://git.example.com:3000/api/v1", Registry: "git.example.com:3000"}},
		{"forgejo automatic token", map[string]string{"FORGEJO_ACTIONS": "true", "GITHUB_SERVER_URL": "https://codeberg.org", "FORGEJO_TOKEN": "auto", "GITHUB_ACTOR": "sam"},
			Env{Platform: "forgejo", ServerURL: "https://codeberg.org", APIURL: "https://codeberg.org/api/v1", Token: "auto", Registry: "codeberg.org", RegistryUser: "sam", RegistryPassword: "auto"}},
		{"github enterprise", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://ghe.example.com", "GITHUB_API_URL": "https://ghe.example.com/api/v3", "GITHUB_TOKEN": "t", "GITHUB_ACTOR": "bob"},
			Env{Platform: "github", ServerURL: "https://ghe.example.com", APIURL: "https://ghe.example.com/api/v3", Token: "t"}},
		{"gitlab tag", map[string]string{"GITLAB_CI": "true", "CI": "true", "CI_COMMIT_TAG": "v2.0.0", "CI_COMMIT_SHA": "g", "CI_PROJECT_PATH": "acme/shop",
			"CI_PROJECT_ID": "42", "CI_SERVER_URL": "https://gitlab.com", "CI_API_V4_URL": "https://gitlab.com/api/v4", "CI_JOB_TOKEN": "job",
			"CI_REGISTRY": "registry.gitlab.com", "CI_REGISTRY_USER": "gitlab-ci-token", "CI_REGISTRY_PASSWORD": "reg"},
			Env{Platform: "gitlab", Tag: "v2.0.0", Commit: "g", Repository: "acme/shop", ProjectID: "42", ServerURL: "https://gitlab.com",
				APIURL: "https://gitlab.com/api/v4", Token: "job", Registry: "registry.gitlab.com", RegistryUser: "gitlab-ci-token", RegistryPassword: "reg"}},
		{"gitlab branch", map[string]string{"GITLAB_CI": "true", "CI_COMMIT_BRANCH": "main"}, Env{Platform: "gitlab", Branch: "main"}},
		{"woodpecker", map[string]string{"CI": "woodpecker", "CI_COMMIT_TAG": "v1.0.0", "CI_COMMIT_SHA": "w", "CI_REPO": "a/b"},
			Env{Platform: "woodpecker", Tag: "v1.0.0", Commit: "w", Repository: "a/b"}},
		{"bitbucket", map[string]string{"BITBUCKET_BUILD_NUMBER": "7", "BITBUCKET_TAG": "v1.0.0", "BITBUCKET_COMMIT": "b", "BITBUCKET_REPO_FULL_NAME": "a/b"},
			Env{Platform: "bitbucket", Tag: "v1.0.0", Commit: "b", Repository: "a/b"}},
		{"azure", map[string]string{"TF_BUILD": "True", "BUILD_SOURCEBRANCH": "refs/tags/v1.0.0", "BUILD_SOURCEVERSION": "z", "BUILD_REPOSITORY_NAME": "a/b"},
			Env{Platform: "azure", Tag: "v1.0.0", Commit: "z", Repository: "a/b"}},
		{"azure branch", map[string]string{"TF_BUILD": "True", "BUILD_SOURCEBRANCH": "refs/heads/main"}, Env{Platform: "azure", Branch: "main"}},
		{"jenkins", map[string]string{"JENKINS_URL": "http://j", "TAG_NAME": "v1.0.0", "GIT_COMMIT": "j"}, Env{Platform: "jenkins", Tag: "v1.0.0", Commit: "j"}},
		{"jenkins branch", map[string]string{"JENKINS_URL": "http://j", "BRANCH_NAME": "main"}, Env{Platform: "jenkins", Branch: "main"}},
		{"circleci", map[string]string{"CIRCLECI": "true", "CIRCLE_BRANCH": "main", "CIRCLE_SHA1": "c", "CIRCLE_PROJECT_USERNAME": "a", "CIRCLE_PROJECT_REPONAME": "b"},
			Env{Platform: "circleci", Branch: "main", Commit: "c", Repository: "a/b"}},
	} {
		got := Detect(func(k string) string { return c.env[k] })
		if got != c.want {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

func TestRunURL(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"local", nil, ""},
		{"github", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "acme/shop", "GITHUB_RUN_ID": "123"},
			"https://github.com/acme/shop/actions/runs/123"},
		{"github without id", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_REPOSITORY": "acme/shop"}, ""},
		{"forgejo", map[string]string{"FORGEJO_ACTIONS": "true", "GITHUB_SERVER_URL": "https://codeberg.org/", "GITHUB_REPOSITORY": "sam/demo", "GITHUB_RUN_ID": "9999", "GITHUB_RUN_NUMBER": "12"},
			"https://codeberg.org/sam/demo/actions/runs/12"},
		{"gitlab", map[string]string{"GITLAB_CI": "true", "CI_JOB_URL": "https://gitlab.com/acme/shop/-/jobs/7"}, "https://gitlab.com/acme/shop/-/jobs/7"},
		{"woodpecker", map[string]string{"CI": "woodpecker", "CI_PIPELINE_URL": "https://ci.example.com/repos/1/pipeline/3"}, "https://ci.example.com/repos/1/pipeline/3"},
		{"circleci", map[string]string{"CIRCLECI": "true", "CIRCLE_BUILD_URL": "https://circleci.com/gh/a/b/5"}, "https://circleci.com/gh/a/b/5"},
		{"jenkins", map[string]string{"JENKINS_URL": "http://j", "BUILD_URL": "http://j/job/x/4/"}, "http://j/job/x/4/"},
		{"azure", map[string]string{"TF_BUILD": "True", "SYSTEM_COLLECTIONURI": "https://dev.azure.com/acme/", "SYSTEM_TEAMPROJECT": "shop", "BUILD_BUILDID": "88"},
			"https://dev.azure.com/acme/shop/_build/results?buildId=88"},
		{"azure without id", map[string]string{"TF_BUILD": "True", "SYSTEM_COLLECTIONURI": "https://dev.azure.com/acme/"}, ""},
		{"bitbucket", map[string]string{"BITBUCKET_BUILD_NUMBER": "7", "BITBUCKET_GIT_HTTP_ORIGIN": "http://bitbucket.org/a/b"},
			"http://bitbucket.org/a/b/pipelines/results/7"},
	} {
		got := Detect(func(k string) string { return c.env[k] }).RunURL
		if got != c.want {
			t.Errorf("%s: RunURL %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDetectScheduled(t *testing.T) {
	for _, c := range []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"github schedule", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_EVENT_NAME": "schedule", "GITHUB_REF": "refs/heads/main"}, true},
		{"github push", map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_EVENT_NAME": "push", "GITHUB_REF": "refs/heads/main"}, false},
		{"forgejo schedule", map[string]string{"FORGEJO_ACTIONS": "true", "GITHUB_EVENT_NAME": "schedule"}, true},
		{"gitlab schedule", map[string]string{"GITLAB_CI": "true", "CI_PIPELINE_SOURCE": "schedule"}, true},
		{"gitlab push", map[string]string{"GITLAB_CI": "true", "CI_PIPELINE_SOURCE": "push"}, false},
		{"local", map[string]string{"GITHUB_EVENT_NAME": "schedule"}, false},
	} {
		if got := Detect(func(k string) string { return c.env[k] }).Scheduled; got != c.want {
			t.Errorf("%s: Scheduled %v", c.name, got)
		}
	}
}
