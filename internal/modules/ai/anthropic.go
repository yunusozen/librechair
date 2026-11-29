package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"github.com/librechair/librechair/internal/platform/aiinfo"
)

const (
	anthropicMaxTokens = 32000
	anthropicTimeout   = 10 * time.Minute
)

// AnthropicAnalyzer sends the paper to Claude (Messages API, streaming, structured outputs).
type AnthropicAnalyzer struct {
	client anthropic.Client
	model  string
	effort string
}

func NewAnthropicAnalyzer(apiKey, model, effort string) *AnthropicAnalyzer {
	if model == "" {
		model = "claude-opus-5-5"
	}
	return &AnthropicAnalyzer{
		client: anthropic.NewClient(option.WithAPIKey(apiKey), option.WithMaxRetries(2)),
		model:  model,
		effort: effort,
	}
}

// buildParams builds the request: PDF document block first, then the context text; adaptive thinking,
// effort, a JSON schema output format and server-side refusal fallbacks.
func buildParams(model, effort string, in Input) anthropic.BetaMessageNewParams {
	p := anthropic.BetaMessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: anthropicMaxTokens,
		System:    []anthropic.BetaTextBlockParam{{Text: systemPrompt}},
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(
				anthropic.NewBetaDocumentBlock(anthropic.BetaBase64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(in.PDF)}),
				anthropic.NewBetaTextBlock(userText(in)),
			),
		},
		Thinking: anthropic.BetaThinkingConfigParamUnion{OfAdaptive: &anthropic.BetaThinkingConfigAdaptiveParam{}},
		OutputConfig: anthropic.BetaOutputConfigParam{
			Format: anthropic.BetaJSONOutputFormatParam{Schema: resultSchema()},
		},
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
	}
	switch e := anthropic.BetaOutputConfigEffort(strings.ToLower(strings.TrimSpace(effort))); e {
	case anthropic.BetaOutputConfigEffortLow, anthropic.BetaOutputConfigEffortMedium, anthropic.BetaOutputConfigEffortHigh,
		anthropic.BetaOutputConfigEffortXhigh, anthropic.BetaOutputConfigEffortMax:
		p.OutputConfig.Effort = e
	default:
		p.OutputConfig.Effort = anthropic.BetaOutputConfigEffortHigh
	}
	return p
}

func (a *AnthropicAnalyzer) Analyze(ctx context.Context, in Input) (Output, error) {
	ctx, cancel := context.WithTimeout(ctx, anthropicTimeout)
	defer cancel()

	stream := a.client.Beta.Messages.NewStreaming(ctx, buildParams(a.model, a.effort, in))
	defer stream.Close()
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		if err := msg.Accumulate(stream.Current()); err != nil {
			return Output{}, &retryableError{Message: "The AI response stream could not be read.", Err: err}
		}
	}
	if err := stream.Err(); err != nil {
		return Output{}, classifyAPIError(ctx, err)
	}
	return parseMessage(&msg, a.model)
}

// parseMessage checks the stop reason before reading content and converts the JSON result.
func parseMessage(msg *anthropic.BetaMessage, requestedModel string) (Output, error) {
	in, out := usageTotals(msg)
	model := string(msg.Model)
	if model == "" {
		model = requestedModel
	}
	switch msg.StopReason {
	case anthropic.BetaStopReasonEndTurn:
	case anthropic.BetaStopReasonRefusal:
		m := "The AI model declined to analyse this paper"
		if c := string(msg.StopDetails.Category); c != "" {
			m += " (safety category: " + c + ")"
		}
		return Output{}, &usageError{permanent(m + "."), in, out, model}
	case anthropic.BetaStopReasonMaxTokens:
		return Output{}, &usageError{permanent("The AI response was cut off because it reached the output limit."), in, out, model}
	case anthropic.BetaStopReasonModelContextWindowExceeded:
		return Output{}, &usageError{permanent("The paper is too long for the AI model's context window."), in, out, model}
	default:
		return Output{}, &usageError{&retryableError{Message: "The AI model stopped unexpectedly (" + string(msg.StopReason) + ")."}, in, out, model}
	}

	// After a mid-stream fallback, only the content after the last fallback block is the answer.
	var text strings.Builder
	for _, b := range msg.Content {
		switch b.Type {
		case "fallback":
			text.Reset()
		case "text":
			text.WriteString(b.Text)
		}
	}
	var res aiinfo.Result
	if err := json.Unmarshal([]byte(text.String()), &res); err != nil {
		return Output{}, &usageError{&retryableError{Message: "The AI response was not valid JSON.", Err: err}, in, out, model}
	}
	return Output{Result: normalize(res), Model: model, InputTokens: in, OutputTokens: out}, nil
}

// usageTotals sums every attempt (fallback attempts are listed in usage.iterations).
func usageTotals(msg *anthropic.BetaMessage) (in, out int) {
	if len(msg.Usage.Iterations) > 0 {
		for _, it := range msg.Usage.Iterations {
			in += int(it.InputTokens + it.CacheCreationInputTokens + it.CacheReadInputTokens)
			out += int(it.OutputTokens)
		}
		return in, out
	}
	u := msg.Usage
	return int(u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens), int(u.OutputTokens)
}

// usageError carries the tokens billed for a call that did not produce a result.
type usageError struct {
	err          error
	inputTokens  int
	outputTokens int
	model        string
}

func (e *usageError) Error() string { return e.err.Error() }
func (e *usageError) Unwrap() error { return e.err }

// classifyAPIError maps SDK errors to retryable or permanent failures with chair-readable messages.
func classifyAPIError(ctx context.Context, err error) error {
	var apierr *anthropic.Error
	if errors.As(err, &apierr) {
		code := apierr.StatusCode
		switch {
		case code == http.StatusUnauthorized:
			return permanent("The AI provider rejected the API key. Check ANTHROPIC_API_KEY.")
		case code == http.StatusForbidden:
			return permanent("The AI provider denied access for this API key.")
		case code == http.StatusNotFound:
			return permanent("The configured AI model was not found. Check AI_MODEL.")
		case code == http.StatusRequestEntityTooLarge:
			return permanent("The paper is too large for the AI provider.")
		case code == http.StatusPaymentRequired:
			return permanent("The AI provider account has a billing problem.")
		case code == http.StatusBadRequest:
			return permanent("The AI provider rejected the request (the PDF may be unreadable, encrypted or over 600 pages).")
		case code == http.StatusTooManyRequests:
			return &retryableError{Message: "The AI provider's rate limit was reached.", Err: fmt.Errorf("status %d", code)}
		case code >= 500:
			return &retryableError{Message: "The AI provider is temporarily unavailable.", Err: fmt.Errorf("status %d", code)}
		default:
			return &retryableError{Message: fmt.Sprintf("The AI provider returned an error (HTTP %d).", code), Err: fmt.Errorf("status %d", code)}
		}
	}
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
		return &retryableError{Message: "The AI analysis timed out.", Err: err}
	}
	return &retryableError{Message: "Could not reach the AI provider.", Err: err}
}
