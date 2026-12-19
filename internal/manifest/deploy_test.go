package manifest

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/yaml"
)

var allDeploy = []string{"kustomize", "helm", "compose", "systemd", "launchd"}

func TestDeploy(t *testing.T) {
	d := data()
	d.Migrations, d.Database = true, "postgres"
	files, err := Deploy(d, allDeploy)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range files {
		if strings.HasSuffix(name, ".yaml") && !strings.Contains(name, "/templates/") {
			if _, err := yaml.Parse(b); err != nil {
				t.Errorf("%s: %v\n%s", name, err, b)
			}
		}
	}
	for _, name := range []string{"kustomize/base/kustomization.yaml", "kustomize/base/deployment.yaml", "kustomize/base/service.yaml",
		"kustomize/base/pdb.yaml", "kustomize/base/hpa.yaml", "kustomize/overlays/dev/kustomization.yaml", "kustomize/overlays/dev/hpa.yaml",
		"kustomize/overlays/prod/kustomization.yaml", "helm/shop/Chart.yaml", "helm/shop/values.yaml", "helm/shop/.helmignore",
		"helm/shop/templates/deployment.yaml", "helm/shop/templates/_helpers.tpl", "compose.yaml", "systemd/shop.service",
		"launchd/com.github.acme.shop.plist"} {
		if files[name] == nil {
			t.Errorf("%s missing", name)
		}
	}
	dep := string(files["kustomize/base/deployment.yaml"])
	for _, want := range []string{"image: ghcr.io/acme/shop:v1.2.0", "runAsUser: 65532", "readOnlyRootFilesystem: true", "port: management",
		"path: /readyz", "automountServiceAccountToken: false", "enableServiceLinks: false", "name: migrate", "TENON_MIGRATE",
		"secretName: shop-secrets", "drop: [ALL]", "seccompProfile: { type: RuntimeDefault }"} {
		if !strings.Contains(dep, want) {
			t.Errorf("deployment lacks %q:\n%s", want, dep)
		}
	}
	if !strings.Contains(string(files["kustomize/overlays/prod/kustomization.yaml"]), "newTag: v1.2.0") {
		t.Error("prod overlay tag")
	}
	if c := string(files["helm/shop/Chart.yaml"]); !strings.Contains(c, "version: 1.2.0") || !strings.Contains(c, `appVersion: "1.2.0"`) {
		t.Errorf("Chart.yaml:\n%s", c)
	}
	if !strings.Contains(string(files["helm/shop/templates/deployment.yaml"]), "{{ .Values.image.repository }}") {
		t.Error("helm deployment does not use the values")
	}
	if v := string(files["helm/shop/values.yaml"]); !strings.Contains(v, "repository: ghcr.io/acme/shop") || !strings.Contains(v, `tag: "v1.2.0"`) {
		t.Errorf("values:\n%s", v)
	}
	compose := string(files["compose.yaml"])
	for _, want := range []string{"image: postgres:17", "TENON_MIGRATE: up", "service_completed_successfully", "user: \"65532:65532\"", "read_only: true"} {
		if !strings.Contains(compose, want) {
			t.Errorf("compose lacks %q:\n%s", want, compose)
		}
	}
	if u := string(files["systemd/shop.service"]); !strings.Contains(u, "ExecStart=/usr/local/bin/shop\n") || !strings.Contains(u, "useradd") {
		t.Errorf("unit:\n%s", u)
	}
	var plist struct {
		Dict struct {
			Keys    []string `xml:"key"`
			Strings []string `xml:"string"`
		} `xml:"dict"`
	}
	if err := xml.Unmarshal(files["launchd/com.github.acme.shop.plist"], &plist); err != nil || plist.Dict.Keys[0] != "Label" || plist.Dict.Strings[0] != "com.github.acme.shop" {
		t.Errorf("plist: %v %+v", err, plist)
	}

	d.Migrations, d.Database = false, ""
	files, err = Deploy(d, allDeploy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(files["kustomize/base/deployment.yaml"]), "migrate") || strings.Contains(string(files["compose.yaml"]), "postgres") ||
		strings.Contains(string(files["compose.yaml"]), "migrate") {
		t.Error("migrations or database without the project having them")
	}
	d.Database = "mysql"
	files, _ = Deploy(d, []string{"compose"})
	if !strings.Contains(string(files["compose.yaml"]), "image: mysql:8.4") {
		t.Errorf("mysql compose:\n%s", files["compose.yaml"])
	}
	d.Image = ""
	for _, k := range []string{"kustomize", "helm", "compose"} {
		if _, err := Deploy(d, []string{k}); err == nil || !strings.Contains(err.Error(), "image") {
			t.Errorf("%s without an image: %v", k, err)
		}
	}
	if _, err := Deploy(d, []string{"systemd", "launchd"}); err != nil {
		t.Errorf("systemd and launchd need no image: %v", err)
	}
}

func TestDeploySQLiteAndTmp(t *testing.T) {
	d := data()
	d.Migrations, d.Database = true, "sqlite"
	files, err := Deploy(d, []string{"kustomize", "helm", "compose"})
	if err != nil {
		t.Fatal(err)
	}
	dep := string(files["kustomize/base/deployment.yaml"])
	for _, want := range []string{"replicas: 1", "type: Recreate", "claimName: shop-data", "mountPath: /tmp"} {
		if !strings.Contains(dep, want) {
			t.Errorf("sqlite deployment lacks %q:\n%s", want, dep)
		}
	}
	if files["kustomize/base/pvc.yaml"] == nil || files["kustomize/base/hpa.yaml"] != nil || files["kustomize/overlays/dev/hpa.yaml"] != nil {
		t.Error("sqlite: want a PVC and no HPA")
	}
	if k := string(files["kustomize/base/kustomization.yaml"]); strings.Contains(k, "hpa.yaml") || !strings.Contains(k, "pvc.yaml") {
		t.Errorf("kustomization:\n%s", k)
	}
	v := string(files["helm/shop/values.yaml"])
	for _, want := range []string{"replicaCount: 1", "persistence:\n  enabled: true", "autoscaling:\n  enabled: false"} {
		if !strings.Contains(v, want) {
			t.Errorf("values lack %q:\n%s", want, v)
		}
	}
	if files["helm/shop/templates/pvc.yaml"] == nil {
		t.Error("helm pvc template")
	}
	if c := string(files["compose.yaml"]); !strings.Contains(c, "tmpfs: [/tmp]") || strings.Contains(c, "image: postgres") {
		t.Errorf("compose:\n%s", c)
	}
	d.Database = "postgres"
	files, _ = Deploy(d, []string{"kustomize", "helm"})
	if !strings.Contains(string(files["kustomize/base/deployment.yaml"]), "mountPath: /tmp") || files["kustomize/base/hpa.yaml"] == nil {
		t.Error("postgres deployment: /tmp or HPA")
	}
	if v := string(files["helm/shop/values.yaml"]); !strings.Contains(v, "autoscaling:\n  enabled: false") || !strings.Contains(v, "replicaCount: 2") {
		t.Errorf("values:\n%s", v)
	}
}

// The grace period covers the scaffolded shutdown at worst: drain-delay
// (5s) plus the timeout (30s) twice, for requests then components. The
// probes' port is set, not left to the application's configuration.
func TestDeployShutdownAndProbes(t *testing.T) {
	files, err := Deploy(data(), allDeploy)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kustomize/base/deployment.yaml", "helm/shop/templates/deployment.yaml"} {
		dep := string(files[name])
		if !strings.Contains(dep, "terminationGracePeriodSeconds: 70\n") || !strings.Contains(dep, "{ name: TENON_MANAGEMENT_ADDR, value: \":9090\" }") {
			t.Errorf("%s:\n%s", name, dep)
		}
	}
	if c := string(files["compose.yaml"]); !strings.Contains(c, "    stop_grace_period: 70s\n") {
		t.Errorf("compose:\n%s", c)
	}
	if l := string(files["launchd/com.github.acme.shop.plist"]); !strings.Contains(l, "<key>ExitTimeOut</key>\n\t<integer>70</integer>") {
		t.Errorf("launchd:\n%s", l)
	}
	if u := string(files["systemd/shop.service"]); !strings.Contains(u, "TimeoutStopSec=70\n") {
		t.Errorf("systemd:\n%s", u)
	}
}
