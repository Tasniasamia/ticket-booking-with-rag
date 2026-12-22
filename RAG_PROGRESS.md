# RAG implementation — progress checkpoint

## Status

| Part | Status |
|---|---|
| Backend RAG module (`backend-2/internal/rag`) | Implemented |
| Backend wiring (`config.go`, `routes.go`) | Implemented |
| Backend unit tests | Passing |
| Backend PostgreSQL integration test (JSONB store, local Postgres 18) | Passing |
| Real OpenRouter embeddings (`openai/text-embedding-3-small`, 1536 dims) | Verified working |
| Real OpenRouter chat model (`nvidia/nemotron-3-ultra-550b-a55b:free`) | Provider currently returns HTTP 400 "DEGRADED function cannot be invoked" |
| pgvector SQL path | Implemented, not yet integration-tested (local Postgres has no pgvector extension) |
| Frontend RAG widget / admin page / actions | **Not implemented yet** — frontend is unchanged from the supplied archive |
| Final ZIP / full regression run | Pending |

## What was added (backend)

- `backend-2/internal/rag/entity.go` — `rag_documents` and `rag_chunks` models (new tables only).
- `backend-2/internal/rag/dto/request.go`, `response.go` — request/response DTOs.
- `backend-2/internal/rag/errors.go` — typed errors (`ErrDisabled`, `ErrInvalidInput`, `ErrNotFound`, `ErrRateLimited`, `ErrUpstream`).
- `backend-2/internal/rag/chunker.go` — whitespace normalisation and rune-based overlapping chunking (Unicode/Bangla safe).
- `backend-2/internal/rag/provider.go` — OpenAI-compatible chat + embedding client using stdlib `net/http`; batching, retries on 429/5xx, safe errors, no vendor SDK.
- `backend-2/internal/rag/repository.go` — migrations, document CRUD, chunk storage, pgvector + JSONB search, stats.
- `backend-2/internal/rag/sources.go` — read-only collectors for approved events, approved blogs, active FAQs, public page settings and whitelisted public site settings.
- `backend-2/internal/rag/prompt.go` — grounded prompt builder with citations, context budget and untrusted-context rules.
- `backend-2/internal/rag/ratelimit.go` — in-process sliding-window rate limiter.
- `backend-2/internal/rag/service.go` — chat, ingestion, reindex, delete, list, sync/reconcile, retrieval test.
- `backend-2/internal/rag/handler.go` — Echo handlers and error mapping.
- `backend-2/internal/rag/register.go` — feature-flagged wiring; any RAG config/migration failure disables only RAG.
- `backend-2/internal/rag/*_test.go` — unit + integration tests.
- `backend-2/.env.rag.example` — env template (no secrets).

## Existing files modified

- `backend-2/internal/config/config.go` — added `RagConfig` and `RAG_*` env parsing. Existing fields untouched.
- `backend-2/internal/server/routes.go` — imported `internal/rag` and appended `rag.RAGRegisterRoutes` to the registrar list. Existing routes untouched.

No existing table, column, API handler, or response shape was changed.

## API endpoints added under `/api/v1`

Public:
- `GET /rag/status`
- `POST /rag/chat` — `{ question, language?, history? }` → `{ answer, citations, grounded, model }`

Admin (`Authorization: Bearer <admin JWT>`):
- `GET /rag/admin/documents` — paginated list; supports `search`, `status`, `source_type`, `language`, `page`, `limit`.
- `POST /rag/admin/documents` — `{ title, content, language?, source_url? }`.
- `DELETE /rag/admin/documents/:id`
- `POST /rag/admin/documents/:id/reindex`
- `POST /rag/admin/sync` — sync approved events/blogs, active FAQs, public page/site content and remove stale synced docs.
- `POST /rag/admin/search` — `{ query, top_k? }` retrieval-only test.

## Configuration notes

- `RAG_EMBEDDING_MODEL` and `RAG_EMBEDDING_DIMENSIONS` were blank in the supplied config. Verified with your OpenRouter key that `openai/text-embedding-3-small` works and returns 1536 dimensions; those are now the defaults in code and `.env.rag.example`.
- Your configured chat model `nvidia/nemotron-3-ultra-550b-a55b:free` is in the OpenRouter catalogue but currently fails upstream with HTTP 400 (`DEGRADED function cannot be invoked`). The code keeps it as configured; for local live testing a working free model was tried, but free-tier latency/rate limits make it unreliable. Recommend switching to a stable non-degraded model before enabling RAG.
- `RAG_ENABLED=false` means no RAG migration runs and no RAG DB calls are made; `/rag/chat` and admin RAG endpoints return 503, while `/rag/status` reports disabled.

## Test results so far

- `go build ./...` — passed.
- `go test ./internal/rag/...` — all unit tests passed (chunking, prompts, rate limiter, provider HTTP behaviour, service flows with fakes).
- PostgreSQL JSONB integration test — passed against a disposable local Postgres 18 database (migration, source collection, sync/idempotency, search, grounded chat with fakes, stale-doc reconciliation, secret exclusion).
- Live embeddings via OpenRouter — verified (1536 dimensions, tiny cost).
- Live chat test — blocked by the degraded configured model / slow free-tier fallback; needs a working chat model for final end-to-end verification.
- Existing app regression tests and frontend build — pending.

## How to run backend tests locally

```bash
cd backend-2
go test ./internal/rag/...
```

For the PostgreSQL integration test, set `RAG_TEST_DATABASE_URL` to a disposable PostgreSQL database (the test drops and recreates `rag_*`, `events`, `blogs`, `faqs`, `page_settings`, `settings` in that database only).

## Remaining work

1. Frontend: `src/features/rag/*`, public chat widget in `(public)/layout.tsx`, admin `/admin/rag` page + menu item, i18n strings.
2. Resolve/confirm a working chat model.
3. Test pgvector path on a Neon branch/database that allows `CREATE EXTENSION vector`.
4. Full backend + frontend regression checks, docs, final ZIP.
