package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type buildResponse struct {
	InstallURL string          `json:"install_url"`
	Build      json.RawMessage `json:"build"`
}

type uploadArgs struct {
	filePath  string
	notes     string
	notesFile string
}

func parseUploadArgs(args []string) (uploadArgs, error) {
	var parsed uploadArgs
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--notes" || arg == "-n":
			if i+1 >= len(args) {
				return parsed, fmt.Errorf("%s requires a value", arg)
			}
			i++
			parsed.notes = args[i]
		case strings.HasPrefix(arg, "--notes="):
			parsed.notes = strings.TrimPrefix(arg, "--notes=")
		case arg == "--notes-file":
			if i+1 >= len(args) {
				return parsed, fmt.Errorf("%s requires a value", arg)
			}
			i++
			parsed.notesFile = args[i]
		case strings.HasPrefix(arg, "--notes-file="):
			parsed.notesFile = strings.TrimPrefix(arg, "--notes-file=")
		case strings.HasPrefix(arg, "-"):
			return parsed, fmt.Errorf("unknown flag %q", arg)
		default:
			if parsed.filePath != "" {
				return parsed, fmt.Errorf("unexpected argument %q", arg)
			}
			parsed.filePath = arg
		}
	}
	if parsed.filePath == "" {
		return parsed, fmt.Errorf("usage: apds upload [--notes TEXT | --notes-file PATH] <file>")
	}
	if parsed.notes != "" && parsed.notesFile != "" {
		return parsed, fmt.Errorf("use either --notes or --notes-file, not both")
	}
	return parsed, nil
}

func cmdUpload(cfg settings, args []string, stdout, stderr io.Writer) int {
	parsed, err := parseUploadArgs(args)
	if err != nil {
		outln(stderr, err)
		return exitUsage
	}
	notes := strings.TrimSpace(parsed.notes)
	if parsed.notesFile != "" {
		raw, err := os.ReadFile(parsed.notesFile)
		if err != nil {
			outln(stderr, err)
			return exitFail
		}
		notes = strings.TrimSpace(string(raw))
	}

	path := parsed.filePath
	ext := strings.ToLower(filepath.Ext(path))
	if ext != ".ipa" && ext != ".apk" {
		outln(stderr, "file must be .ipa or .apk")
		return exitUsage
	}
	file, err := os.Open(path)
	if err != nil {
		outln(stderr, err)
		return exitFail
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		outln(stderr, err)
		return exitFail
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		outln(stderr, "file must be a non-empty regular file")
		return exitUsage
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
		outln(stderr, err)
		return exitCode(err)
	}
	if created.UploadID == "" || created.UploadMethod != http.MethodPut || validateServer(created.UploadURL) != nil {
		outln(stderr, "server returned an invalid upload grant")
		return exitFail
	}
	if created.MaxBytes > 0 && info.Size() > created.MaxBytes {
		outf(stderr, "file is %d bytes, exceeding the %d-byte upload limit\n", info.Size(), created.MaxBytes)
		return exitFail
	}
	reader := io.Reader(file)
	var progress *progressReader
	if !cfg.asJSON && isTerminalWriter(stderr) {
		progress = newProgressReader(file, info.Size(), stderr)
		reader = progress
	} else {
		outln(stderr, "uploading package")
	}
	key, err := putFile(created.UploadURL, reader, info.Size())
	if progress != nil {
		progress.Finish()
	}
	if err != nil {
		outln(stderr, err)
		outln(stderr, "re-running upload requests a new authorization")
		return exitCode(err)
	}
	wantKey := "builds/" + created.UploadID + "/app" + ext
	if key != wantKey {
		outf(stderr, "uploaded key %q, want %q\n", key, wantKey)
		return exitFail
	}
	outln(stderr, "finalizing")
	var finalizePayload any
	if notes != "" {
		finalizePayload = map[string]string{"release_notes": notes}
	}
	var done buildResponse
	if err := cfg.request(http.MethodPost, "/v1/builds/uploads/"+url.PathEscape(created.UploadID)+"/finalize", finalizePayload, &done); err != nil {
		outln(stderr, err)
		outln(stderr, "re-running upload requests a new authorization")
		return exitCode(err)
	}
	if done.InstallURL == "" {
		outln(stderr, "server did not return an installation link")
		return exitFail
	}
	if cfg.asJSON {
		return writeJSON(stdout, stderr, done)
	}
	outln(stdout, done.InstallURL)
	return exitOK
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

func writeJSON(stdout, stderr io.Writer, value any) int {
	encoder := json.NewEncoder(stdout)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		outln(stderr, err)
		return exitFail
	}
	return exitOK
}
