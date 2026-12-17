package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/tbxark/apds/internal/pkg/access"
	"golang.org/x/term"
)

// stdin is replaced in tests.
var stdin io.Reader = os.Stdin

const hashPasswordUsage = "usage: apds hash-password [--generate]"

// cmdHashPassword prints the bcrypt hash for distribution.admin.password_hash.
// The hash goes to stdout; prompts and a generated password go to stderr.
func cmdHashPassword(args []string, stdout, stderr io.Writer) int {
	generate := false
	for _, arg := range args {
		if arg != "--generate" && arg != "-g" {
			outln(stderr, hashPasswordUsage)
			return exitUsage
		}
		generate = true
	}
	var password string
	if generate {
		password = access.GeneratePassword()
		outln(stderr, "generated password:", password)
	} else {
		var err error
		if password, err = readPassword(stderr); err != nil {
			outln(stderr, err)
			return exitUsage
		}
	}
	hash, err := access.HashAdminPassword(password)
	if err != nil {
		outln(stderr, err)
		return exitUsage
	}
	outln(stdout, hash)
	return exitOK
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
