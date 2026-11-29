// Package pdf turns a self-contained HTML page into a PDF, either through a Gotenberg service
// (production) or a local headless Chrome/Chromium (development). Pages must not need network or
// file access: embed images as data URIs. Page size and orientation come from the page's CSS
// (@page { size: A4 landscape; margin: 0 }); landscape is also passed to the engine where it has a flag.
package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/librechair/librechair/internal/platform/config"
)

// ErrUnavailable means no PDF engine is configured or installed on this server.
var ErrUnavailable = errors.New("pdf: no PDF renderer available (set GOTENBERG_URL or install Google Chrome/Chromium, or set CHROME_PATH)")

type Renderer interface {
	HTMLToPDF(ctx context.Context, html string, landscape bool) ([]byte, error)
}

// Timeout bounds one conversion.
const Timeout = 60 * time.Second

// New picks Gotenberg when cfg.GotenbergURL is set, otherwise local Chrome (cfg.ChromePath or
// auto-detected). Without either it returns a renderer that always fails with ErrUnavailable.
func New(cfg config.Config) Renderer {
	if cfg.GotenbergURL != "" {
		return &Gotenberg{URL: strings.TrimRight(cfg.GotenbergURL, "/"), Client: &http.Client{Timeout: Timeout}}
	}
	if p := FindChrome(cfg.ChromePath); p != "" {
		return NewChrome(p)
	}
	return Unavailable{}
}

// Unavailable is the renderer used when nothing is configured.
type Unavailable struct{}

func (Unavailable) HTMLToPDF(context.Context, string, bool) ([]byte, error) {
	return nil, ErrUnavailable
}

// --- Gotenberg ---

type Gotenberg struct {
	URL    string
	Client *http.Client
}

func (g *Gotenberg) HTMLToPDF(ctx context.Context, html string, landscape bool) ([]byte, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("files", "index.html")
	if err != nil {
		return nil, err
	}
	if _, err := io.WriteString(fw, html); err != nil {
		return nil, err
	}
	fields := map[string]string{
		"paperWidth": "8.27", "paperHeight": "11.7", // A4 in inches
		"marginTop": "0", "marginBottom": "0", "marginLeft": "0", "marginRight": "0",
		"printBackground": "true", "preferCssPageSize": "true", "landscape": fmt.Sprint(landscape),
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.URL+"/forms/chromium/convert/html", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pdf: gotenberg: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 100<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("pdf: gotenberg returned %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	return checkPDF(data)
}

// --- local Chrome ---

// Chrome runs a local headless Chrome/Chromium for each conversion (at most two at a time).
type Chrome struct {
	Path string
	sem  chan struct{}
}

func NewChrome(path string) *Chrome { return &Chrome{Path: path, sem: make(chan struct{}, 2)} }

// FindChrome returns explicit if set, otherwise the first Chrome/Chromium found on this machine, or "".
func FindChrome(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if runtime.GOOS == "darwin" {
		for _, p := range []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
		} {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func (c *Chrome) HTMLToPDF(ctx context.Context, html string, _ bool) ([]byte, error) {
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "librechair-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "index.html"), filepath.Join(dir, "out.pdf")
	if err := os.WriteFile(in, []byte(html), 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	args := []string{
		"--headless", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--disable-background-networking", "--disable-sync", "--hide-scrollbars", "--mute-audio",
		"--user-data-dir=" + filepath.Join(dir, "profile"),   // never touch (or hand off to) the user's running browser
		"--no-pdf-header-footer", "--print-to-pdf-no-header", // new and old spelling; unknown flags are ignored
		"--print-to-pdf=" + out,
	}
	args = append(args, offlineFlags...)
	if needsNoSandbox() {
		args = append(args, "--no-sandbox")
	}
	args = append(args, "file://"+in)
	cmd := exec.CommandContext(ctx, c.Path, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("pdf: chrome timed out after %s", Timeout)
		}
		return nil, fmt.Errorf("pdf: chrome failed: %w: %s", err, truncate(stderr.String(), 300))
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, fmt.Errorf("pdf: chrome produced no output: %w: %s", err, truncate(stderr.String(), 300))
	}
	return checkPDF(data)
}

// offlineFlags cut Chrome off the network (defence in depth against SSRF from templates: the page's
// CSP does not cover navigations such as <meta http-equiv="refresh">). Every http(s)/ws request goes
// to a proxy that does not exist (port 9, discard), loopback included (<-loopback> removes the
// implicit bypass), and no host name resolves. The input page is read from a file:// URL, which
// never goes through the proxy. (Disabling JavaScript with --blink-settings breaks headless
// printing; pages carry a CSP without script-src and templates are sanitized instead.)
var offlineFlags = []string{
	"--proxy-server=127.0.0.1:9",
	"--proxy-bypass-list=<-loopback>",
	"--host-resolver-rules=MAP * ~NOTFOUND",
	"--disable-domain-reliability", "--disable-component-update", "--no-pings",
}

// needsNoSandbox: Chrome refuses to start its sandbox as root (typical in containers).
func needsNoSandbox() bool { return runtime.GOOS == "linux" && os.Geteuid() == 0 }

func checkPDF(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte("%PDF")) {
		return nil, errors.New("pdf: renderer output is not a PDF")
	}
	return data, nil
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "..."
	}
	return s
}
