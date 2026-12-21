package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"
)

type buildResponse struct {
	InstallURL string          `json:"install_url"`
	Build      json.RawMessage `json:"build"`
	Project    json.RawMessage `json:"project,omitempty"`
}

// maxNotesRunes matches the server's limit on release notes, checked before
// the package is sent so a long changelog fails fast.
const maxNotesRunes = 4000

const uploadLong = `Upload an .ipa or .apk to the APDS server and print its installation link.

The upload uses the project upload token, so the build is published to the
project that token belongs to. The server reads the platform and the app
identifier from the package and rejects it if they do not match that project.
The command asks the server for a one-time upload grant, sends the file, then
finalizes the build. If a step after the grant fails, the command cancels that
upload so it does not count against the token's pending uploads. Run the
command again to retry: every attempt requests a new grant.

Server and token come from flags, environment variables or the config file;
see 'apds --help' for the order. Release notes are optional and are shown with
the build on the install page.

On success the install URL is the only thing written to stdout (or, with
--json, one JSON object: {"install_url": "...", "build": {...},
"project": {...}}, where project.project_url is the project's stable
latest-version link). Progress and
errors go to stderr. Exit status is 0 on success, 1 on failure, 2 for bad
arguments or settings, and 3 when the server refuses the token.`

const uploadExample = `  apds upload build/App.ipa
  apds upload --notes "Fix login crash" build/app.apk
  apds upload --notes-file CHANGELOG.txt build/App.ipa

  # Capture the link in a script, with settings from the environment
  url=$(APDS_SERVER=https://apps.example.com APDS_TOKEN=$TOKEN apds upload build/App.ipa)

  # Machine-readable result
  apds upload --json build/App.ipa | jq -r .install_url`

func newUploadCmd(g *globals) *cobra.Command {
	var notes, notesFile string
	cmd := &cobra.Command{
		Use:     "upload <file>",
		Short:   "Upload an .ipa or .apk and print its installation link",
		Long:    uploadLong,
		Example: uploadExample,
		Args: func(cmd *cobra.Command, args []string) error {
			switch {
			case len(args) == 0:
				return usageError(cmd, "missing <file>: pass the .ipa or .apk to upload")
			case len(args) > 1:
				return usageError(cmd, "expected one file, got %d: %s", len(args), strings.Join(args, " "))
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if notes != "" && notesFile != "" {
				return usageError(cmd, "use either --notes or --notes-file, not both")
			}
			return runUpload(cmd, *g, args[0], notes, notesFile)
		},
	}
	flags := cmd.Flags()
	flags.StringVarP(&notes, "notes", "n", "", "release notes shown with the build (mutually exclusive with --notes-file)")
	flags.StringVar(&notesFile, "notes-file", "", "read release notes from this file (mutually exclusive with --notes)")
	return cmd
}

func runUpload(cmd *cobra.Command, g globals, path, notes, notesFile string) error {
	stdout, stderr := cmd.OutOrStdout(), cmd.ErrOrStderr()
	notes = strings.TrimSpace(notes)
	if notesFile != "" {
		raw, err := os.ReadFile(notesFile)
		if err != nil {
			return &cliError{code: exitFail, err: err}
		}
		notes = strings.TrimSpace(string(raw))
	}
	if n := utf8.RuneCountInString(notes); n > maxNotesRunes {
		return usageError(cmd, "release notes are %d characters; the limit is %d", n, maxNotesRunes)
	}

	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".ipa" && ext != ".apk" {
		return usageError(cmd, "file must be .ipa or .apk")
	}
	file, err := os.Open(path)
	if err != nil {
		return &cliError{code: exitFail, err: err}
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return &cliError{code: exitFail, err: err}
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return usageError(cmd, "file must be a non-empty regular file")
	}
	cfg, err := loadSettings(g)
	if err != nil {
		return usageError(cmd, "%s", err)
	}

	outln(stderr, "authorizing upload")
	var created struct {
		UploadID     string `json:"upload_id"`
		UploadURL    string `json:"upload_url"`
		UploadMethod string `json:"upload_method"`
		MaxBytes     int64  `json:"max_bytes"`
	}
	err = cfg.request(http.MethodPost, "/v1/builds/uploads", map[string]string{
		"file_name": filepath.Base(path),
	}, &created)
	if err != nil {
		return failure(err)
	}
	if created.UploadID == "" || created.UploadMethod != http.MethodPut || validateServer(created.UploadURL) != nil {
		return &cliError{code: exitFail, err: errors.New("server returned an invalid upload grant")}
	}
	// From here on the server holds a pending upload for this grant; give it
	// back on failure rather than leave it until the sweep.
	succeeded := false
	defer func() {
		if !succeeded {
			cancelUpload(cfg, created.UploadID)
		}
	}()
	if created.MaxBytes > 0 && info.Size() > created.MaxBytes {
		return &cliError{code: exitFail, err: fmt.Errorf("file is %d bytes, exceeding the %d-byte upload limit", info.Size(), created.MaxBytes)}
	}
	reader := io.Reader(file)
	var progress *progressReader
	if !cfg.asJSON && isTerminalWriter(stderr) {
		progress = newProgressReader(file, info.Size(), stderr)
		reader = progress
	} else {
		outln(stderr, "uploading package")
	}
	err = putFile(created.UploadURL, reader, info.Size())
	if progress != nil {
		progress.Finish()
	}
	if err != nil {
		return retryable(err)
	}
	outln(stderr, "finalizing")
	var finalizePayload any
	if notes != "" {
		finalizePayload = map[string]string{"release_notes": notes}
	}
	var done buildResponse
	if err := cfg.request(http.MethodPost, "/v1/builds/uploads/"+url.PathEscape(created.UploadID)+"/finalize", finalizePayload, &done); err != nil {
		return retryable(err)
	}
	succeeded = true
	if done.InstallURL == "" {
		return &cliError{code: exitFail, err: errors.New("server did not return an installation link")}
	}
	if cfg.asJSON {
		return writeJSON(stdout, done)
	}
	outln(stdout, done.InstallURL)
	return nil
}

// cancelUpload asks the server to discard an upload after a failed attempt.
// It is best effort: an upload it cannot reach is removed by the sweep, and
// the server never cancels a build that was published.
func cancelUpload(cfg settings, uploadID string) {
	_ = cfg.request(http.MethodPost, "/v1/builds/uploads/"+url.PathEscape(uploadID)+"/cancel", nil, nil)
}

// retryable reports a failure after the upload grant was issued. The grant is
// single-use, so a retry starts over with a new one.
func retryable(err error) error {
	return &cliError{code: exitCode(err), err: fmt.Errorf("%w\nre-running upload requests a new authorization", err)}
}

type progressReader struct {
	r         io.Reader
	total     int64
	sent      int64
	out       io.Writer
	lastPrint time.Time
	printed   bool
}

func newProgressReader(r io.Reader, total int64, out io.Writer) *progressReader {
	return &progressReader{r: r, total: total, out: out}
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.sent += int64(n)
		now := time.Now()
		if !p.printed || now.Sub(p.lastPrint) >= 120*time.Millisecond || p.sent >= p.total {
			p.lastPrint = now
			p.printed = true
			pct := 0
			if p.total > 0 {
				pct = int(p.sent * 100 / p.total)
			}
			outf(p.out, "\ruploading package: %d%% (%s / %s)", pct, formatBytes(p.sent), formatBytes(p.total))
		}
	}
	return n, err
}

func (p *progressReader) Finish() {
	if p.printed {
		outln(p.out)
	}
}

func isTerminalWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func writeJSON(stdout io.Writer, value any) error {
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return &cliError{code: exitFail, err: err}
	}
	return nil
}
