package ai

import (
	"context"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/riverqueue/river"

	"github.com/librechair/librechair/internal/platform/config"
	"github.com/librechair/librechair/internal/platform/events"
	"github.com/librechair/librechair/internal/platform/httpx"
	"github.com/librechair/librechair/internal/platform/queue"
)

type Module struct {
	Service *Service
	h       *handler
}

// NewModule registers the analysis worker and the paper upload subscription.
func NewModule(svc *Service, q *queue.Queue, bus *events.Bus) *Module {
	river.AddWorker(q.Workers, &analyzeWorker{svc: svc})
	river.AddWorker(q.Workers, &formatWorker{svc: svc})
	events.Subscribe(bus, "ai", func(ctx context.Context, e events.PaperUploaded) error {
		return svc.OnPaperUploaded(ctx, e.SubmissionID, e.FileID, e.Kind)
	})
	return &Module{Service: svc, h: &handler{svc: svc}}
}

// AnalyzerFromConfig builds the configured provider; nil when AI is not available on this server
// (no API key), in which case the module serves its endpoints but never queues analyses.
func AnalyzerFromConfig(cfg config.Config) (Analyzer, Options) {
	opts := Options{Available: cfg.AIAvailable(), Model: cfg.AIModel, MaxPDFMB: cfg.AIMaxPDFMB}
	if !opts.Available {
		return nil, opts
	}
	if cfg.AIProvider == "fake" {
		opts.Model = FakeModel
		return FakeAnalyzer{}, opts
	}
	return NewAnthropicAnalyzer(cfg.AnthropicAPIKey, cfg.AIModel, cfg.AIEffort), opts
}

// Routes mounts the generated router, so every operation in api/ai.yaml is served.
func (m *Module) Routes(r chi.Router) {
	HandlerWithOptions(m.h, ChiServerOptions{
		BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			httpx.WriteError(w, r, httpx.BadRequest(err.Error()))
		},
	})
}
