# VerdictStream

A streaming multi-document AI evidence and grounded citation workbench built with **Go**, **PostgreSQL 16 (`tsvector` + `pg_trgm` + `pgvector`)**, **React 19**, **TypeScript**, and **Web Workers (`OffscreenCanvas` + transferable `ImageBitmap`)**.

VerdictStream solves the core engineering bottlenecks in legal, underwriting, and compliance document review: rendering 500-page mixed portrait/landscape PDF packets at **60fps** and **`0.000` CLS**, streaming grounded AI synthesis tokens over SSE linked directly to source-page bounding boxes, searching all 500 pages off the main thread in milliseconds, and handling human-in-the-loop review edits with optimistic UI and deterministic rollback on `500` or `409 Conflict` responses.

---

## Architecture

```
                         +---------------------------------------------------+
                         |     React 19 + TypeScript Workbench (10.1 KB gz)  |
                         |  - 0.000 CLS virtualized 500-page canvas viewport |
                         |  - GPU-composited bbox highlight overlay          |
                         |  - Isolated rAF-coalesced SSE citation stream     |
                         |  - Optimistic review queue + IndexedDB mutation   |
                         +---------+-----------------------+-----------------+
                                   |                       |
                    Transferable   |                       | Async index +
                    ImageBitmap    v                       v <10ms queries
                +--------------------------+   +---------------------------+
                | pageTile.worker.ts       |   | search.worker.ts          |
                | OffscreenCanvas 2D tile  |   | Inverted + prefix index   |
                | renderer + Abort cancel  |   | across 500p / 1,960 items |
                | + 24-page / 42MB LRU     |   +---------------------------+
                +------------+-------------+
                             | HTTP/JSON + Range PDF + SSE + ETag PATCH
                             v
+-----------------------------------------------------------------------------+
|                    Go 1.22 API & Retrieval Server                           |
|  - Pure-Go deterministic 500-page PDF 1.4 generator (mixed portrait/land.)  |
|  - Hybrid RRF engine (impact-ordered BM25 + trigrams + 128d semantic IVF)   |
|  - PostgreSQL 16 schema & single-query CTE RRF (migrations/001_schema.sql)  |
|  - Zero-copy flushed SSE streamer (GET /api/analyze/stream) + ctx cancel    |
|  - Optimistic annotations (ETag / If-Match 409 / Idempotency-Key / audit)   |
+-----------------------------------------------------------------------------+
```

### Key Engineering Decisions

1. **Zero-CLS 500-Page Mixed-Aspect Virtualization (`web/src/lib/virtualLayout.ts`):**
   - On initial boot, the browser fetches `/api/corpus/manifest` containing exact page dimensions (`612x792` portrait sheets and `792x612` landscape financial schedule exhibits) for all 500 pages.
   - All 500 scroll slots are pre-allocated before a single page rasterizes, mounting only 2 to 4 visible pages (`overscan: 1`) positioned with `transform: translate3d(...)` and CSS `contain: layout style paint`.
2. **Off-Main-Thread `OffscreenCanvas` Tiling + Bounded LRU Eviction (`web/src/workers/pageTile.worker.ts`, `web/src/lib/lruBitmapCache.ts`):**
   - Visible and 1-ahead pages render off the main thread onto `OffscreenCanvas` and transfer zero-copy `ImageBitmap` objects via `postMessage(msg, [bitmap])`.
   - Stale in-flight page jobs are canceled via `AbortController` during fast scrolling, and evicted tiles invoke `bitmap.close()` to release GPU texture memory immediately (capped at 24 pages / 42 MB).
3. **Hybrid Reciprocal Rank Fusion (RRF) Retrieval (`server/internal/search/`):**
   - Combines three complementary signals with `k = 60`: weighted BM25 (exact statutory/policy codes like `Section 14(b)(ii)`), `pg_trgm`-compatible character trigrams (OCR typos and partial codes), and 128-dim semantic embeddings (paraphrased legal/insurance concepts).
   - Ships with both a production PostgreSQL 16 schema and single-query CTE RRF adapter (`server/migrations/001_schema.sql`, `server/internal/search/postgres.go`) and a zero-daemon embedded Go engine using `sync.Pool` flat accumulators and IVF concept buckets.
4. **Live SSE Token-to-Bounding-Box Streaming Without Canvas Thrash (`server/internal/stream/sse.go`, `web/src/lib/sseClient.ts`):**
   - Streams `retrieval`, `citation`, `token`, and `done` events flushed per frame via `http.Flusher` with `r.Context().Done()` cancellation.
   - Client token bursts coalesce via `requestAnimationFrame` inside the right workbench pane while `DocumentCanvasStage` stays `React.memo`-isolated.
5. **Optimistic Review & Deterministic Rollback (`server/internal/annotations/store.go`, `web/src/lib/idbQueue.ts`):**
   - `Verify`, `Flag`, `Note`, and `Undo` update UI state immediately, log pending intents in IndexedDB, and sync via `If-Match` ETags and `Idempotency-Key` headers.
   - Built-in `Live | Sim 500 | Sim 409` controls let reviewers and automated tests trigger server faults and verify clean rollback with conflict diffs and one-click retry.

---

## Empirically Measured Benchmarks

All numbers below were measured locally via `make test` and `python3 bench/run_bench.py` (headless Chromium at `1440x900` and `390x844`, Go 1.22.5 on Linux x86_64) and saved verbatim in [`bench/results.json`](bench/results.json).

### Browser Performance & Core Web Vitals (500-Page Packet)

| Metric | Measured Result | Notes |
|---|---|---|
| **Cold Load TTFB** | **6.9 ms** | Local Go production binary serving gzipped Vite build |
| **Cold Load LCP** | **368 ms** | Target `<1,200 ms` |
| **Page 1 `OffscreenCanvas` Visible** | **229.33 ms** | Verified non-blank pixel readback on Page 1 `<canvas>` |
| **CLS (Cold Load / 500p Scroll / SSE + Rollback / Mobile)** | **0.0000** | Strictly `0` across desktop `1440x900` and mobile `390x844` |
| **500-Page Scroll FPS (`p1 -> p250 -> p500 -> p42 -> p1`)** | **60.0 fps** | `p95` frame interval `16.7 ms` |
| **Max DOM Nodes / Mounted Pages** | **209 nodes / 4 pages** | Bounded across all 500 pages |
| **Peak JS Heap (After Full 500p Sweep)** | **4.24 MB** | 181 LRU `ImageBitmap` evictions (`bitmap.close()`), tile cache capped at 41.9 MB |
| **Worker Tile Render Latency** | **19.8 ms p50 / 52.4 ms p95** | 196 off-thread `OffscreenCanvas` renders |
| **Warm LRU Cache Hit Latency** | **0.0 ms p50 / 0.1 ms p95** | Instant bitmap redraw on revisit |
| **Client Web Worker Search (500p / 1,960 clauses)** | **6.0 ms** | Off-main-thread inverted + prefix search |
| **SSE Time-to-First-Token (TTFT)** | **14.1 ms** | Unbuffered `text/event-stream` with `http.Flusher` |
| **SSE Citation-to-BBox Paint Latency** | **6.0 ms p50 / 13.5 ms p95** | Target `<35 ms` |
| **Citation Jump-to-BBox Paint Latency** | **9.7 ms p50** | Jumps directly to `(page, bbox)` (e.g. Page 444) |
| **Interaction to Next Paint (INP)** | **24.0 ms p50 / 40.0 ms p95** | Across search, preset stream, jump, verify, 500/409 rollback, retry |
| **Horizontal Overflow / Console & Page Errors** | **0 px / 0 errors** | Verified on both `1440x900` and `390x844` |

### Production Frontend Bundle (`web/dist`)

| Asset | Raw | Gzipped |
|---|---|---|
| `index-*.js` (VerdictStream application code) | 29.63 KB | **10.08 KB** |
| `react-vendor-*.js` (Stock React 19 + ReactDOM 19) | 217.94 KB | **67.34 KB** |
| `style-*.css` | 15.68 KB | **3.74 KB** |
| `index.html` | 0.76 KB | **0.45 KB** |
| **Total Initial Transfer** | **264.01 KB** | **81.61 KB** |
| `pageTile.worker-*.js` (async Worker) | 6.00 KB | **2.42 KB** |
| `search.worker-*.js` (async Worker) | 2.12 KB | **1.02 KB** |

### Go Hybrid RRF Search Benchmarks

| Corpus Size | Clauses Indexed | Mean (`go test -bench`) | p50 / p95 (Non-Race) | p50 / p95 (`-race`) |
|---|---|---|---|---|
| **500 pages** | 1,960 | **1.025 ms/op** | < 1.1 ms | < 10 ms |
| **10,000 pages** | 39,200 | **0.729 ms/op** | **1.15 ms / 1.54 ms** | **10.91 ms / 16.05 ms** |

---

## Visual Verification

| Desktop Workbench (`1440x900`) | Citation Jump to Page 444 BBox | Mobile Tabbed View (`390x844`) |
|---|---|---|
| ![Desktop Workbench](bench/desktop.png) | ![Citation Jump to BBox](bench/desktop_citation_jump.png) | ![Mobile View](bench/mobile.png) |

---

## Quickstart

### Prerequisites
- Go 1.22+
- Node.js 20+ and npm
- Python 3.10+ with Playwright (only needed to run `make bench`)

### Build & Run Locally

```bash
# 1. Generate and verify the 500-page mixed portrait/landscape PDF corpus
make corpus

# 2. Install frontend dependencies and build production server + web bundle
cd web && npm install && cd ..
make build

# 3. Start VerdictStream on http://127.0.0.1:8090
make run
```

### Run Tests & Benchmarks

```bash
# Go race detector tests + Postgres SQL contract tests + Vitest + TypeScript check
make test

# Go Hybrid RRF microbenchmarks (500 pages and 10,000 pages)
make bench-go

# Full Playwright headless Chromium benchmark suite + screenshot capture
make bench
```

### PostgreSQL 16 Deployment Schema

Apply [`server/migrations/001_schema.sql`](server/migrations/001_schema.sql) to any PostgreSQL 16 instance with `pg_trgm` and `pgvector` enabled, and connect `search.NewPostgresStore(db)` to execute the single-query CTE Reciprocal Rank Fusion pipeline (`search.HybridSearchSQL`).

---

## License

Apache License 2.0. See [LICENSE](LICENSE).
