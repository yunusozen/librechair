package document

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/pdf"
)

func TestSanitizeBody(t *testing.T) {
	in := `<meta http-equiv="refresh" content="0;url=http://169.254.169.254/"><base href="http://evil/">` +
		`<link rel="stylesheet" href="http://evil/x.css"><script>fetch("http://evil")</script><iframe src="http://evil"></iframe>` +
		`<object data="http://evil"></object><embed src="http://evil"><form action="http://evil"><input></form>` +
		`<p onclick="x()" class="keep">Hello <b>Ada</b></p><img src="http://evil/a.png" alt="a"><img src="data:image/png;base64,AAAA" alt="ok">` +
		`<img srcset="http://evil/b.png 2x"><a href="javascript:alert(1)">j</a><a href="#top">t</a><a href=" jav&#x09;ascript:x">k</a>` +
		`<svg><image xlink:href="http://evil/c.svg"></image><use href="#icon"></use><animate attributeName="href" to="http://evil"/></svg>` +
		`<!-- <meta http-equiv="refresh"> --><style>.x { color: red }</style><div style="color: blue">s</div>`
	out, err := sanitizeBody([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	lower := strings.ToLower(out)
	for _, bad := range []string{"<meta", "<base", "<link", "<script", "<iframe", "<object", "<embed", "<form", "onclick",
		"http://", "javascript", "srcset", "<animate", "<!--"} {
		if strings.Contains(lower, bad) {
			t.Errorf("sanitized output contains %q: %s", bad, out)
		}
	}
	for _, keep := range []string{`<p class="keep">Hello <b>Ada</b></p>`, `src="data:image/png;base64,AAAA"`, `href="#top"`,
		`href="#icon"`, `<style>.x { color: red }</style>`, `style="color: blue"`} {
		if !strings.Contains(out, keep) {
			t.Errorf("sanitized output lacks %q: %s", keep, out)
		}
	}
}

func TestDocumentTemplateLimits(t *testing.T) {
	ctx := context.Background()
	for _, src := range []string{
		`{{range 1000000000}}{{end}}`,
		`{{define "a"}}{{template "a" .}}{{template "a" .}}{{end}}{{template "a" .}}`,
	} {
		start := time.Now()
		_, err := renderHTML(ctx, src, "", false, Data{})
		var te templateError
		if !errors.As(err, &te) || !errors.Is(te.err, errTemplateSlow) {
			t.Errorf("%s: %v", src, err)
		}
		if d := time.Since(start); d > 6*time.Second {
			t.Errorf("%s: took %s", src, d)
		}
	}
	_, err := renderHTML(ctx, `{{range 3000}}{{printf "%01000d" 0}}{{end}}`, "", false, Data{})
	if err == nil || !strings.Contains(err.Error(), "too much HTML") {
		t.Errorf("large output: %v", err)
	}
	// an uploaded image placed by the template itself does not count against the HTML limit
	big := tmplURL("data:image/png;base64," + strings.Repeat("A", 3<<20))
	page, err := renderHTML(ctx, `<img src="{{.SignatureURL}}"><p>{{range .Paper.Number}}x{{end}}</p>`, "", false,
		Data{SignatureURL: big, Paper: PaperData{Number: 3}})
	if err != nil || !strings.Contains(page, "<p>xxx</p>") || !strings.Contains(page, string(big[:40])) {
		t.Errorf("ordinary template: %v", err)
	}
}

// The built-in templates still render to a real PDF after sanitizing, with the offline local Chrome.
func TestDefaultTemplatesRenderWithChrome(t *testing.T) {
	p := pdf.FindChrome("")
	if p == "" {
		t.Skip("no local Chrome/Chromium")
	}
	s := &Service{cfg: config.Config{SiteURL: "http://site"}, now: time.Now, renderer: pdf.NewChrome(p)}
	for kind, b := range builtins {
		out, err := s.renderPDF(context.Background(), tmpl{Kind: kind, HTML: b.HTML, CSS: b.CSS, Landscape: b.Landscape}, s.sampleData(kind))
		if err != nil {
			t.Fatal(kind, err)
		}
		if !strings.HasPrefix(string(out[:4]), "%PDF") || len(out) < 5000 {
			t.Fatalf("%s: not a PDF (%d bytes)", kind, len(out))
		}
	}
}
