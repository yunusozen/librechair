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
