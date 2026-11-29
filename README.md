# LibreChair

Open-source, self-hosted conference management for academic conferences: calls for papers,
submissions, peer review with optional AI assistance, decisions, acceptance letters and
participation certificates. One installation hosts many conferences; organising committees
apply, a site administrator approves, and recurring editions (for example an April and a May
edition every year) are cloned from the previous one.

## Features

**Conferences**
- Conference requests by organising committees, approval by site administrators
- Series and editions; clone the next edition with shifted dates, tracks, topics, committee and templates
- Phases (draft, open, review, decisions, camera-ready, finished), deadlines in the conference time zone
- Tracks, topics, program committee with roles and expertise, email invitations

**Submissions**
- Submission form with ordered author list, corresponding and presenting authors, keywords, topics
- Private PDF storage with version history, supplementary files (PDF/ZIP), camera-ready uploads
- Edit and withdraw until the deadline; confirmation emails

**Reviewing**
- Single- or double-blind review; author data is removed server-side for reviewers
- Bidding, conflicts of interest (automatic co-author and same-institution detection, declared, chair-set)
- Manual and automatic assignment (bids, topic match, load balancing, review limits)
- Review form with scores, comments to authors and confidential comments; drafts with autosave
- PC discussion with anonymous labels; due-soon and overdue reminders

**AI assistance (optional)**
- Each paper is analysed by Claude: summary, key points and a draft review for reviewers, who edit it
  and submit their own review
- Chair-only checks: anonymity problems, scope and format issues
- Off by default, per conference; no data leaves the server without an API key configured

**Decisions and documents**
- Decision screen with score-based sorting and bulk actions; authors see nothing until notified
- Decision emails with the chair's note and (optionally) the reviews
- Acceptance letters and participation certificates as PDF from your own HTML templates
  (letterhead or frame image, signature), emailed as attachment and downloadable by link
- Public verification page and QR code on every document; revocation and re-issue

**Email**
- Every email is logged; per-conference template editor with placeholders and preview
- Bulk email to audiences (all authors, accepted authors, presenters, PC members, reviewers with pending reviews)

## Stack

Go modular monolith (`internal/modules/*`) with PostgreSQL and a Postgres-backed job queue,
React + TypeScript frontend (`web/`) embedded into the Go binary, HTML-to-PDF through
Gotenberg (or a local Chrome), Anthropic Claude for AI assistance. Plan and architecture:
[`docs/PLAN.md`](docs/PLAN.md) (Turkish). Conventions: [`CLAUDE.md`](CLAUDE.md).

## Deploy

See [`docs/DEPLOYMENT.md`](docs/DEPLOYMENT.md). In short:

```bash
cp deploy/env.example .env      # edit SITE_URL, POSTGRES_PASSWORD, SMTP, SITE_DOMAIN
docker compose --profile https up -d --build
docker compose run --rm app createadmin
```

A guide for organisers is in [`docs/USER-GUIDE.md`](docs/USER-GUIDE.md).

## Develop

Requirements: Go 1.27+, Node 22+, PostgreSQL 16+, sqlc.

```bash
cp .env.example .env              # emails are printed to the log while SMTP_HOST is empty
createdb librechair && createdb librechair_test
make web-install
make run                          # API on :8080 (applies migrations, runs background jobs)
make web-dev                      # UI on http://localhost:5173 (proxies /api to :8080)
make createadmin                  # create a site administrator
```

Set `AI_PROVIDER=fake` in `.env` to try the AI features without an API key (canned output).
Other targets: `make gen` (sqlc + OpenAPI code generation), `make test`, `make check`.

The API is described per module in `api/*.yaml` (OpenAPI 3); `make gen` regenerates the Go
server code and the TypeScript client types.

## License

LibreChair is free software, released under the [GNU General Public License v3.0](LICENSE)
(GPL-3.0-or-later). You may use, study, share and modify it; distributed versions must remain
under the same license.
