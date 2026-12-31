package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

// Version is set at build time with -ldflags "-X .../internal/cli.Version=...".
var Version = "dev"

const usage = `patchpilot registers React Native store builds and signs updates with PatchPilot.

Usage:
  patchpilot login --api-url <url> [--token-stdin]   save and check an API token
  patchpilot logout                                  forget the saved token
  patchpilot init --app <slug> [--dir <path>]        link a project to an app
  patchpilot doctor [--dir <path>]                   check credentials and the project
  patchpilot release register --platform <android|ios> --version <v> --build <n>
                              [--variant <name>] [--dir <path>]
  patchpilot embed --platform <android|ios> --delivery-url <url> [--channel <name>]
                                                     register this build's runtime, write the SDK's embedded config
  patchpilot bundle --platform <android|ios>         build Hermes bytecode, assets and the composed source map for an update
  patchpilot status [--dir <path>]                   show the app and recent releases
  patchpilot keys generate --out <file>              make a P-256 signing key (kept on this machine)
  patchpilot keys show --key <file>                  print a key's ID
  patchpilot root create|push|pull ...               build, upload or fetch the app's trust root
  patchpilot sign --type <root|content> --key <file> --in <file> --out <file>
                                                     sign locally (add signatures to an envelope)
  patchpilot update create --platform <android|ios> --bundle <file> [--assets <dir>] [--key <file>]
                                                     upload files, draft an update, optionally sign it
  patchpilot update sign <update id> --key <file>    sign a draft
  patchpilot deploy create|list|step|sign|pause|resume ...
                                                     deploy a signed update or data revision and sign each rollout step
  patchpilot data schema|pull|push|sign|resource|embed ...  remote config, feature flags and resources (signed with the content key)
  patchpilot monitor embed --platform <android|ios> --ingest-url <url>
                                                     write PatchPilotMonitor.embedded.json for app monitoring
  patchpilot symbols upload --platform <android|ios> --bundle <file> --map <file> [--app-version <v>]
                                                     upload a store build's JavaScript source map for readable stacks
  patchpilot symbols upload --r8 <mapping.txt> --app-build <versionCode> | --native <file>...
                                                     upload an Android R8 mapping, or native line tables from unstripped files
  patchpilot symbols check --platform <android|ios> --bundle <file>
                                                     exit 0 when the bundle has a ready source map, 3 when not
  patchpilot ui validate <screen.json>...            check UI screens (ui-v1) before adding them as resources
  patchpilot store upload|promote|submit|rollout|status ...
                                                     Google Play and App Store releases with your own store key
  patchpilot mcp [--console-url <url>]               serve read and draft tools to an AI agent over stdio (MCP);
                                                     it never signs, publishes or approves
  patchpilot version

In CI, set PATCHPILOT_API_URL and PATCHPILOT_TOKEN instead of running login.
`

// errUsage means the command line itself was wrong; the exit code is 2.
var errUsage = errors.New("usage")

// Run executes one command and returns the process exit code.
func Run(ctx context.Context, args []string, env Env) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprint(env.Stdout, usage)
		return 0
	}
	commands := map[string]func(context.Context, []string, Env) error{
		"login": login, "logout": logout, "init": initProject, "doctor": doctor, "status": status, "release": release,
		"keys": keys, "root": root, "sign": sign, "update": update, "deploy": deploy, "data": data, "monitor": monitor, "embed": embed, "bundle": bundle, "store": store, "symbols": symbols, "mcp": mcpCommand, "ui": ui,
		"version": func(context.Context, []string, Env) error {
			fmt.Fprintf(env.Stdout, "patchpilot %s (fingerprint schema %d, React Native %s.x)\n", Version, fingerprint.Schema, fingerprint.SupportedLine)
			return nil
		},
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(env.Stderr, "patchpilot: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
	err := cmd(ctx, args[1:], env)
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage), errors.Is(err, flag.ErrHelp):
		return 2
	case errors.Is(err, errApprovalPending), errors.Is(err, errSymbolsMissing):
		return 3
	default:
		fmt.Fprintf(env.Stderr, "patchpilot: %v\n", err)
		return 1
	}
}

// flags is a FlagSet that reports errors on env.Stderr and returns errUsage.
func flags(name string, env Env) *flag.FlagSet {
	fs := flag.NewFlagSet("patchpilot "+name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	return fs
}

func parse(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return errUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(fs.Output(), "unexpected argument %q\n", fs.Arg(0))
		return errUsage
	}
	return nil
}

// required reports a missing flag as a usage error.
func required(fs *flag.FlagSet, values map[string]string) error {
	for name, v := range values {
		if v == "" {
			fmt.Fprintf(fs.Output(), "--%s is required\n", name)
			fs.Usage()
			return errUsage
		}
	}
	return nil
}
