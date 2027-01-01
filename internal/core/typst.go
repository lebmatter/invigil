package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Certificates are drawn by Typst (https://typst.app), a typesetting
// program run as a separate process. Each run gets a folder of its own
// holding the template (main.typ), the certificate's values (data.json) and
// any images, and Typst may read nothing outside that folder. It is given
// no network: the proxy variables point at a closed port, so a template
// that imports a package from the internet fails instead of downloading it.

const (
	// typstTimeout bounds one run of Typst.
	typstTimeout = 30 * time.Second
	// maxTypstOutput bounds what one run may write. A certificate is one
	// page; mail providers refuse much larger attachments anyway.
	maxTypstOutput = 10 << 20
	// typstMain is the template's file name in the run's folder, as
	// diagnostics name it.
	typstMain = "main.typ"
	// typstOffline is where Typst's network requests are sent: the
	// discard port of this host, which nothing answers.
	typstOffline = "http://127.0.0.1:9"
	// maxTypstRuns is how many runs this server makes at once. One run
	// takes about a tenth of a second; the rest wait for a slot.
	maxTypstRuns = 4
)

// ErrNoTypst is returned when Typst is not installed or not configured.
var ErrNoTypst = Unavailable("Certificates cannot be drawn: Typst is not installed on this server")

// TypstEnabled reports whether certificates can be drawn.
func (c *Core) TypstEnabled() bool { return c.opt.Typst != "" }

// Diagnostic is an error or warning Typst reported about a template.
type Diagnostic struct {
	// Severity is "error" or "warning".
	Severity string `json:"severity"`
	// Line and Column count from 1 in the template; 0 when the problem is
	// not at a place in it (in data.json, or a missing font).
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Message string `json:"message"`
}

func (d Diagnostic) String() string {
	if d.Line > 0 {
		return fmt.Sprintf("Line %d, column %d: %s", d.Line, d.Column, d.Message)
	}
	return d.Message
}

// TemplateError is a template that Typst could not compile.
type TemplateError struct {
	Diagnostics []Diagnostic
}

func (e *TemplateError) Error() string {
	for _, d := range e.Diagnostics {
		if d.Severity == "error" {
			return d.String()
		}
	}
	return "the template could not be compiled"
}

// diagRe matches a diagnostic in Typst's short format:
// "main.typ:3:12: error: unknown variable: foo", or "error: ..." with no
// place.
var diagRe = regexp.MustCompile(`^(?:(.+?):(\d+):(\d+): )?(error|warning): (.*)$`)

// parseDiagnostics reads Typst's diagnostics. A "hint:" line is added to the
// diagnostic before it. Places in files other than the template are left
// out, as an admin cannot edit those.
func parseDiagnostics(out string) []Diagnostic {
	var ds []Diagnostic
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if hint, ok := strings.CutPrefix(line, "hint: "); ok && len(ds) > 0 {
			ds[len(ds)-1].Message += " (" + hint + ")"
			continue
		}
		m := diagRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		d := Diagnostic{Severity: m[4], Message: m[5]}
		if m[1] == typstMain {
			d.Line, _ = strconv.Atoi(m[2])
			d.Column, _ = strconv.Atoi(m[3])
		} else if m[1] != "" {
			d.Message = m[1] + ": " + d.Message
		}
		ds = append(ds, d)
	}
	return ds
}

// typstJob is one thing for Typst to draw.
type typstJob struct {
	source string
	// data is written to data.json.
	data any
	// files are written next to the template, by name.
	files map[string][]byte
	// format is "pdf", "svg" or "png". SVG and PNG draw the first page.
	format string
}

// typstEnv is Typst's environment: where to find nothing it should not,
// and no network.
func typstEnv(dir string) []string {
	env := []string{
		"HOME=" + dir,
		"TMPDIR=" + dir,
		"XDG_CACHE_HOME=" + filepath.Join(dir, ".cache"),
		"TYPST_PACKAGE_PATH=" + filepath.Join(dir, ".packages"),
		"TYPST_PACKAGE_CACHE_PATH=" + filepath.Join(dir, ".packages"),
		"HTTPS_PROXY=" + typstOffline, "HTTP_PROXY=" + typstOffline, "ALL_PROXY=" + typstOffline,
		"https_proxy=" + typstOffline, "http_proxy=" + typstOffline, "all_proxy=" + typstOffline,
	}
	for _, k := range []string{"LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// runTypst compiles a template. It returns the drawing and Typst's
// warnings, or a *TemplateError when the template does not compile.
func (c *Core) runTypst(ctx context.Context, job typstJob) ([]byte, []Diagnostic, error) {
	if !c.TypstEnabled() {
		return nil, nil, ErrNoTypst
	}
	select {
	case c.typstRuns <- struct{}{}:
		defer func() { <-c.typstRuns }()
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "invigil-typst-")
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(dir)

	data, err := json.Marshal(job.data)
	if err != nil {
		return nil, nil, err
	}
	files := map[string][]byte{typstMain: []byte(job.source), "data.json": data}
	for name, b := range job.files {
		files[name] = b
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			return nil, nil, err
		}
	}

	args := []string{"compile", "--root", dir, "--diagnostic-format", "short", "--format", job.format,
		"--jobs", "2", "--creation-timestamp", strconv.FormatInt(c.now().Unix(), 10)}
	if c.opt.TypstFonts != "" {
		args = append(args, "--font-path", c.opt.TypstFonts)
	}
	if job.format != "pdf" {
		args = append(args, "--pages", "1")
	}
	args = append(args, filepath.Join(dir, typstMain), "-")

	out := &capWriter{max: maxTypstOutput}
	diags, err := c.execTypst(ctx, dir, args, out, typstTimeout)
	var warnings []Diagnostic
	for _, d := range diags {
		if d.Severity == "warning" {
			warnings = append(warnings, d)
		}
	}
	if err != nil {
		return nil, warnings, err
	}
	if out.over {
		return nil, warnings, &TemplateError{Diagnostics: append(diags, Diagnostic{Severity: "error",
			Message: fmt.Sprintf("The certificate is larger than %d MB", maxTypstOutput>>20)})}
	}
	return out.buf.Bytes(), warnings, nil
}

// execTypst runs Typst with args in dir, offline and bounded by timeout,
// writing what it draws to stdout when it draws to "-". It returns Typst's
// diagnostics, and a *TemplateError when the source does not compile.
func (c *Core) execTypst(ctx context.Context, dir string, args []string, stdout io.Writer, timeout time.Duration) ([]Diagnostic, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, c.opt.Typst, args...)
	errOut := &capWriter{max: 64 << 10}
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = errOut
	cmd.Env = typstEnv(dir)
	cmd.WaitDelay = 5 * time.Second
	runErr := cmd.Run()
	diags := parseDiagnostics(errOut.buf.String())
	if runErr != nil {
		if ctx.Err() != nil {
			return diags, &TemplateError{Diagnostics: append(diags, Diagnostic{Severity: "error",
				Message: fmt.Sprintf("Typst gave no answer within %s", timeout)})}
		}
		var exit *exec.ExitError
		if errors.As(runErr, &exit) && len(diags) > 0 {
			return diags, &TemplateError{Diagnostics: diags}
		}
		return diags, fmt.Errorf("typst: %w: %s", runErr, strings.TrimSpace(errOut.buf.String()))
	}
	return diags, nil
}

// capWriter keeps the first max bytes written to it and notes whether more
// came.
type capWriter struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); len(p) > room {
		w.over = true
		w.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return w.buf.Write(p)
}
