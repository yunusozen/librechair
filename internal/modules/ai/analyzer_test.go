package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/librechair/librechair/internal/platform/aiinfo"
)

func ip(v int) *int { return &v }

func TestNormalize(t *testing.T) {
	r := normalize(aiinfo.Result{
		Summary:   "  text  ",
		KeyPoints: []string{"a", " ", "", "b"},
		Draft: aiinfo.Draft{Summary: " s ", OverallScore: ip(7), Confidence: ip(0), Originality: ip(3), TechnicalQuality: ip(-2),
			Clarity: nil, Relevance: ip(9)},
		Warnings: aiinfo.Warnings{Anonymity: []string{"", "Author names appear on page 1"}, Scope: nil, Format: []string{"  "}},
	})
	if r.Summary != "text" || len(r.KeyPoints) != 2 || r.Draft.Summary != "s" {
		t.Fatalf("trim: %+v", r)
	}
	d := r.Draft
	if *d.OverallScore != 3 || *d.Confidence != 1 || *d.Originality != 3 || *d.TechnicalQuality != 1 || d.Clarity != nil || *d.Relevance != 5 {
		t.Fatalf("clamp: %+v", d)
	}
	if len(r.Warnings.Anonymity) != 1 || r.Warnings.Scope == nil || len(r.Warnings.Scope) != 0 || len(r.Warnings.Format) != 0 {
		t.Fatalf("warnings: %+v", r.Warnings)
	}
	if n := normalize(aiinfo.Result{Draft: aiinfo.Draft{OverallScore: ip(-5)}}).Draft.OverallScore; *n != -3 {
		t.Fatalf("low clamp: %d", *n)
	}
}

func TestBuildParams(t *testing.T) {
	in := Input{PDF: []byte("%PDF-1.7 test"), Title: "A Title", Abstract: "Abstract.", ConferenceName: "ICAI", ConferenceTopics: []string{"ML"},
		DoubleBlind: true, ChairInstructions: "Check the statistics carefully."}
	raw, err := json.Marshal(buildParams("claude-opus-5-5", "high", in))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Model     string `json:"model"`
		MaxTokens int    `json:"max_tokens"`
		Thinking  struct {
			Type         string `json:"type"`
			BudgetTokens *int   `json:"budget_tokens"`
		} `json:"thinking"`
		OutputConfig struct {
			Effort string `json:"effort"`
			Format struct {
				Type   string         `json:"type"`
				Schema map[string]any `json:"schema"`
			} `json:"format"`
		} `json:"output_config"`
		Fallbacks  any                     `json:"fallbacks"`
		ToolChoice any                     `json:"tool_choice"`
		System     []struct{ Text string } `json:"system"`
		Messages   []struct {
			Role    string `json:"role"`
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					Type      string `json:"type"`
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Model != "claude-opus-5-5" || body.MaxTokens != anthropicMaxTokens || body.Thinking.Type != "adaptive" || body.Thinking.BudgetTokens != nil {
		t.Fatalf("model/thinking: %s", raw)
	}
	if body.OutputConfig.Effort != "high" || body.OutputConfig.Format.Type != "json_schema" || body.OutputConfig.Format.Schema["type"] != "object" {
		t.Fatalf("output config: %s", raw)
	}
	if body.Fallbacks != "default" || body.ToolChoice != nil {
		t.Fatalf("fallbacks/tool_choice: %v %v", body.Fallbacks, body.ToolChoice)
	}
	if len(body.Messages) != 1 || body.Messages[0].Role != "user" || len(body.Messages[0].Content) != 2 {
		t.Fatalf("messages: %s", raw)
	}
	doc, txt := body.Messages[0].Content[0], body.Messages[0].Content[1]
	if doc.Type != "document" || doc.Source.Type != "base64" || doc.Source.MediaType != "application/pdf" || doc.Source.Data != "JVBERi0xLjcgdGVzdA==" {
		t.Fatalf("document block must come first: %+v", doc)
	}
	if txt.Type != "text" || !strings.Contains(txt.Text, "<chair_instructions>\nCheck the statistics carefully.\n</chair_instructions>") ||
		!strings.Contains(txt.Text, "double-blind") || !strings.Contains(txt.Text, "Conference topics: ML") {
		t.Fatalf("text block: %q", txt.Text)
	}
	if len(body.System) != 1 || !strings.Contains(body.System[0].Text, "never repeat the names") {
		t.Fatal("system prompt missing")
	}
	// every object in the schema is closed and lists all its properties as required
	var check func(path string, m map[string]any)
	check = func(path string, m map[string]any) {
		if m["type"] == "object" {
			props := m["properties"].(map[string]any)
			if m["additionalProperties"] != false || len(m["required"].([]any)) != len(props) {
				t.Fatalf("schema object %s not strict", path)
			}
			for k, v := range props {
				if pm, ok := v.(map[string]any); ok {
					check(path+"."+k, pm)
				}
			}
		}
	}
	check("$", body.OutputConfig.Format.Schema)

	// unknown effort falls back to high
	raw, _ = json.Marshal(buildParams("claude-opus-5-5", "turbo", in))
	if !strings.Contains(string(raw), `"effort":"high"`) {
		t.Fatalf("effort fallback: %s", raw)
	}
}

func message(t *testing.T, js string) *anthropic.BetaMessage {
	t.Helper()
	var m anthropic.BetaMessage
	if err := json.Unmarshal([]byte(js), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestParseMessage(t *testing.T) {
	result := `{"summary":"S","keyPoints":["k1","k2","k3"],"draft":{"summary":"d","strengths":"s","weaknesses":"w","commentsToAuthors":"c","confidentialComments":"","overallScore":5,"confidence":3,"originality":null,"technicalQuality":2,"clarity":4,"relevance":5},"warnings":{"anonymity":[""],"scope":[],"format":["Missing references"]}}`
	resJSON, _ := json.Marshal(result)
	m := message(t, `{"model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"thinking","thinking":"","signature":"x"},{"type":"text","text":`+string(resJSON)+`}],
		"usage":{"input_tokens":100,"cache_read_input_tokens":20,"output_tokens":50}}`)
	out, err := parseMessage(m, "claude-opus-5-5")
	if err != nil {
		t.Fatal(err)
	}
	if out.Result.Summary != "S" || *out.Result.Draft.OverallScore != 3 || len(out.Result.Warnings.Anonymity) != 0 || out.InputTokens != 120 || out.OutputTokens != 50 {
		t.Fatalf("parsed: %+v", out)
	}

	// after a fallback only the content after the last fallback block counts; usage sums all attempts
	m = message(t, `{"model":"claude-opus-5","stop_reason":"end_turn","content":[{"type":"text","text":"{\"summ"},{"type":"fallback","from":{"model":"claude-opus-5-5"},"to":{"model":"claude-opus-5"}},{"type":"text","text":`+string(resJSON)+`}],
		"usage":{"input_tokens":10,"output_tokens":5,"iterations":[{"type":"message","input_tokens":100,"output_tokens":3},{"type":"fallback_message","input_tokens":100,"output_tokens":40}]}}`)
	out, err = parseMessage(m, "claude-opus-5-5")
	if err != nil || out.Model != "claude-opus-5" || out.InputTokens != 200 || out.OutputTokens != 43 {
		t.Fatalf("fallback: %+v %v", out, err)
	}

	// refusal: permanent failure with a readable message, tokens kept
	m = message(t, `{"model":"claude-opus-5-5","stop_reason":"refusal","stop_details":{"type":"refusal","category":"bio","explanation":null},"content":[],"usage":{"input_tokens":7,"output_tokens":0}}`)
	_, err = parseMessage(m, "claude-opus-5-5")
	var perm *permanentError
	var ue *usageError
	if !errors.As(err, &perm) || !strings.Contains(userMessage(err), "declined") || !strings.Contains(userMessage(err), "bio") || !errors.As(err, &ue) || ue.inputTokens != 7 {
		t.Fatalf("refusal: %v", err)
	}
	m = message(t, `{"model":"claude-opus-5-5","stop_reason":"max_tokens","content":[{"type":"text","text":"{"}],"usage":{}}`)
	if _, err := parseMessage(m, "x"); !errors.As(err, &perm) || !strings.Contains(userMessage(err), "output limit") {
		t.Fatalf("max_tokens: %v", err)
	}
	m = message(t, `{"model":"claude-opus-5-5","stop_reason":"end_turn","content":[{"type":"text","text":"not json"}],"usage":{}}`)
	var re *retryableError
	if _, err := parseMessage(m, "x"); !errors.As(err, &re) {
		t.Fatalf("invalid json should be retried: %v", err)
	}
}

func TestClassifyAPIError(t *testing.T) {
	ctx := context.Background()
	cases := map[int]bool{http.StatusUnauthorized: false, http.StatusBadRequest: false, http.StatusNotFound: false,
		http.StatusTooManyRequests: true, http.StatusInternalServerError: true, 529: true}
	for status, retry := range cases {
		err := classifyAPIError(ctx, &anthropic.Error{StatusCode: status})
		var re *retryableError
		if errors.As(err, &re) != retry {
			t.Fatalf("status %d: retry=%v, got %v", status, retry, err)
		}
		if strings.Contains(userMessage(err), "sk-") {
			t.Fatal("message leaks a key")
		}
	}
	if err := classifyAPIError(ctx, errors.New("dial tcp: refused")); userMessage(err) != "Could not reach the AI provider." {
		t.Fatalf("transport: %v", err)
	}
}

func TestFakeAnalyzerDeterministic(t *testing.T) {
	in := Input{PDF: make([]byte, 2048), Title: "T", Abstract: "A", ConferenceTopics: []string{"ML"}}
	a, _ := FakeAnalyzer{}.Analyze(context.Background(), in)
	b, _ := FakeAnalyzer{}.Analyze(context.Background(), in)
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) || !strings.HasPrefix(a.Result.Summary, "[Simulated AI output]") || normalize(a.Result).Draft.OverallScore == nil {
		t.Fatalf("fake: %s", ja)
	}
}
