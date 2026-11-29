package pdf

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/librechair/librechair/internal/platform/config"
)

const page = `<!doctype html><html><head><meta charset="utf-8"><style>@page { size: A4 landscape; margin: 0 }</style></head>
<body><h1>Certificate</h1><img src="data:image/gif;base64,R0lGODlhAQABAAAAACw=" alt=""></body></html>`

func TestLocalChrome(t *testing.T) {
	p := FindChrome("")
	if p == "" {
		t.Skip("no local Chrome/Chromium")
	}
	out, err := NewChrome(p).HTMLToPDF(context.Background(), page, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF")) || len(out) < 500 {
		t.Fatalf("not a PDF: %q", out[:min(20, len(out))])
	}
}

// The local renderer has no network: a page cannot make Chrome fetch or navigate to an internal URL
// (blind SSRF through <meta http-equiv="refresh">, images, frames), while the file:// input still renders.
func TestLocalChromeOffline(t *testing.T) {
	p := FindChrome("")
	if p == "" {
		t.Skip("no local Chrome/Chromium")
	}
	var mu sync.Mutex
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.URL.Path)
		mu.Unlock()
		_, _ = w.Write([]byte("<p>internal</p>"))
	}))
	defer srv.Close()
	host := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	html := `<!doctype html><html><head><meta http-equiv="refresh" content="0;url=` + srv.URL + `/refresh"></head><body><h1>Offline</h1>` +
		`<img src="` + srv.URL + `/img" alt=""></body></html>`
	// A refresh that fails mid-print may make Chrome produce no PDF; only the network matters here.
	_, _ = NewChrome(p).HTMLToPDF(context.Background(), html, false)
	// Sub-resources alone: the page still renders.
	html = `<!doctype html><html><body><h1>Offline</h1><img src="` + srv.URL + `/img2" alt=""><img src="` + host +
		`/img-by-name" alt=""><iframe src="` + srv.URL + `/frame"></iframe></body></html>`
	out, err := NewChrome(p).HTMLToPDF(context.Background(), html, false)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("%PDF")) {
		t.Fatal("not a PDF")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) > 0 {
		t.Fatalf("Chrome reached the network: %v", hits)
	}
}

func TestGotenbergRequest(t *testing.T) {
	var got map[string]string
	var html string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/forms/chromium/convert/html" {
			http.NotFound(w, r)
			return
		}
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		got = map[string]string{}
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			b, _ := io.ReadAll(part)
			if part.FormName() == "files" {
				if part.FileName() != "index.html" {
					t.Errorf("file name %q", part.FileName())
				}
				html = string(b)
				continue
			}
			got[part.FormName()] = string(b)
		}
		_, _ = w.Write([]byte("%PDF-1.7 fake"))
	}))
	defer srv.Close()
	r := New(config.Config{GotenbergURL: srv.URL + "/"})
	out, err := r.HTMLToPDF(context.Background(), page, true)
	if err != nil || string(out) != "%PDF-1.7 fake" {
		t.Fatalf("%q %v", out, err)
	}
	if html != page || got["landscape"] != "true" || got["printBackground"] != "true" || got["marginTop"] != "0" || got["paperWidth"] != "8.27" {
		t.Fatalf("request fields %v", got)
	}
}

func TestUnavailable(t *testing.T) {
	if _, err := (Unavailable{}).HTMLToPDF(context.Background(), page, false); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if FindChrome("/x/chrome") != "/x/chrome" {
		t.Fatal("explicit path ignored")
	}
}
