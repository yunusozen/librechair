package notification

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// Chair templates cannot burn CPU without output (empty loops, recursive templates) or grow without
// bound; ordinary templates are unaffected.
func TestTemplateLimits(t *testing.T) {
	data := map[string]any{"Name": "Ada", "N": 3}
	for _, src := range []string{
		`{{range 1000000000}}{{end}}`,
		`{{range 100000}}{{range 100000}}{{end}}{{end}}`,
		`{{define "a"}}{{template "a" .}}{{template "a" .}}{{end}}{{template "a" .}}`,
	} {
		start := time.Now()
		_, err := renderStrict("body", src, data)
		if !errors.Is(err, errTemplateSlow) {
			t.Errorf("%s: %v", src, err)
		}
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s: took %s", src, d)
		}
	}
	if _, err := renderStrict("body", `{{range 300}}{{printf "%01000d" 0}}{{end}}`, data); !errors.Is(err, errEmailTooLarge) {
		t.Errorf("large output: %v", err)
	}
	out, err := renderStrict("body", `Dear {{.Name}},{{range .N}} x{{end}}{{if .Name}} ok{{end}}`, data)
	if err != nil || out != "Dear Ada, x x x ok" {
		t.Errorf("%q %v", out, err)
	}
	if _, err := renderStrict("body", `{{lcStep}}`, data); err == nil || !strings.Contains(err.Error(), "not defined") {
		t.Errorf("internal step function reachable: %v", err)
	}
}
