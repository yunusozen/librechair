# LibreChair — working conventions

Open-source conference management system (EasyChair alternative). Plan: `docs/PLAN.md` (Turkish).
UI and code are **English only** (no i18n).

## Stack
- Backend: Go (modular monolith), chi, pgx + sqlc, goose migrations, river (Postgres job queue), go-mail.
- Frontend: `web/` React 19 + TypeScript + Vite, TanStack Router + Query, Tailwind v4, openapi-fetch.
- DB: PostgreSQL 17. PDF: Gotenberg (prod) / local Chrome (dev). AI: anthropic-sdk-go.

## Layout
```
cmd/librechair/            entrypoint: serve | worker | migrate | createadmin
internal/platform/*        shared infrastructure (owned by lead)
internal/modules/<name>/   one bounded context per module
  module.go   wiring: routes, jobs, event subscriptions
  handler.go  HTTP <-> service (implements generated StrictServerInterface)
  service.go  business rules (no HTTP types)
  queries.sql sqlc queries  ->  db/ (generated, do not edit)
  api.gen.go  generated from api/<name>.yaml (do not edit)
db/migrations/             goose SQL, numbered; one file per change
api/<module>.yaml          OpenAPI 3.0.3 per module; merged to api/openapi.gen.yaml for the web client
web/src/features/<area>/   React feature folders
```

## Rules
- Modules never read/write another module's tables. Cross-module calls go through the
  other module's exported `Service` interface or through events (`internal/platform/events`).
- Every endpoint enforces authorization in the service layer (conference role checks via
  `internal/platform/authz`). Double-blind: strip author data server-side.
- Uploaded files are private; stream them through permission-checked handlers.
- Schema changes: add a new migration file, never edit an applied one.
- Schema names in a module's OpenAPI file are prefixed per module where collision is possible.
- After changing SQL or OpenAPI: `make gen`. Before finishing: `make check` (vet + test + web typecheck).

## Deployment
- Docker: `Dockerfile` (one image: serve | worker), `docker-compose.yml` (app, worker, db, gotenberg, optional caddy), `deploy/env.example`.
- Docs: `docs/DEPLOYMENT.md` (operators), `docs/USER-GUIDE.md` (organisers).

## Commands
- `make dev-db` (local Postgres must be running), `make migrate`, `make gen`, `make run`, `make web-dev`, `make test`, `make check`
- Local Postgres: `LC_ALL=en_US.UTF-8 pg_ctl -D /opt/homebrew/var/postgresql@17 start`
