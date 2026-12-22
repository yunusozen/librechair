package document

import (
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/librechair/librechair/internal/platform/confinfo"
	"github.com/librechair/librechair/internal/platform/pdf"
)

//go:embed defaults/*
var defaultsFS embed.FS

func mustDefault(name string) string {
	b, err := defaultsFS.ReadFile("defaults/" + name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// builtin is the default template of a kind.
type builtin struct {
	HTML, CSS string
	Landscape bool
}

var builtins = map[DocKind]builtin{
	AcceptanceLetter:     {HTML: mustDefault("acceptance_letter.html"), CSS: mustDefault("acceptance_letter.css"), Landscape: false},
	Certificate:          {HTML: mustDefault("certificate.html"), CSS: mustDefault("certificate.css"), Landscape: true},
	CommitteeCertificate: {HTML: mustDefault("committee_certificate.html"), CSS: mustDefault("committee_certificate.css"), Landscape: true},
	ConferenceStatement:  {HTML: mustDefault("conference_statement.html"), CSS: mustDefault("conference_statement.css"), Landscape: false},
}

// Data is what document templates see (Go html/template). Every field is listed in placeholders.
type Data struct {
	RecipientName string
	Authors       string
	IsPresenter   bool
	Role          string
	Paper         PaperData
	Conference    ConferenceData
	IssueDate     string
	VerifyURL     string
	QRCode        template.URL
	BackgroundURL template.URL
	SignatureURL  template.URL
	SignerName    string
	SignerTitle   string
	Stats         StatsData
}

// StatsData are the conference figures of a conference statement (zero on other documents).
type StatsData struct {
	Submissions, Accepted, Presented, PresentedAuthors int
}

type PaperData struct {
	Title  string
	Number int
}

type ConferenceData struct {
	Name, Acronym, Dates, Location string
}

var placeholders = []DocPlaceholder{
	{Name: "{{.RecipientName}}", Description: "Recipient: the certificate holder, or all authors (comma separated) on an acceptance letter"},
	{Name: "{{.Authors}}", Description: "All authors of the paper, comma separated"},
	{Name: "{{.IsPresenter}}", Description: "true when the recipient is a presenting author (certificates), e.g. {{if .IsPresenter}}presented{{else}}co-authored{{end}}"},
	{Name: "{{.Role}}", Description: "Committee certificates: the member's role, Program Committee Chair or Program Committee Member (empty on other documents)"},
	{Name: "{{.Paper.Title}}", Description: "Paper title (empty on committee certificates)"},
	{Name: "{{.Paper.Number}}", Description: "Paper number"},
	{Name: "{{.Conference.Name}}", Description: "Conference name"},
	{Name: "{{.Conference.Acronym}}", Description: "Conference acronym"},
	{Name: "{{.Conference.Dates}}", Description: "Conference dates, e.g. 10–12 April 2027 (empty when not set)"},
	{Name: "{{.Conference.Location}}", Description: "Conference location (empty when not set)"},
	{Name: "{{.IssueDate}}", Description: "Date of issue, e.g. 29 November 2026"},
	{Name: "{{.Stats.Submissions}}", Description: "Conference statement: number of paper submissions, including withdrawn ones"},
	{Name: "{{.Stats.Accepted}}", Description: "Conference statement: number of accepted papers"},
	{Name: "{{.Stats.Presented}}", Description: "Conference statement: number of accepted papers marked as presented"},
	{Name: "{{.Stats.PresentedAuthors}}", Description: "Conference statement: number of distinct authors of the presented papers"},
	{Name: "{{.VerifyURL}}", Description: "Verification page of this document"},
	{Name: "{{.QRCode}}", Description: `QR code image of the verification link, for <img src="{{.QRCode}}">`},
	{Name: "{{.BackgroundURL}}", Description: "Uploaded background image (data URI, empty when none). It is already placed behind the whole page automatically; use it only for custom placement"},
	{Name: "{{.SignatureURL}}", Description: `Uploaded signature image (data URI, empty when none), for <img src="{{.SignatureURL}}">`},
	{Name: "{{.SignerName}}", Description: "Signer's name from the template settings"},
	{Name: "{{.SignerTitle}}", Description: "Signer's title from the template settings"},
}

// pageCSS fixes the page size and orientation and positions the background image.
func pageCSS(landscape bool) string {
	size, w, h := "A4 portrait", "210mm", "297mm"
	if landscape {
		size, w, h = "A4 landscape", "297mm", "210mm"
	}
	return "@page { size: " + size + "; margin: 0; }\n" +
		"html, body { margin: 0; padding: 0; }\n" +
		"* { -webkit-print-color-adjust: exact; print-color-adjust: exact; }\n" +
		".lc-background { position: fixed; top: 0; left: 0; width: " + w + "; height: " + h + "; object-fit: cover; z-index: -1; }\n"
}

// csp keeps the renderer offline: only inline styles and data: images/fonts, no scripts, frames or requests.
const csp = `default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:`

// templateError is a problem in the chair's template (shown on field html).
type templateError struct{ err error }

func (e templateError) Error() string { return e.err.Error() }

// renderHTML executes the body template (bounded in size and time, templimit.go), removes anything
// that could make the renderer fetch or navigate (sanitize.go) and wraps it in a complete page.
func renderHTML(ctx context.Context, body, css string, landscape bool, data Data) (string, error) {
	t, err := template.New("document").Parse(body)
	if err != nil {
		return "", templateError{err}
	}
	out, err := newDocGuard(ctx, data).execute(t, data)
	if err != nil {
		return "", templateError{err}
	}
	clean, err := sanitizeBody(out)
	if err != nil {
		return "", templateError{err}
	}
	var page strings.Builder
	page.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8">`)
	page.WriteString(`<meta http-equiv="Content-Security-Policy" content="` + csp + `">`)
	page.WriteString("<style>\n" + pageCSS(landscape) + "</style>\n")
	page.WriteString("<style>\n" + strings.ReplaceAll(css, "</", `<\/`) + "\n</style></head><body>")
	if data.BackgroundURL != "" {
		page.WriteString(`<img class="lc-background" src="` + template.HTMLEscapeString(string(data.BackgroundURL)) + `" alt="">`)
	}
	page.WriteString(clean)
	page.WriteString("</body></html>")
	return page.String(), nil
}

// tmpl is the effective template of a conference and kind, with its images loaded.
type tmpl struct {
	Kind          DocKind
	HTML, CSS     string
	Landscape     bool
	SignerName    string
	SignerTitle   string
	BackgroundURL template.URL
	SignatureURL  template.URL
}

func (t tmpl) page(ctx context.Context, d Data) (string, error) {
	d.BackgroundURL, d.SignatureURL, d.SignerName, d.SignerTitle = t.BackgroundURL, t.SignatureURL, t.SignerName, t.SignerTitle
	return renderHTML(ctx, t.HTML, t.CSS, t.Landscape, d)
}

func (s *Service) renderPDF(ctx context.Context, t tmpl, d Data) ([]byte, error) {
	html, err := t.page(ctx, d)
	if err != nil {
		return nil, err
	}
	return s.renderer.HTMLToPDF(ctx, html, t.Landscape)
}

// --- data helpers ---

func qrDataURI(text string) (template.URL, error) {
	png, err := qrcode.Encode(text, qrcode.Medium, 256)
	if err != nil {
		return "", err
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png)), nil
}

func dataURI(contentType string, b []byte) template.URL {
	return template.URL("data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(b))
}

// formatDates renders a conference date range, e.g. "10–12 April 2027" or "28 April – 2 May 2027".
func formatDates(start, end *time.Time) string {
	switch {
	case start == nil && end == nil:
		return ""
	case start == nil:
		return end.Format("2 January 2006")
	case end == nil || start.Equal(*end):
		return start.Format("2 January 2006")
	case start.Year() != end.Year():
		return start.Format("2 January 2006") + " – " + end.Format("2 January 2006")
	case start.Month() != end.Month():
		return start.Format("2 January") + " – " + end.Format("2 January 2006")
	default:
		return fmt.Sprintf("%d–%s", start.Day(), end.Format("2 January 2006"))
	}
}

func conferenceData(c confinfo.Conference) ConferenceData {
	return ConferenceData{Name: c.Name, Acronym: c.Acronym, Dates: formatDates(c.StartDate, c.EndDate), Location: c.Location}
}

func issueDate(now time.Time, tz string) string {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		now = now.In(loc)
	}
	return now.Format("2 January 2006")
}

// sampleData is used to validate and preview templates.
func (s *Service) sampleData(kind DocKind) Data {
	verify := s.cfg.SiteURL + "/verify/0f8fad5b-d9cb-469f-a165-70867728950e"
	qr, _ := qrDataURI(verify)
	authors := "Ada Lovelace, Alan Turing, Grace Hopper"
	d := Data{
		RecipientName: authors, Authors: authors,
		Paper: PaperData{Title: "Learning to Rank Conference Papers with Graph Neural Networks", Number: 42},
		Conference: ConferenceData{Name: "International Conference on Artificial Intelligence", Acronym: "ICAI 2027",
			Dates: "10–12 April 2027", Location: "Istanbul, Türkiye"},
		IssueDate: issueDate(s.now(), "UTC"), VerifyURL: verify, QRCode: qr,
	}
	switch kind {
	case Certificate:
		d.RecipientName, d.IsPresenter = "Ada Lovelace", true
	case CommitteeCertificate:
		d.RecipientName, d.Role, d.Paper = "Grace Hopper", roleMember, PaperData{}
	case ConferenceStatement:
		d.RecipientName, d.Authors, d.Paper = statementRecipient, "", PaperData{}
		d.Stats = StatsData{Submissions: 120, Accepted: 64, Presented: 58, PresentedAuthors: 141}
	}
	return d
}

// validateHTML renders the template with sample data (422 on field html).
func (s *Service) validateHTML(kind DocKind, in DocTemplateInput) error {
	fields := map[string]string{}
	switch {
	case strings.TrimSpace(in.Html) == "":
		fields["html"] = "The template is empty."
	case len(in.Html) > maxHTMLLen:
		fields["html"] = "The template is too long."
	}
	if len(in.Css) > maxHTMLLen {
		fields["css"] = "The stylesheet is too long."
	}
	if len(in.SignerName) > 200 {
		fields["signerName"] = "Too long."
	}
	if len(in.SignerTitle) > 200 {
		fields["signerTitle"] = "Too long."
	}
	if len(fields) == 0 {
		t := tmpl{Kind: kind, HTML: in.Html, CSS: in.Css, Landscape: in.Landscape, SignerName: in.SignerName, SignerTitle: in.SignerTitle}
		if _, err := t.page(context.Background(), s.sampleData(kind)); err != nil {
			fields["html"] = err.Error()
		}
	}
	if len(fields) > 0 {
		return validation(fields)
	}
	return nil
}

func isUnavailable(err error) bool { return errors.Is(err, pdf.ErrUnavailable) }

type tmplURL = template.URL
