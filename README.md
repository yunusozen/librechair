# LibreChair

Open-source conference management system: calls for papers, submissions, peer review
(with AI-assisted draft reviews), decisions, acceptance letters and participation certificates.

- Backend: Go modular monolith (`internal/modules/*`), PostgreSQL, river job queue
- Frontend: React + TypeScript (`web/`), embedded into the Go binary for production
- Plan and roadmap: [`docs/PLAN.md`](docs/PLAN.md) · Conventions: [`CLAUDE.md`](CLAUDE.md)

## Status

Phase 1 (foundation) is done: accounts, email verification, sign-in, password reset and change,
profile, email outbox and delivery worker, database schema for all modules.
Next: conferences (requests, approval, editions), submissions, reviewing, AI, letters and certificates.

## Development

Requirements: Go 1.25+, Node 22+, PostgreSQL 16+, sqlc.

```bash
cp .env.example .env              # emails are printed to the server log while SMTP_HOST is empty
createdb librechair && createdb librechair_test
make web-install
make run                          # API on :8080 (applies migrations, runs background jobs)
make web-dev                      # UI on http://localhost:5173 (proxies /api to :8080)
make createadmin                  # create a site administrator
```

Other targets: `make gen` (sqlc + OpenAPI code generation), `make test`, `make check`.

## Production

`make web-build && go build ./cmd/librechair` produces a single binary that serves the API and the UI.
Run `librechair serve` (set `RUN_WORKER_IN_PROCESS=false` and run `librechair worker` separately for larger installs).
Docker Compose setup (app + PostgreSQL + Gotenberg) comes in a later phase.
