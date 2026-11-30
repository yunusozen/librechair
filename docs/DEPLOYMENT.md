# Deploying LibreChair

LibreChair runs as one Docker image with two roles (web server and background worker) next to
PostgreSQL and Gotenberg (HTML to PDF). Everything is defined in `docker-compose.yml`.

## Requirements

- A Linux server with Docker Engine and the Compose plugin (2 CPU, 4 GB RAM is plenty for a
  conference with a few hundred submissions; Gotenberg uses most of the memory when rendering PDFs)
- A domain name pointing to the server, ports 80 and 443 open (for automatic HTTPS), or an existing
  reverse proxy (for example the university's nginx)
- An SMTP account for sending email (the university mail server works well)
- Optional: an Anthropic API key for AI reviewer assistance

## First installation

```bash
git clone <repository> librechair && cd librechair
cp deploy/env.example .env
```

Edit `.env`:

| Setting | What to put |
|---|---|
| `SITE_URL` | Public address, e.g. `https://conference.example.edu`. Used in emails, QR codes and verification links, so get it right before issuing documents. |
| `POSTGRES_PASSWORD` | A long random string (`openssl rand -hex 24`). |
| `SITE_DOMAIN` | The host name for the automatic certificate (same host as `SITE_URL`). |
| `SMTP_*`, `MAIL_FROM` | Your mail server. Port 587 with `SMTP_TLS=starttls`, or 465 with `tls`. |
| `TRUST_PROXY` | `true` when users reach the app only through Caddy or your reverse proxy (the default setup). |
| `ANTHROPIC_API_KEY` | Optional. Without it AI assistance is unavailable everywhere. |

Start everything with automatic HTTPS:

```bash
docker compose --profile https up -d --build
```

Or, if you already run a reverse proxy on the same machine, start without Caddy and point the
proxy to `127.0.0.1:8080` (it must set `X-Forwarded-For` and allow request bodies of about 120 MB):

```bash
docker compose up -d --build
```

Create the first site administrator:

```bash
docker compose run --rm app createadmin
```

It asks for email, name and password. Alternatively set `ADMIN_EMAIL`, `ADMIN_PASSWORD`,
`ADMIN_FIRST_NAME`, `ADMIN_LAST_NAME` in `.env`, run the same command, then remove the password
from `.env`. Sign in at `SITE_URL`; the administrator sees the **Admin** menu with conference requests.

Check the logs once:

```bash
docker compose logs app worker | tail -50
```

Warnings about `SMTP_HOST` or a non-https `SITE_URL` mean the configuration is not production-ready.

## How it fits together

| Service | Role |
|---|---|
| `app` | Web server and API on port 8080; applies database migrations on start |
| `worker` | Background jobs: email delivery with retries, AI analyses, reminder emails (hourly), automatic acceptance letters |
| `db` | PostgreSQL 17 (data in the `db` volume) |
| `gotenberg` | Renders letters and certificates to PDF; reachable only inside the compose network |
| `caddy` | Optional HTTPS reverse proxy (`--profile https`) |

Uploaded papers, generated PDFs and template images are stored in the `storage` volume and are
never served directly: every download goes through a permission check (public document links use
unguessable tokens).

## Updating

```bash
git pull
docker compose --profile https up -d --build
```

Migrations run automatically when the new `app` container starts; the worker waits for it.
Take a backup first (below).

## Backups

Back up both the database and the file storage, at the same time:

```bash
docker compose exec -T db pg_dump -U librechair -Fc librechair > librechair-$(date +%F).dump
docker run --rm -v librechair_storage:/data -v "$PWD":/backup alpine \
  tar czf /backup/librechair-storage-$(date +%F).tar.gz -C /data .
```

(The volume name is `<project>_storage`; check it with `docker volume ls`.)

Restore into a fresh installation:

```bash
docker compose up -d db
docker compose exec -T db pg_restore -U librechair -d librechair --clean --if-exists < librechair-2027-04-01.dump
docker run --rm -v librechair_storage:/data -v "$PWD":/backup alpine \
  tar xzf /backup/librechair-storage-2027-04-01.tar.gz -C /data
docker compose --profile https up -d
```

## Email

All emails are written to the database first and sent by the worker, which retries on failure.
Chairs can see every email of their conference (with its delivery status) under **Emails → Log**.
While `SMTP_HOST` is empty, emails are only printed to the worker log; use this for testing.

Use an address on your own domain in `MAIL_FROM` and make sure the mail server is allowed to send
for it (SPF/DKIM), otherwise messages end up in spam.

### Cloudflare Email Sending

If your domain is on Cloudflare you can send through Cloudflare Email Sending (Workers Paid plan
needed to reach arbitrary recipients):

1. Cloudflare dashboard → Email Service → Email Sending → **Onboard Domain** (adds SPF, DKIM, DMARC
   and bounce records automatically).
2. Create an API token with only **Account → Email Sending → Edit** (optionally restricted to the
   server's IP address).
3. In `.env`: `MAIL_TRANSPORT=cloudflare`, `CLOUDFLARE_ACCOUNT_ID=<id from the dashboard URL>`,
   `CLOUDFLARE_EMAIL_TOKEN=<token>`, `MAIL_FROM=Conference <no-reply@your-domain>`.

This uses HTTPS (port 443), so it also works on hosts that block outbound SMTP ports — Hetzner Cloud,
for example, blocks ports 25 and 465 on new servers. Cloudflare's SMTP endpoint (`smtp.mx.cloudflare.net`,
port 465, user `api_token`) works too where port 465 is open.

### Announcements and sending limits

Chairs can send an announcement (e.g. a call for papers) to a pasted mailing list (**Emails → Send
email → External mailing list**). These emails are not sent at once: a dispatcher in the worker hands
`MAIL_ANNOUNCE_PER_MINUTE` of them (default 2) to delivery every minute, and at most
`MAIL_ANNOUNCE_DAILY_LIMIT` (default 100, `0` pauses announcements) per UTC day across all
conferences. Keep the daily limit well below your provider's quota, so account and conference emails
(which are never throttled) still go out. Start low with a new sending domain and raise the limit over
a few days; change the values in `.env` and restart the `worker` service.

Replies go to the conference's contact email (Reply-To). If the provider answers with a rate-limit
error, the announcement goes back to the waiting queue instead of failing.

Announcements can go through a different provider than everything else: set
`ANNOUNCE_MAIL_TRANSPORT` (`smtp` or `cloudflare`) and the matching `ANNOUNCE_SMTP_*` (or
`ANNOUNCE_CLOUDFLARE_ACCOUNT_ID` / `ANNOUNCE_CLOUDFLARE_EMAIL_TOKEN`) values, plus optionally
`ANNOUNCE_MAIL_FROM`. For example, keep account and conference email on Cloudflare and send calls for
papers through Amazon SES over SMTP (`email-smtp.<region>.amazonaws.com`, port 587, `starttls`; verify
the sending domain with SES's DKIM records first). SMTP throttling replies (`421`/`454` with
"throttling", "rate" or "quota") count as rate limits, so announcements are requeued rather than failed.

Each announcement carries an unsubscribe link and `List-Unsubscribe` headers (one-click, RFC 8058;
needs an `https://` `SITE_URL`). Unsubscribed and permanently bounced addresses are kept in the
`email_suppressions` table and never receive announcements again; a list sent twice to the same
conference skips addresses that already got it.

## AI reviewer assistance

With `ANTHROPIC_API_KEY` set, chairs can turn on AI assistance per conference (Settings → AI
assistance). Every uploaded paper is then sent as a PDF to the Anthropic API and analysed once per
version. Reviewers see a summary and a draft review; chairs also see anonymity, scope and format
checks. Token usage is shown on the chair's **AI assistant** page. Without a key nothing is sent.

Inform authors in your call for papers if you enable it. `AI_MODEL` defaults to
`claude-opus-5-5`; `AI_MAX_PDF_MB` skips very large files.

## PDF rendering

Letters and certificates are rendered by Gotenberg from HTML templates that chairs can edit.
Templates are static: LibreChair adds a Content-Security-Policy that blocks scripts, network and
file access, and Gotenberg runs with JavaScript disabled. Images (letterhead, signature, QR code)
are embedded as data URIs. Outside Docker, a locally installed Chrome is used instead
(`CHROME_PATH`, or auto-detected).

## Without Docker

Build a single binary and run it under systemd with a local PostgreSQL:

```bash
make web-install web-build
CGO_ENABLED=0 go build -o librechair ./cmd/librechair
./librechair serve         # set the environment variables from deploy/env.example
```

For larger installations run `librechair worker` as a separate service and set
`RUN_WORKER_IN_PROCESS=false` for `serve`.

## Security checklist

- `SITE_URL` uses https and `SECURE_COOKIES=true` (default in production)
- Port 8080 is not reachable from the internet when `TRUST_PROXY=true` (the compose file binds it to 127.0.0.1)
- Strong `POSTGRES_PASSWORD`; the database port is not published
- Regular, tested backups of both volumes
- Keep the server and images up to date (`docker compose pull`, `--build`)
