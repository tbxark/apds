package main

import (
	"os"

	"github.com/tbxark/apds/internal/pkg/app"
)

func main() {
	// "backup" needs only the config file, not a running server, so it is
	// handled before the server's own flag parsing.
	if len(os.Args) > 1 && os.Args[1] == "backup" {
		os.Exit(runBackup(os.Args[2:], os.Stdout, os.Stderr))
	}
	app.Execute(NewApplication)
}
