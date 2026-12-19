// Package pkg writes deb, rpm and apk packages of a linux binary, byte by
// byte and the same from the same commit: the binary in /usr/bin, an
// environment file in /etc/<name>, a system user and /var/lib/<name> as
// its working directory, and a service.
package pkg

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/release"
)

// Meta describes a package.
type Meta struct {
	// Name names the binary; the package, its user and its directories
	// use it lowercased, with '_' as '-'.
	Name string
	// Version is the release tag, such as v1.2.0.
	Version string
	Target  project.Target
	// Maintainer, Description, License and Homepage are the package's
	// metadata.
	Maintainer, Description, License, Homepage string
	// Service installs a systemd unit (an OpenRC script in the apk).
	Service bool
	// Mtime is the only time written.
	Mtime time.Time
}

// Package is the name of the package, of its system user and of its
// directories.
func (m Meta) Package() string {
	return strings.ReplaceAll(strings.ToLower(m.Name), "_", "-")
}

// Arch is the name of a target's architecture in a package format; false
// for a target that format has no packages for.
func Arch(format string, t project.Target) (string, bool) {
	if t.OS != "linux" {
		return "", false
	}
	key := t.Arch
	if t.Arch == "arm" {
		if t.Variant != "v7" {
			return "", false
		}
		key = "arm/v7"
	}
	arches := map[string][3]string{
		"amd64":  {"amd64", "x86_64", "x86_64"},
		"arm64":  {"arm64", "aarch64", "aarch64"},
		"arm/v7": {"armhf", "armv7hl", "armv7"},
		"386":    {"i386", "i686", "x86"},
	}
	a, ok := arches[key]
	if !ok {
		return "", false
	}
	switch format {
	case "deb":
		return a[0], true
	case "rpm":
		return a[1], true
	case "apk":
		return a[2], true
	}
	return "", false
}

var (
	coreVersion = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	preRelease  = regexp.MustCompile(`^[0-9A-Za-z.-]+$`)
	apkPre      = regexp.MustCompile(`^(alpha|beta|pre|rc)\.?([0-9]*)$`)
)

// Version is a release tag as a package version, sorted the way the
// format sorts: v1.2.0-rc.1 is 1.2.0~rc.1 for deb and rpm, 1.2.0_rc1 for
// apk, all before 1.2.0. Build metadata (+x) is refused.
func Version(format, tag string) (string, error) {
	v, ok := strings.CutPrefix(tag, "v")
	if !ok {
		return "", fmt.Errorf("version %q: want a tag such as v1.2.0", tag)
	}
	if strings.Contains(v, "+") {
		return "", fmt.Errorf("version %s: packages cannot carry build metadata (+...)", tag)
	}
	core, pre, hasPre := strings.Cut(v, "-")
	if !coreVersion.MatchString(core) || hasPre && !preRelease.MatchString(pre) {
		return "", fmt.Errorf("version %q: want a tag such as v1.2.0 or v1.2.0-rc.1", tag)
	}
	if !hasPre {
		return core, nil
	}
	if format != "apk" {
		return core + "~" + strings.ReplaceAll(pre, "-", "."), nil
	}
	m := apkPre.FindStringSubmatch(pre)
	if m == nil {
		return "", fmt.Errorf("version %s: apk versions take only alpha, beta, pre and rc pre-releases", tag)
	}
	return core + "_" + m[1] + m[2], nil
}

// FileName is the name of a package file.
func FileName(format string, m Meta, version, arch string) string {
	switch format {
	case "deb":
		return fmt.Sprintf("%s_%s_%s.deb", m.Package(), version, arch)
	case "rpm":
		return fmt.Sprintf("%s-%s-1.%s.rpm", m.Package(), version, arch)
	}
	return fmt.Sprintf("%s-%s-r0.%s.apk", m.Package(), version, arch)
}

// envPath is the environment file: the one configuration file of the
// package, kept on upgrades.
func envPath(m Meta) string { return "etc/" + m.Package() + "/" + m.Package() + ".env" }

// Contents are the files of a package, without the parent directories
// that other packages own. format decides the service file: a systemd
// unit for deb and rpm, an OpenRC script for apk.
func Contents(m Meta, format string, binary []byte) []release.File {
	p := m.Package()
	files := []release.File{
		{Name: "usr/bin/" + m.Name, Mode: 0o755, Data: binary},
		{Name: "etc/" + p, Mode: 0o755 | dirMode},
		{Name: envPath(m), Mode: 0o640, Data: EnvFile(m)},
		{Name: "var/lib/" + p, Mode: 0o750 | dirMode},
	}
	if m.Service {
		if format == "apk" {
			files = append(files, release.File{Name: "etc/init.d/" + p, Mode: 0o755, Data: OpenRC(m)})
		} else {
			files = append(files, release.File{Name: "usr/lib/systemd/system/" + p + ".service", Mode: 0o644, Data: Unit(m, "/usr/bin/"+m.Name)})
		}
	}
	return files
}

// EnvFile is /etc/<name>/<name>.env: the environment of the service.
func EnvFile(m Meta) []byte {
	p := m.Package()
	return fmt.Appendf(nil, `# Environment of %[1]s, read by its service (systemd EnvironmentFile,
# OpenRC). Upgrades keep this file. It holds secrets: it is readable by
# root and the %[1]s group only.
#
# Each configuration key of the application is a TENON_ variable:
# server.addr is TENON_SERVER_ADDR. Quote values with "...".
TENON_PROFILE=prod
# TENON_SERVER_ADDR=":8080"
# TENON_DATASOURCE_URL="postgres://%[1]s:PASSWORD@localhost:5432/%[1]s"
`, p)
}

// Unit is a hardened systemd unit that runs binPath as the package user.
func Unit(m Meta, binPath string) []byte {
	p := m.Package()
	var doc string
	if m.Homepage != "" {
		doc = "Documentation=" + m.Homepage + "\n"
	}
	return fmt.Appendf(nil, `[Unit]
Description=%[2]s
%[3]sAfter=network-online.target
Wants=network-online.target

[Service]
Type=exec
User=%[1]s
Group=%[1]s
WorkingDirectory=/var/lib/%[1]s
Environment=TENON_PROFILE=prod
EnvironmentFile=-/etc/%[1]s/%[1]s.env
ExecStart=%[4]s
Restart=on-failure
# Longer than server.shutdown at worst: drain-delay plus twice the timeout.
TimeoutStopSec=70

NoNewPrivileges=yes
ProtectSystem=strict
ReadWritePaths=/var/lib/%[1]s
ProtectHome=yes
PrivateTmp=yes
PrivateDevices=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectKernelLogs=yes
ProtectControlGroups=yes
ProtectClock=yes
ProtectHostname=yes
RestrictNamespaces=yes
RestrictRealtime=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryDenyWriteExecute=yes
CapabilityBoundingSet=
SystemCallArchitectures=native
SystemCallFilter=@system-service
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX

[Install]
WantedBy=multi-user.target
`, p, oneLine(m.Description), doc, binPath)
}

// OpenRC is the service script of the apk.
func OpenRC(m Meta) []byte {
	p := m.Package()
	return fmt.Appendf(nil, `#!/sbin/openrc-run
name=%[1]q
description=%[2]q
command="/usr/bin/%[3]s"
command_user="%[1]s:%[1]s"
directory="/var/lib/%[1]s"
supervisor=supervise-daemon
# Longer than server.shutdown at worst: drain-delay plus twice the timeout.
retry="TERM/70/KILL/5"

depend() {
	need net
}

start_pre() {
	export TENON_PROFILE=prod
	if [ -f /etc/%[1]s/%[1]s.env ]; then
		set -a
		. /etc/%[1]s/%[1]s.env
		set +a
	fi
}
`, p, oneLine(m.Description), m.Name)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Scripts are the maintainer scripts of a format, by their name in the
// package: they create the system user before installation, give it its
// directory and environment file, and stop the service on removal. The
// service is not enabled: it needs its configuration first.
func Scripts(m Meta, format string) map[string][]byte {
	p := m.Package()
	own := fmt.Sprintf(`chown %[1]s:%[1]s /var/lib/%[1]s
chgrp %[1]s /etc/%[1]s/%[1]s.env
chmod 0640 /etc/%[1]s/%[1]s.env
`, p)
	if format == "apk" {
		return map[string][]byte{
			".pre-install": fmt.Appendf(nil, `#!/bin/sh
addgroup -S %[1]s 2>/dev/null
adduser -S -D -H -h /var/lib/%[1]s -s /sbin/nologin -G %[1]s -g %[1]s %[1]s 2>/dev/null
exit 0
`, p),
			".post-install": []byte("#!/bin/sh\n" + own + "exit 0\n"),
			// apk resets the owner of /var/lib/<name> on upgrades.
			".post-upgrade": fmt.Appendf(nil, "#!/bin/sh\n%src-service %s --ifstarted restart 2>/dev/null\nexit 0\n", own, p),
			".pre-deinstall": fmt.Appendf(nil, `#!/bin/sh
rc-service %[1]s stop 2>/dev/null
rc-update del %[1]s 2>/dev/null
exit 0
`, p),
		}
	}
	user := fmt.Sprintf(`#!/bin/sh
set -e
if ! getent group %[1]s >/dev/null; then
	groupadd --system %[1]s
fi
if ! getent passwd %[1]s >/dev/null; then
	useradd --system --gid %[1]s --home-dir /var/lib/%[1]s --no-create-home --shell /usr/sbin/nologin --comment %[1]s %[1]s
fi
`, p)
	// upgraded tells an upgrade from an installation: deb configure
	// gets the previous version, rpm the number of installed versions.
	upgraded := `[ "$1" = configure ] && [ -n "$2" ]`
	if format == "rpm" {
		upgraded = `[ "$1" -ge 2 ]`
	}
	post := "#!/bin/sh\nset -e\n" + own + "if [ -d /run/systemd/system ]; then\n\tsystemctl daemon-reload\n" +
		"\tif " + upgraded + "; then\n\t\tsystemctl try-restart " + p + ".service || true\n\tfi\nfi\n"
	stop := fmt.Sprintf("\tif [ -d /run/systemd/system ]; then\n\t\tsystemctl disable --now %s.service || true\n\tfi\n", p)
	if format == "rpm" {
		return map[string][]byte{
			"prein":  []byte(user),
			"postin": []byte(post),
			"preun":  []byte("#!/bin/sh\nif [ \"$1\" -eq 0 ]; then\n" + stop + "fi\n"),
		}
	}
	return map[string][]byte{
		"preinst":  []byte(user),
		"postinst": []byte(post),
		"prerm":    []byte("#!/bin/sh\nset -e\nif [ \"$1\" = remove ]; then\n" + stop + "fi\n"),
	}
}
