# MailCatcher

A tiny, **concurrency-correct** SMTP catch-all with a **Mailpit-compatible HTTP API**. Built to
replace Mailpit in E2E test suites that drive it from many parallel workers.

## Why

Mailpit is great for local dev, but its SQLite-backed store **deadlocks under concurrent
`search` + `delete` + SMTP-ingest load** — exactly the pattern a parallel Playwright suite produces.
Symptom: the HTTP API stops responding (while the static root keeps serving, so Docker's healthcheck
still reports "healthy") and the test run hangs indefinitely. Tuning (`MP_MAX_MESSAGES`, in-memory
db) did not help — the deadlock is concurrency-fundamental, not store-size.

MailCatcher keeps everything in memory behind a single `sync.RWMutex`, holds no lock across I/O, and
does no nested locking — so it **cannot deadlock**, and it has no full-text index to go stale. Tests
only need: store a message, find by recipient/subject, fetch by id, delete by id/recipient — no
search engine required.

## Run

```bash
# From source
go run . serve --smtp :1026 --http :8026

# Built binary
go build -o mailcatcher . && ./mailcatcher serve

# Docker (host :1026 SMTP, :8026 HTTP — same ports as the JMP Mailpit)
docker compose up

# Pre-built image (GHCR)
docker run -d --name mailcatcher \
  -p 1026:1025 -p 8026:8025 \
  ghcr.io/radepopovic/mailcatcher:latest
```

Open the viewer at <http://localhost:8026/>.

Published images: `ghcr.io/radepopovic/mailcatcher` (`:latest` tracks `main`; version tags on `v*` releases).

### Configuration

| Flag | Env | Default | Meaning |
|---|---|---|---|
| `--smtp` | `MC_SMTP_ADDR` | `:1025` | SMTP listen address |
| `--http` | `MC_HTTP_ADDR` | `:8025` | HTTP API + viewer address |
| `--max-messages` | `MC_MAX_MESSAGES` | `5000` | Cap (oldest evicted); `0` = unbounded |
| `--log-level` | `MC_LOG_LEVEL` | `info` | zerolog level |
| `--log-pretty` | `MC_LOG_PRETTY` | `true` | Pretty console logs |

## HTTP API (Mailpit-compatible subset)

| Method | Path | Notes |
|---|---|---|
| `GET` | `/api/v1/info` | `{ "Version", "Messages" }` |
| `GET` | `/api/v1/messages?limit=N` | List, newest first |
| `GET` | `/api/v1/search?query=Q&limit=N` | Query terms: `to:"x"`, `to:@domain`, `subject:"y"`, `from:"z"`, bare words (AND) |
| `GET` | `/api/v1/message/{id}` | Full message incl. `HTML` / `Text` |
| `DELETE` | `/api/v1/messages` | Body `{"IDs":[...]}`; empty/no body = delete all |
| `DELETE` | `/api/v1/search?query=Q` | Delete matches (empty query = no-op) |
| `GET` | `/` | Minimal HTML viewer |

Existing Mailpit clients work unchanged — point them at MailCatcher's base URL.

## Using Mailpit for dev + MailCatcher for tests

Run them side by side on different ports:

- **Mailpit** (dev UI) on its usual host ports, e.g. `1026`/`8026`.
- **MailCatcher** (Playwright) on e.g. `1027`/`8027`:
  ```bash
  ./mailcatcher serve --smtp :1027 --http :8027
  ```
  Then for test runs only, point the backend's SMTP (`email_provider.port`) and Playwright's
  `MAILPIT_BASE_URL` at `1027` / `http://localhost:8027`.

If you prefer one tool everywhere, just run MailCatcher on `1026`/`8026` and drop Mailpit.

## Layout

```
cmd/            cobra CLI (serve)
internal/store  in-memory store (RWMutex) — the concurrency-correct core
internal/smtpsrv go-smtp backend + RFC-5322/MIME parsing
internal/httpsrv Mailpit-compatible HTTP API + viewer
```
