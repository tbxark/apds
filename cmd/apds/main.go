package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"
)

func outln(w io.Writer, args ...any) { _, _ = fmt.Fprintln(w, args...) }

func outf(w io.Writer, format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }

const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
	exitAuth  = 3
)

// cliError carries the process exit status of a failed command. hint, when
// set, is printed after the message to point at the relevant help page.
type cliError struct {
	code int
	err  error
	hint string
}

func (e *cliError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *cliError) Unwrap() error { return e.err }

// usageError reports a mistake in the arguments, flags or settings.
func usageError(cmd *cobra.Command, format string, args ...any) error {
	return &cliError{code: exitUsage, err: fmt.Errorf(format, args...), hint: helpHint(cmd)}
}

// failure reports a runtime error. Rejected credentials map to exitAuth.
func failure(err error) error {
	return &cliError{code: exitCode(err), err: err}
}

func helpHint(cmd *cobra.Command) string {
	return fmt.Sprintf("Run '%s --help' for usage.", cmd.CommandPath())
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run executes one CLI invocation and returns the process exit status.
func run(args []string, stdout, stderr io.Writer) int {
	if args == nil {
		args = []string{} // nil would make cobra fall back to os.Args
	}
	root := newRootCmd()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	executed, err := root.ExecuteC()
	if err == nil {
		return exitOK
	}
	failed, ok := errors.AsType[*cliError](err)
	if !ok {
		// Not raised by a command, so cobra rejected the command line.
		failed = &cliError{code: exitUsage, err: err, hint: helpHint(executed)}
	}
	if failed.err != nil {
		outln(stderr, failed.err)
	}
	if failed.hint != "" {
		outln(stderr, failed.hint)
	}
	return failed.code
}

const rootLong = `apds uploads iOS (.ipa) and Android (.apk) builds to an APDS distribution
server and prints the installation link. It is meant for terminals and CI jobs.

CONNECTION SETTINGS
  Commands that talk to the server resolve each setting from the first source
  that is set:

    server  --server URL       then  APDS_SERVER  then  "server" in the config file
    token   --token-file PATH  then  APDS_TOKEN   then  "token" in the config file
    config  --config PATH      then  APDS_CONFIG  then  $XDG_CONFIG_HOME/apds/config.json
                                                 or    ~/.config/apds/config.json

  The config file is JSON and may be absent:

    {"server": "https://apps.example.com", "token": "<upload token>"}

  The token is a project upload token that an administrator issues from the
  project page; it only works for that project. It is a secret, so there is
  deliberately no --token flag: use --token-file or APDS_TOKEN.

OUTPUT
  stdout carries only the result, so $(apds upload app.ipa) yields just the
  install URL. Progress and errors go to stderr. With --json, upload prints one
  JSON object instead: {"install_url": "...", "build": {...}}.

EXIT STATUS
  0  success
  1  failure: network error, the server rejected the request, or a local file
     could not be read
  2  usage error: bad flag or argument, or missing or invalid server/token
  3  the server refused the credentials (HTTP 401 or 403)`

const rootExample = `  # Upload a build; the install link is printed on stdout
  export APDS_SERVER=https://apps.example.com
  export APDS_TOKEN=<upload token>
  apds upload build/App.ipa

  # Same, with settings from flags and the result as JSON
  apds upload --server https://apps.example.com --token-file ./token --json build/app.apk

  # Generate the admin password hash for the server config
  apds hash-password --generate`

// buildVersion is stamped by `make` through -ldflags "-X main.buildVersion=...".
var buildVersion string

// version reports the stamped build version, or else the module version
// embedded by `go install ...@version`. It deliberately avoids internal/config,
// which would link the whole server.
func version() string {
	if buildVersion != "" {
		return buildVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "dev"
}

func newRootCmd() *cobra.Command {
	g := &globals{}
	root := &cobra.Command{
		Use:           "apds",
		Short:         "Upload iOS and Android builds to an APDS distribution server",
		Long:          rootLong,
		Example:       rootExample,
		Version:       version(),
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return nil
			}
			msg := fmt.Sprintf("unknown command %q for %q", args[0], cmd.CommandPath())
			if near := cmd.SuggestionsFor(args[0]); len(near) > 0 {
				msg += "\n\nDid you mean this?\n\t" + strings.Join(near, "\n\t")
			}
			return usageError(cmd, "%s", msg)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Running with no command is a usage error, but show what to do next.
			cmd.SetOut(cmd.ErrOrStderr())
			_ = cmd.Help()
			return &cliError{code: exitUsage}
		},
	}
	root.SuggestionsMinimumDistance = 2
	root.SetVersionTemplate("apds {{.Version}}\n")
	root.SetFlagErrorFunc(func(cmd *cobra.Command, err error) error {
		return usageError(cmd, "%s", err)
	})
	root.CompletionOptions.HiddenDefaultCmd = true

	flags := root.PersistentFlags()
	flags.StringVar(&g.server, "server", "", "APDS server base URL, e.g. https://apps.example.com (env APDS_SERVER)")
	flags.StringVar(&g.tokenFile, "token-file", "", "file holding the project upload token (env APDS_TOKEN holds the token itself)")
	flags.StringVar(&g.config, "config", "", "JSON config file with \"server\" and \"token\" (env APDS_CONFIG; default ~/.config/apds/config.json)")
	flags.BoolVar(&g.json, "json", false, "upload: print the build as JSON on stdout instead of the install URL")

	root.AddCommand(newUploadCmd(g), newHashPasswordCmd(), newHealthCmd(g))
	return root
}
