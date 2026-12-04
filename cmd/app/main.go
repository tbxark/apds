package main

import (
	"fmt"
	"os"

	// Uncomment to embed the Go IANA timezone database into the binary for
	// minimal or scratch containers without system tzdata.
	// _ "time/tzdata"

	"github.com/go-sphere/sphere/core/boot"
	"github.com/tbxark/apds/internal/pkg/app"
)

func main() {
	// sphere no longer sets the process timezone implicitly; this template
	// pins time.Local and TZ to boot.DefaultTimezone (Asia/Shanghai). Pass
	// another IANA zone to change it, or delete this block to keep the host
	// timezone. The lookup needs tzdata on the host or a time/tzdata import.
	if err := boot.InitTimezone(boot.DefaultTimezone); err != nil {
		fmt.Fprintf(os.Stderr, "Boot error: init timezone: %v\n", err)
		os.Exit(1)
	}
	app.Execute(NewApplication)
}
