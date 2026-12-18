package ai

import (
	"context"
	"fmt"
	"hash/fnv"
	"strings"

	"github.com/librechair/librechair/internal/platform/aiinfo"
)

// FakeModel is the model name recorded for simulated analyses.
const FakeModel = "simulated"

// FakeAnalyzer returns deterministic, obviously synthetic output derived from the title and abstract.
// It never touches the network (development and tests: AI_PROVIDER=fake).
type FakeAnalyzer struct{}

func (FakeAnalyzer) Analyze(ctx context.Context, in Input) (Output, error) {
	if err := ctx.Err(); err != nil {
		return Output{}, err
	}
	title := oneLine(in.Title)
	h := fnv.New32a()
	_, _ = h.Write([]byte(title + "\x00" + in.Abstract))
	seed := int(h.Sum32())
	score := func(lo, hi, salt int) *int { v := lo + (seed/(salt+1))%(hi-lo+1); return &v }

	abstract := oneLine(in.Abstract)
	if len(abstract) > 400 {
		abstract = abstract[:400] + "..."
	}
	warn := aiinfo.Warnings{Anonymity: []string{}, Scope: []string{}, Format: []string{}}
	if len(in.PDF) < 1024 {
		warn.Format = append(warn.Format, fmt.Sprintf("[Simulated] The PDF is very small (%d bytes); it may be incomplete.", len(in.PDF)))
	}
	if len(in.ConferenceTopics) == 0 {
		warn.Scope = append(warn.Scope, "[Simulated] The conference lists no topics, so scope could not be checked.")
	}
	out := aiinfo.Result{
		Summary: fmt.Sprintf("[Simulated AI output] This is placeholder text generated without a language model. "+
			"The paper \"%s\" is summarised here from its submission form only. Abstract: %s", title, abstract),
		KeyPoints: []string{
			"[Simulated] Main claim restated from the title: " + title + ".",
			"[Simulated] The evaluation was not actually read; check the experiments yourself.",
			"[Simulated] Keywords: " + orNone(joinClean(in.Keywords)) + ".",
		},
		Draft: aiinfo.Draft{
			Summary:              "[Simulated AI output] The paper presents " + title + ".",
			Strengths:            "[Simulated] The topic is clearly stated in the title and abstract.",
			Weaknesses:           "[Simulated] No real analysis was performed; this draft is a placeholder.",
			CommentsToAuthors:    "[Simulated AI output] Please clarify the contribution and compare against relevant prior work.",
			ConfidentialComments: "",
			OverallScore:         score(-3, 3, 0),
			Confidence:           score(1, 5, 1),
			Originality:          score(1, 5, 2),
			TechnicalQuality:     score(1, 5, 3),
			Clarity:              score(1, 5, 4),
			Relevance:            score(1, 5, 5),
		},
		Warnings: warn,
		Tr: aiinfo.Translation{
			Summary:   fmt.Sprintf("[Simüle] Bu metin bir dil modeli kullanılmadan üretilmiş yer tutucudur. \"%s\" makalesi yalnızca başvuru formundan özetlenmiştir.", title),
			KeyPoints: []string{"[Simüle] Gerçek bir analiz yapılmadı; deneyleri kendiniz kontrol edin."},
			Draft: aiinfo.DraftText{
				Summary:           "[Simüle] Makale şunu sunuyor: " + title + ".",
				Strengths:         "[Simüle] Konu başlık ve özette açıkça belirtilmiş.",
				Weaknesses:        "[Simüle] Gerçek bir analiz yapılmadı; bu taslak yer tutucudur.",
				CommentsToAuthors: "[Simüle] Lütfen katkıyı netleştirin ve ilgili çalışmalarla karşılaştırın.",
			},
			Warnings: aiinfo.Warnings{Anonymity: []string{}, Scope: []string{}, Format: []string{}},
		},
	}
	words := len(strings.Fields(in.Abstract)) + len(strings.Fields(title))
	return Output{Result: out, Model: FakeModel, InputTokens: 1000 + words, OutputTokens: 500}, nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

var _ FormatChecker = FakeAnalyzer{}

// CheckFormat returns a deterministic placeholder result.
func (FakeAnalyzer) CheckFormat(ctx context.Context, in FormatInput) (FormatOutput, error) {
	if err := ctx.Err(); err != nil {
		return FormatOutput{}, err
	}
	status, detail := "pass", fmt.Sprintf("[Simulated] %d pages.", in.Pages)
	if in.Pages > 6 {
		status, detail = "fail", fmt.Sprintf("[Simulated] %d pages; the limit is 6.", in.Pages)
	}
	return FormatOutput{Model: FakeModel, InputTokens: 1000, OutputTokens: 300, Result: FormatResult{
		Summary:   "[Simulated AI output] Only the page count was looked at.",
		SummaryTr: "[Simüle] Yalnızca sayfa sayısına bakıldı.",
		Checks:    []formatItem{{Name: "Page count", Status: status, Detail: detail, DetailTr: detail}},
	}}, nil
}
