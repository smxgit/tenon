package localca

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Command is one program run to change a trust store.
type Command struct {
	Args []string
	// Sudo marks commands that need administrator rights.
	Sudo bool
}

func (c Command) String() string {
	s := ""
	if c.Sudo {
		s = "sudo "
	}
	for i, a := range c.Args {
		if i > 0 {
			s += " "
		}
		s += a
	}
	return s
}

// linuxStores are the anchor directories of the common distributions and
// the command that rebuilds the bundle after a change.
var linuxStores = []struct {
	dir, file string
	update    []string
}{
	{"/usr/local/share/ca-certificates", "tenon-local-ca.crt", []string{"update-ca-certificates"}},           // Debian, Ubuntu, Alpine
	{"/etc/pki/ca-trust/source/anchors", "tenon-local-ca.pem", []string{"update-ca-trust", "extract"}},       // Fedora, RHEL
	{"/etc/ca-certificates/trust-source/anchors", "tenon-local-ca.crt", []string{"trust", "extract-compat"}}, // Arch
	{"/usr/share/pki/trust/anchors", "tenon-local-ca.pem", []string{"update-ca-certificates"}},               // openSUSE
}

// ErrUnsupported is returned for a system whose trust store Tenon does
// not know: install the certificate by hand.
var ErrUnsupported = errors.New("localca: this system's trust store is not supported; add the CA certificate to it by hand")

// InstallCommands returns what adds the CA to the system trust store of
// goos. exists tells whether a path exists (os.Stat in real use).
func (ca *CA) InstallCommands(goos string, exists func(string) bool) ([]Command, error) {
	cert := ca.CertPath()
	switch goos {
	case "darwin":
		// The login keychain: no administrator rights; macOS asks for the
		// user's password to change trust settings.
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		return []Command{{Args: []string{"security", "add-trusted-cert", "-r", "trustRoot", "-k",
			filepath.Join(home, "Library", "Keychains", "login.keychain-db"), cert}}}, nil
	case "windows":
		return []Command{{Args: []string{"certutil", "-addstore", "-user", "Root", cert}}}, nil
	case "linux":
		for _, s := range linuxStores {
			if exists(s.dir) {
				return []Command{
					{Args: []string{"cp", cert, filepath.Join(s.dir, s.file)}, Sudo: true},
					{Args: s.update, Sudo: true},
				}, nil
			}
		}
	}
	return nil, fmt.Errorf("%w (%s)", ErrUnsupported, goos)
}

// UninstallCommands returns what removes the CA from the trust store.
func (ca *CA) UninstallCommands(goos string, exists func(string) bool) ([]Command, error) {
	switch goos {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		return []Command{{Args: []string{"security", "delete-certificate", "-Z", ca.SHA1(),
			filepath.Join(home, "Library", "Keychains", "login.keychain-db")}}}, nil
	case "windows":
		return []Command{{Args: []string{"certutil", "-delstore", "-user", "Root", ca.Cert.SerialNumber.Text(16)}}}, nil
	case "linux":
		for _, s := range linuxStores {
			if exists(filepath.Join(s.dir, s.file)) {
				return []Command{
					{Args: []string{"rm", filepath.Join(s.dir, s.file)}, Sudo: true},
					{Args: s.update, Sudo: true},
				}, nil
			}
		}
		return nil, nil // not installed
	}
	return nil, fmt.Errorf("%w (%s)", ErrUnsupported, goos)
}
