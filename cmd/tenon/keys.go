package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/smxgit/tenon/internal/sign"
)

const (
	keyFile  = "tenon.key"
	ringFile = "tenon.pub"
)

func keysCmd(args []string, stdout, stderr io.Writer) error {
	usage := func() {
		fmt.Fprint(stderr, `Usage: tenon keys generate|rotate [--dir .]

generate writes the project's signing key: tenon.key (private, mode
0600, added to .gitignore) and tenon.pub (the public keyring, to commit).
rotate retires the keys of tenon.pub and adds a new one, written to
tenon.key: move the previous tenon.key away first.
`)
	}
	if len(args) == 0 || (args[0] != "generate" && args[0] != "rotate") {
		usage()
		return flag.ErrHelp
	}
	fs := flag.NewFlagSet("tenon keys "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the repository root, where tenon.key and tenon.pub go")
	fs.Usage = usage
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("tenon keys: unexpected argument %q", fs.Arg(0))
	}
	if args[0] == "generate" {
		return keysGenerate(*dir, stdout)
	}
	return keysRotate(*dir, time.Now(), stdout)
}

func keysGenerate(dir string, stdout io.Writer) error {
	for _, f := range []string{keyFile, ringFile} {
		if _, err := os.Lstat(filepath.Join(dir, f)); err == nil {
			return fmt.Errorf("%s exists: tenon keys generate never replaces a key (tenon keys rotate adds one)", filepath.Join(dir, f))
		}
	}
	k, err := writeNewKey(dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ringFile), sign.Ring{k.Public()}.Marshal(), 0o644); err != nil {
		return err
	}
	if err := ignoreKey(dir); err != nil {
		return err
	}
	fmt.Fprintf(stdout, `wrote %s (private) and %s, key %s

Next:
  1. commit %s, and add to tenon.yaml:
       release: { signing: { public-key: tenon.pub } }
  2. store the content of %s as the RELEASE_SIGNING_KEY secret of your
     CI, for tag pipelines only, and keep a copy offline;
  3. delete %s from this machine.
`, keyFile, ringFile, k.ID, ringFile, keyFile, keyFile)
	return nil
}

func keysRotate(dir string, now time.Time, stdout io.Writer) error {
	if _, err := os.Lstat(filepath.Join(dir, keyFile)); err == nil {
		return fmt.Errorf("%s exists: move it away; it is the retired key", filepath.Join(dir, keyFile))
	}
	b, err := os.ReadFile(filepath.Join(dir, ringFile))
	if err != nil {
		return fmt.Errorf("tenon keys rotate adds a key to %s: %w", ringFile, err)
	}
	ring, err := sign.ParseRing(b)
	if err != nil {
		return err
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i := range ring {
		if ring[i].Retired.IsZero() {
			ring[i].Retired = day
		}
	}
	k, err := writeNewKey(dir)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ringFile), append(ring, k.Public()).Marshal(), 0o644); err != nil {
		return err
	}
	if err := ignoreKey(dir); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "retired the previous keys on %s; wrote %s, key %s, and updated %s\nCommit %s, replace the RELEASE_SIGNING_KEY secret, then delete %s here.\n",
		day.Format(time.DateOnly), keyFile, k.ID, ringFile, ringFile, keyFile)
	return nil
}

// writeNewKey writes a new tenon.key, which must not exist, with mode 0600.
func writeNewKey(dir string) (*sign.PrivateKey, error) {
	k, err := sign.Generate()
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, keyFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, err
	}
	_, werr := f.Write(k.Marshal())
	return k, errors.Join(werr, f.Close())
}

// ignoreKey adds tenon.key to the .gitignore of dir.
func ignoreKey(dir string) error {
	path := filepath.Join(dir, ".gitignore")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, l := range bytes.Split(b, []byte("\n")) {
		if s := string(bytes.TrimSpace(l)); s == keyFile || s == "/"+keyFile {
			return nil
		}
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	return os.WriteFile(path, append(b, keyFile+"\n"...), 0o644)
}
