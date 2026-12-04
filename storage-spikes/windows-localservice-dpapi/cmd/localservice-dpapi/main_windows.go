//go:build windows

package main

import (
	"flag"
	"fmt"
	"os"

	"golang.org/x/sys/windows/svc"

	"github.com/DarthCeltic/brain-housing-group/storage-spikes/windows-localservice-dpapi/internal/runner"
)

func main() {
	if len(os.Args) < 2 {
		fail("expected --service or --qualify")
	}
	switch os.Args[1] {
	case "--service":
		serviceMain(os.Args[2:])
	case "--qualify":
		qualifyMain(os.Args[2:])
	case "--same-user-peer-probe":
		if err := runner.RunSameUserPeerProcessProbe(os.Stdin, os.Stdout); err != nil {
			fail("same-user peer-process probe failed: " + err.Error())
		}
	default:
		fail("unknown command")
	}
}

func serviceMain(args []string) {
	flags := flag.NewFlagSet("service", flag.ExitOnError)
	stateDir := flags.String("state-dir", "", "synthetic spike state directory")
	serviceName := flags.String("service-name", "", "ephemeral SCM service name")
	if err := flags.Parse(args); err != nil {
		fail("parse service arguments")
	}
	if *stateDir == "" || *serviceName == "" {
		fail("service requires state directory and name")
	}
	if err := svc.Run(*serviceName, &runner.ServiceHandler{StateDir: *stateDir}); err != nil {
		fail("run SCM service")
	}
}

func qualifyMain(args []string) {
	flags := flag.NewFlagSet("qualify", flag.ExitOnError)
	stateDir := flags.String("state-dir", "", "unique temporary state directory")
	evidenceDir := flags.String("evidence-dir", "", "nonsecret evidence output directory")
	if err := flags.Parse(args); err != nil {
		fail("parse qualification arguments")
	}
	if *stateDir == "" || *evidenceDir == "" {
		fail("qualification requires state and evidence directories")
	}
	if err := runner.Qualify(*stateDir, *evidenceDir); err != nil {
		fail("qualification failed")
	}
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
