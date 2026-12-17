package main

import (
	"fmt"
	"io"
	"os"
)

func outln(w io.Writer, args ...any) { _, _ = fmt.Fprintln(w, args...) }

func outf(w io.Writer, format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }

const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
	exitAuth  = 3
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags, rest, err := parseGlobals(args)
	if err != nil {
		outln(stderr, err)
		return exitUsage
	}
	if len(rest) == 0 {
		outln(stderr, "usage: apds [--server URL] [--token-file PATH] [--config PATH] [--json] upload [--notes TEXT | --notes-file PATH] <file>\n       apds hash-password [--generate]")
		return exitUsage
	}
	if rest[0] == "hash-password" {
		return cmdHashPassword(rest[1:], stdout, stderr)
	}
	cfg, err := loadSettings(flags)
	if err != nil {
		outln(stderr, err)
		return exitUsage
	}
	switch rest[0] {
	case "upload":
		return cmdUpload(cfg, rest[1:], stdout, stderr)
	default:
		outf(stderr, "unknown command %q\n", rest[0])
		return exitUsage
	}
}
