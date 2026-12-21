package main

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const healthLong = `Check that an APDS server answers on /healthz, which succeeds only when the
server can read its database and storage directory. It needs no token or config
file, so it also works as a container health check:

  apds health --server http://127.0.0.1:8899

Prints "ok" and exits 0 when the server is healthy. Exit status is 1 when it is
unreachable or unhealthy and 2 when no valid server URL is given.`

func newHealthCmd(g *globals) *cobra.Command {
	return &cobra.Command{
		Use:   "health",
		Short: "Check that the server is up",
		Long:  healthLong,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			server := strings.TrimSpace(cmp.Or(g.server, os.Getenv("APDS_SERVER")))
			if server == "" {
				return usageError(cmd, "server is not set: pass --server or set APDS_SERVER")
			}
			if err := validateServer(server); err != nil {
				return usageError(cmd, "%s", err)
			}
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(server, "/")+"/healthz", nil)
			if err != nil {
				return failure(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				return failure(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return failure(fmt.Errorf("server returned %d", resp.StatusCode))
			}
			outln(cmd.OutOrStdout(), "ok")
			return nil
		},
	}
}
