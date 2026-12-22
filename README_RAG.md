# Ticket Booking — RAG-ready archive

## What is included
- `backend-2/` — Go API with RAG module (fixed)
- `frontend-2/` — existing frontend (RAG UI not added yet)

## RAG fixes in this archive
1. pgvector missing → automatic fallback to jsonb (app no longer disables RAG)
2. Default vector store = jsonb
3. pgvector search applies min_score in SQL
4. Create/reindex partial failure returns HTTP 202 + document payload
5. Default free chat model: `nvidia/nemotron-3.5-lightning:free`

## Setup (backend)
1. Copy RAG vars into your real `.env`:

```bash
cd backend-2
cp .env.rag.example .env.rag   # or merge into existing .env
```

2. Put your OpenRouter key:

```env
RAG_ENABLED=true
RAG_LLM_API_KEY=sk-or-v1-YOUR_KEY
RAG_EMBEDDING_API_KEY=sk-or-v1-YOUR_KEY   # same key is fine; optional if LLM key set
RAG_LLM_MODEL=nvidia/nemotron-3.5-lightning:free
RAG_EMBEDDING_MODEL=openai/text-embedding-3-small
RAG_EMBEDDING_DIMENSIONS=1536
RAG_VECTOR_STORE=jsonb
```

3. Run backend as usual (`go run ./cmd` or air).

4. Admin: `POST /api/v1/rag/admin/sync` then test `POST /api/v1/rag/chat`.

## Free model note
- Chat: `nvidia/nemotron-3.5-lightning:free` (recommended free)
- Alternatives: `nvidia/nemotron-3.5-super-vl:free`, `z-ai/glm-5.3:free`
- Avoid degraded: `nvidia/nemotron-3-ultra-550b-a55b:free` (was returning HTTP 400)
- Free tier limits: ~20 req/min, ~50 req/day (higher after ~$10 credits)
