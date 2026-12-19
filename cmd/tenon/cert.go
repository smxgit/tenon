package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/smxgit/tenon/internal/localca"
)

const certUsage = `Usage: tenon cert <install|uninstall|path> [options]

install    create the local CA if needed and add it to the system trust store
uninstall  remove the local CA from the system trust store (the files stay)
path       print the CA directory

The local CA signs the certificates of server.tls.mode local. It can only
sign for localhost, .test, .internal, .lan, home.arpa, private addresses,
and the domains given with -domain when it is created.
Firefox and Java keep their own trust stores: add rootCA.pem there by hand.
`

// stringList is a repeatable flag.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

func certCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 || isHelp(args[0]) {
		fmt.Fprint(stderr, certUsage)
		return flag.ErrHelp
	}
	fs := flag.NewFlagSet("cert "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	defDir, _ := localca.DefaultDir()
	dir := fs.String("dir", defDir, "CA directory")
	yes := fs.Bool("yes", false, "do not ask for confirmation")
	dry := fs.Bool("dry-run", false, "print the commands without running them")
	var domains stringList
	if args[0] == "install" {
		fs.Var(&domains, "domain", "extra domain the CA may sign for (repeatable; only when creating the CA)")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }

	switch args[0] {
	case "path":
		fmt.Fprintln(stdout, *dir)
		return nil
	case "install":
		ca, err := localca.Load(*dir)
		switch {
		case errors.Is(err, localca.ErrNoCA):
			if *dry {
				fmt.Fprintf(stdout, "would create a local CA in %s\n", *dir)
				return nil
			}
			if ca, err = localca.Create(*dir, domains); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "created the local CA %q in %s\n", ca.Cert.Subject.CommonName, *dir)
		case err != nil:
			return err
		case len(domains) > 0:
			return fmt.Errorf("the CA in %s exists: -domain only applies when creating it", *dir)
		}
		cmds, err := ca.InstallCommands(runtime.GOOS, exists)
		if err != nil {
			return fmt.Errorf("%w: %s", err, ca.CertPath())
		}
		return runCommands(ctx, "add the CA to the system trust store", cmds, *yes, *dry, stdin, stdout, stderr)
	case "uninstall":
		ca, err := localca.Load(*dir)
		if err != nil {
			return err
		}
		cmds, err := ca.UninstallCommands(runtime.GOOS, exists)
		if err != nil {
			return err
		}
		if len(cmds) == 0 {
			fmt.Fprintln(stdout, "the CA is not in the system trust store")
			return nil
		}
		return runCommands(ctx, "remove the CA from the system trust store", cmds, *yes, *dry, stdin, stdout, stderr)
	}
	fmt.Fprint(stderr, certUsage)
	return fmt.Errorf("unknown cert command %q", args[0])
}

// runCommands shows what will run, asks, and runs it with the terminal
// attached (sudo and the macOS password prompt need it).
func runCommands(ctx context.Context, what string, cmds []localca.Command, yes, dry bool, stdin io.Reader, stdout, stderr io.Writer) error {
	fmt.Fprintf(stdout, "To %s, tenon will run:\n", what)
	for _, c := range cmds {
		fmt.Fprintf(stdout, "  %s\n", c)
	}
	if dry {
		return nil
	}
	if !yes {
		fmt.Fprint(stdout, "Continue? [y/N] ")
		line, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			return errors.New("cancelled")
		}
	}
	for _, c := range cmds {
		args := c.Args
		if c.Sudo && os.Geteuid() != 0 {
			args = append([]string{"sudo"}, args...)
		}
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, stdout, stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", c, err)
		}
	}
	fmt.Fprintln(stdout, "done")
	return nil
}
