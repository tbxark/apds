package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/tbxark/apds/internal/pkg/access"
	"golang.org/x/term"
)

// stdin is replaced in tests.
var stdin io.Reader = os.Stdin

const hashPasswordLong = `Print the bcrypt hash to put in distribution.admin.password_hash in the server
config file. It needs no server, token or config file.

Without --generate the password is read from the terminal (prompted twice) or,
when stdin is not a terminal, from the first line of stdin, so it never has to
appear on a command line:

  printf '%s\n' "$PASSWORD" | apds hash-password

With --generate a random password is created and written to stderr; save it
then, because only the hash is kept.

Only the hash is written to stdout. Prompts and the generated password go to
stderr. Exit status is 0 on success and 2 if the password is rejected.`

func newHashPasswordCmd() *cobra.Command {
	var generate bool
	cmd := &cobra.Command{
		Use:   "hash-password",
		Short: "Print the bcrypt hash for the server's admin password",
		Long:  hashPasswordLong,
		Example: `  apds hash-password
  apds hash-password --generate
  printf '%s\n' "$PASSWORD" | apds hash-password`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageError(cmd, "hash-password takes no arguments; the password is read from the terminal or stdin")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return hashPassword(cmd, generate)
		},
	}
	cmd.Flags().BoolVarP(&generate, "generate", "g", false, "generate a random password, print it on stderr, and hash it")
	return cmd
}

func hashPassword(cmd *cobra.Command, generate bool) error {
	stdout, stderr := cmd.OutOrStdout(), cmd.ErrOrStderr()
	var password string
	if generate {
		password = access.GeneratePassword()
		outln(stderr, "generated password:", password)
	} else {
		var err error
		if password, err = readPassword(stderr); err != nil {
			return &cliError{code: exitUsage, err: err}
		}
	}
	hash, err := access.HashAdminPassword(password)
	if err != nil {
		return &cliError{code: exitUsage, err: err}
	}
	outln(stdout, hash)
	return nil
}

// readPassword prompts twice on a terminal and reads one line otherwise, so
// the password never has to appear on the command line.
func readPassword(stderr io.Writer) (string, error) {
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fd := int(f.Fd())
		outf(stderr, "Password: ")
		first, err := term.ReadPassword(fd)
		outln(stderr)
		if err != nil {
			return "", err
		}
		outf(stderr, "Confirm password: ")
		second, err := term.ReadPassword(fd)
		outln(stderr)
		if err != nil {
			return "", err
		}
		if string(first) != string(second) {
			return "", errors.New("passwords do not match")
		}
		return string(first), nil
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", fmt.Errorf("read password from stdin: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}
