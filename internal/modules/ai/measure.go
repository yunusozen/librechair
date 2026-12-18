package ai

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// layoutFacts are measurements of a PDF made with poppler (pdftohtml, pdffonts). They give the model
// numbers for margins, font size, fonts and stray text that it cannot read off the page images.
// Everything is in points. A nil *layoutFacts means poppler is not installed or the PDF is unreadable.
type layoutFacts struct {
	BodyPt                   float64 // most common font size, by characters
	Left, Right, Top, Bottom float64 // outer edges of the body text over all pages
	Fonts                    []fontFact
	els                      []layoutEl
}

type layoutEl struct {
	page             int
	l, r, t, b, size float64
	text             string
}

type fontFact struct {
	Name     string
	Embedded bool
}

const (
	measureZoom    = 3 // pdftohtml units per point (3 is its maximum zoom)
	measureTimeout = 90 * time.Second
	maxOutside     = 8
)

type xmlPage struct {
	Number int       `xml:"number,attr"`
	Height float64   `xml:"height,attr"`
	Width  float64   `xml:"width,attr"`
	Texts  []xmlText `xml:"text"`
}

type xmlText struct {
	Top    float64 `xml:"top,attr"`
	Left   float64 `xml:"left,attr"`
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
	Font   string  `xml:"font,attr"`
	Inner  string  `xml:",innerxml"`
}

type xmlFont struct {
	ID   string  `xml:"id,attr"`
	Size float64 `xml:"size,attr"`
}

type xmlDoc struct {
	Pages []struct {
		xmlPage
		Fonts []xmlFont `xml:"fontspec"`
	} `xml:"page"`
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// measurePDF returns nil when the tools are missing or fail.
func measurePDF(ctx context.Context, pdf []byte) *layoutFacts {
	if _, err := exec.LookPath("pdftohtml"); err != nil {
		return nil
	}
	f, err := os.CreateTemp("", "lc-measure-*.pdf")
	if err != nil {
		return nil
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(pdf); err != nil {
		f.Close()
		return nil
	}
	f.Close()
	ctx, cancel := context.WithTimeout(ctx, measureTimeout)
	defer cancel()

	xmlOut, err := exec.CommandContext(ctx, "pdftohtml", "-xml", "-stdout", "-i", "-q", "-zoom", strconv.Itoa(measureZoom), f.Name()).Output()
	if err != nil {
		return nil
	}
	var doc xmlDoc
	dec := xml.NewDecoder(bytes.NewReader(xmlOut))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	if err := dec.Decode(&doc); err != nil || len(doc.Pages) == 0 {
		return nil
	}
	facts := &layoutFacts{}
	chars := map[float64]int{}
	sizes := map[string]float64{} // fontspecs are declared once, on the page that first uses them
	for _, p := range doc.Pages {
		for _, fs := range p.Fonts {
			sizes[fs.ID] = fs.Size / measureZoom
		}
		for _, t := range p.Texts {
			text := strings.TrimSpace(html2text(t.Inner))
			if text == "" {
				continue
			}
			sz := sizes[t.Font]
			chars[sz] += len([]rune(text))
			facts.els = append(facts.els, layoutEl{p.Number, t.Left / measureZoom, (t.Left + t.Width) / measureZoom, t.Top / measureZoom, (t.Top + t.Height) / measureZoom, sz, text})
		}
	}
	best := 0
	for sz, n := range chars {
		if n > best || (n == best && sz > facts.BodyPt) {
			best, facts.BodyPt = n, sz
		}
	}
	facts.Left, facts.Top = math.MaxFloat64, math.MaxFloat64
	for _, e := range facts.els {
		if e.size < facts.BodyPt*0.85 {
			continue // captions, footnotes and the conference line are smaller than the body text
		}
		facts.Left, facts.Right = math.Min(facts.Left, e.l), math.Max(facts.Right, e.r)
		facts.Top, facts.Bottom = math.Min(facts.Top, e.t), math.Max(facts.Bottom, e.b)
	}
	facts.Fonts = pdfFonts(ctx, f.Name())
	return facts
}

// outside lists short pieces of text that lie outside the body area of ref: page numbers, headers, footers
// (at most maxOutside, with page numbers). The conference line at the bottom of page 1 shows up here too.
func (f *layoutFacts) outside(ref *layoutFacts) []string {
	var out []string
	for _, e := range f.els {
		if e.b < ref.Top-3 || e.t > ref.Bottom+3 {
			t := e.text
			if r := []rune(t); len(r) > 70 {
				t = string(r[:70]) + "..."
			}
			where := "below"
			if e.b < ref.Top-3 {
				where = "above"
			}
			out = append(out, fmt.Sprintf("page %d, %s the text area, %.1f pt: %q", e.page, where, e.size, t))
			if len(out) == maxOutside {
				break
			}
		}
	}
	return out
}

// layoutText renders the measurements for the prompt. ref is the model paper's layout (may be nil).
func layoutText(p, ref *layoutFacts) string {
	if p == nil {
		return "Layout measurements are not available.\n"
	}
	var b strings.Builder
	line := func(name string, f *layoutFacts) {
		fmt.Fprintf(&b, "%s: body font %.1f pt; body text spans x %.0f-%.0f pt and y %.0f-%.0f pt from the top-left corner of the page\n", name, f.BodyPt, f.Left, f.Right, f.Top, f.Bottom)
	}
	line("Paper", p)
	if ref != nil {
		line("Model paper (reference)", ref)
	}
	var bad, ok []string
	for _, f := range p.Fonts {
		if f.Embedded {
			ok = append(ok, f.Name)
		} else {
			bad = append(bad, f.Name)
		}
	}
	if len(p.Fonts) > 0 {
		if len(bad) == 0 {
			fmt.Fprintf(&b, "Fonts: all %d are embedded\n", len(p.Fonts))
		} else {
			fmt.Fprintf(&b, "Fonts NOT embedded: %s\n", strings.Join(bad, ", "))
		}
	}
	if ref != nil {
		out := p.outside(ref)
		if len(out) == 0 {
			b.WriteString("Text outside the reference body area: none\n")
		} else {
			b.WriteString("Text outside the reference body area (page numbers, headers, footers; the conference line on page 1 is expected):\n")
			for _, o := range out {
				b.WriteString("- " + o + "\n")
			}
		}
	}
	return b.String()
}

func html2text(s string) string {
	s = tagRe.ReplaceAllString(s, "")
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&nbsp;", " ")
	return r.Replace(s)
}

var pdfFontsRe = regexp.MustCompile(`\s+`)

func pdfFonts(ctx context.Context, path string) []fontFact {
	out, err := exec.CommandContext(ctx, "pdffonts", path).Output()
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 3 {
		return nil
	}
	seen := map[string]bool{}
	var res []fontFact
	for _, ln := range lines[2:] {
		f := pdfFontsRe.Split(strings.TrimSpace(ln), -1)
		if len(f) < 6 {
			continue
		}
		name := strings.TrimPrefix(f[0], "[none]")
		if i := strings.Index(name, "+"); i == 6 {
			name = name[7:]
		}
		emb := f[len(f)-5] == "yes"
		key := fmt.Sprintf("%s/%v", name, emb)
		if seen[key] {
			continue
		}
		seen[key] = true
		res = append(res, fontFact{Name: name, Embedded: emb})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res
}
