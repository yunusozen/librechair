package ai

import (
	"strings"
	"testing"
)

func TestAbstractLine(t *testing.T) {
	page := "Title\nAuthors\n\nAbstract—" + strings.Repeat("word ", 60) + "vari-\nability end.\nIndex Terms—machine learning, network security, three to six\nkeywords\n\nI. INTRODUCTION\nText"
	got := abstractLine(page)
	if !strings.Contains(got, "Abstract word count: 62") {
		t.Errorf("abstract count: %q", got)
	}
	if !strings.Contains(got, "Keyword count: 3") {
		t.Errorf("keyword count: %q", got)
	}
	if abstractLine("no such section") != "" {
		t.Error("expected empty")
	}
}
