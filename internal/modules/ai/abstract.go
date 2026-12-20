package ai

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var (
	absStartRe = regexp.MustCompile(`(?i)\babstract\b\s*[—–:.\-]*\s*`)
	absEndRe   = regexp.MustCompile(`(?im)(^|\n)\s*(index\s+terms|key\s*words?|i\.\s*introduction|1\.?\s+introduction|introduction)\b`)
	kwStartRe  = regexp.MustCompile(`(?i)(index\s+terms|key\s*words?)\s*[—–:.\-]*\s*`)
	kwEndRe    = regexp.MustCompile(`(?im)(\n\s*\n|\n\s*(i\.|1\.?)\s*\S*\s*introduction|\n\s*introduction)`)
	hyphenRe   = regexp.MustCompile(`(\p{L})-\n(\p{Ll})`)
)

// abstractFacts counts the words of the abstract and the number of keywords on page 1 with pdftotext.
// The result is a line for the measured facts; empty when poppler is missing or the abstract is not found.
func abstractFacts(ctx context.Context, pdf []byte) string {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		return ""
	}
	f, err := os.CreateTemp("", "lc-abs-*.pdf")
	if err != nil {
		return ""
	}
	defer os.Remove(f.Name())
	_, werr := f.Write(pdf)
	f.Close()
	if werr != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "pdftotext", "-f", "1", "-l", "1", f.Name(), "-").Output()
	if err != nil {
		return ""
	}
	return abstractLine(string(out))
}

func abstractLine(page string) string {
	page = hyphenRe.ReplaceAllString(page, "$1$2")
	loc := absStartRe.FindStringIndex(page)
	if loc == nil {
		return ""
	}
	rest := page[loc[1]:]
	end := len(rest)
	if m := absEndRe.FindStringIndex(rest); m != nil {
		end = m[0]
	}
	words := len(strings.Fields(rest[:end]))
	if words < 20 {
		return ""
	}
	s := fmt.Sprintf("Abstract word count: %d (counted by software on page 1, exact within 2 words; use it, do not count yourself)\n", words)
	if m := kwStartRe.FindStringIndex(rest); m != nil {
		kw := rest[m[1]:]
		if e := kwEndRe.FindStringIndex(kw); e != nil {
			kw = kw[:e[0]]
		}
		kw = strings.Join(strings.Fields(kw), " ")
		if n := len(regexp.MustCompile(`[,;]`).Split(kw, -1)); kw != "" && n <= 15 {
			s += fmt.Sprintf("Keyword count: %d (counted by software: %q)\n", n, kw)
		}
	}
	return s
}
