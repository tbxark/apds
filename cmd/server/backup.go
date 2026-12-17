package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"github.com/tbxark/apds/internal/backup"
	"github.com/tbxark/apds/internal/config"
)

const backupUsage = `Usage: server backup --config FILE --to DIR

Copy the database and the stored packages named in the server config into DIR.
The server may keep running: the database is read through a consistent
snapshot and packages are copied as they are. Run it again into the same DIR
to refresh it; only new packages are copied. Files in DIR are private to the
current user because the database holds password hashes and webhook secrets.

Exit status is 0 on success, 1 if the backup is incomplete or fails, and 2 for
a usage error. See "Backup and upgrade" in the README for restoring.
`

// runBackup is the "backup" subcommand and returns the process exit status.
func runBackup(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("backup", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = fmt.Fprint(stderr, backupUsage) }
	configPath := flags.String("config", "", "server config file (required)")
	dest := flags.String("to", "", "directory to write the backup to (required)")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *configPath == "" || *dest == "" || flags.NArg() > 0 {
		flags.Usage()
		return 2
	}
	conf, err := config.NewConfig(*configPath)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "config:", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	result, err := backup.Run(ctx, backup.Options{
		DatabasePath: conf.Distribution.Database.Path,
		StorageRoot:  conf.Distribution.Storage.RootDir,
		Dest:         *dest,
		Version:      config.BuildVersion,
	})
	if err != nil {
		_, _ = fmt.Fprintln(stderr, "backup failed:", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "backup complete: %s\n  database: %d bytes\n  packages: %d copied (%d bytes), %d already present\n  verified: %d files of published builds\n",
		*dest, result.DatabaseBytes, result.FilesCopied, result.BytesCopied, result.FilesSkipped, result.ReadyKeys)
	return 0
}
