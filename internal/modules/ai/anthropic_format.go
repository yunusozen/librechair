package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/v2"
)

var _ FormatChecker = (*AnthropicAnalyzer)(nil)

// CheckFormat sends the camera-ready PDF (and the model paper, if any) with the rules to Claude.
func (a *AnthropicAnalyzer) CheckFormat(ctx context.Context, in FormatInput) (FormatOutput, error) {
	ctx, cancel := context.WithTimeout(ctx, anthropicTimeout)
	defer cancel()

	blocks := []anthropic.BetaContentBlockParamUnion{
		anthropic.NewBetaDocumentBlock(anthropic.BetaBase64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(in.PDF)}),
	}
	if len(in.Template) > 0 {
		blocks = append(blocks, anthropic.NewBetaDocumentBlock(anthropic.BetaBase64PDFSourceParam{Data: base64.StdEncoding.EncodeToString(in.Template)}))
	}
	blocks = append(blocks, anthropic.NewBetaTextBlock(formatUserText(in)))

	p := buildParams(a.model, a.effort, Input{})
	p.System = []anthropic.BetaTextBlockParam{{Text: formatSystemPrompt}}
	p.Messages = []anthropic.BetaMessageParam{anthropic.NewBetaUserMessage(blocks...)}
	p.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: formatSchema()}

	stream := a.client.Beta.Messages.NewStreaming(ctx, p)
	defer stream.Close()
	msg := anthropic.BetaMessage{}
	for stream.Next() {
		if err := msg.Accumulate(stream.Current()); err != nil {
			return FormatOutput{}, &retryableError{Message: "The AI response stream could not be read.", Err: err}
		}
	}
	if err := stream.Err(); err != nil {
		return FormatOutput{}, classifyAPIError(ctx, err)
	}
	text, model, inTok, outTok, err := messageText(&msg, a.model)
	if err != nil {
		return FormatOutput{}, err
	}
	var res FormatResult
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		return FormatOutput{}, &usageError{&retryableError{Message: "The AI response was not valid JSON.", Err: err}, inTok, outTok, model}
	}
	return FormatOutput{Result: normalizeFormat(res), Model: model, InputTokens: inTok, OutputTokens: outTok}, nil
}

// messageText checks the stop reason and returns the final text of the message (shared with parseMessage's rules).
func messageText(msg *anthropic.BetaMessage, requestedModel string) (text, model string, in, out int, err error) {
	in, out = usageTotals(msg)
	model = string(msg.Model)
	if model == "" {
		model = requestedModel
	}
	switch msg.StopReason {
	case anthropic.BetaStopReasonEndTurn:
	case anthropic.BetaStopReasonRefusal:
		return "", model, in, out, &usageError{permanent("The AI model declined to check this paper."), in, out, model}
	case anthropic.BetaStopReasonMaxTokens:
		return "", model, in, out, &usageError{permanent("The AI response was cut off because it reached the output limit."), in, out, model}
	case anthropic.BetaStopReasonModelContextWindowExceeded:
		return "", model, in, out, &usageError{permanent("The paper is too long for the AI model's context window."), in, out, model}
	default:
		return "", model, in, out, &usageError{&retryableError{Message: "The AI model stopped unexpectedly (" + string(msg.StopReason) + ")."}, in, out, model}
	}
	var b strings.Builder
	for _, c := range msg.Content {
		switch c.Type {
		case "fallback":
			b.Reset()
		case "text":
			b.WriteString(c.Text)
		}
	}
	return b.String(), model, in, out, nil
}
