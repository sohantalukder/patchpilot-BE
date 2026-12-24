// Command patchpilot is the PatchPilot CLI (P3, ADR-0012). It registers React
// Native store builds and their runtime fingerprints with the customer API.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/sohantalukder/patchpilot/internal/cli"
)

func main() {
	env, err := cli.OSEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "patchpilot:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], env)
	stop()
	os.Exit(code)
}
