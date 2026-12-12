-- VerdictStream PostgreSQL 16 Production Schema
-- Hybrid retrieval (tsvector BM25 + pg_trgm trigram + pgvector cosine RRF)
-- plus versioned optimistic human-in-the-loop review audit log.

CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS documents (
    doc_id       TEXT PRIMARY KEY,
    exhibit_code TEXT NOT NULL,
    title        TEXT NOT NULL,
    category     TEXT NOT NULL,
    start_page   INTEGER NOT NULL CHECK (start_page >= 1),
    end_page     INTEGER NOT NULL CHECK (end_page >= start_page),
    docket_ref   TEXT NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS pages (
    page_number  INTEGER PRIMARY KEY CHECK (page_number >= 1),
    doc_id       TEXT NOT NULL REFERENCES documents(doc_id) ON DELETE CASCADE,
    width_pt     DOUBLE PRECISION NOT NULL CHECK (width_pt > 0),
    height_pt    DOUBLE PRECISION NOT NULL CHECK (height_pt > 0),
    orientation  TEXT NOT NULL CHECK (orientation IN ('portrait', 'landscape')),
    section_name TEXT NOT NULL,
    header_text  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pages_doc_id ON pages (doc_id, page_number);

CREATE TABLE IF NOT EXISTS clauses (
    clause_id    TEXT PRIMARY KEY,
    doc_id       TEXT NOT NULL REFERENCES documents(doc_id) ON DELETE CASCADE,
    page_number  INTEGER NOT NULL REFERENCES pages(page_number) ON DELETE CASCADE,
    section_name TEXT NOT NULL,
    clause_code  TEXT NOT NULL,
    heading      TEXT NOT NULL,
    body         TEXT NOT NULL,
    -- Normalized [x0, y0, x1, y1] bounding box in top-left [0..1] page coordinates
    bbox_x0      DOUBLE PRECISION NOT NULL CHECK (bbox_x0 >= 0 AND bbox_x0 <= 1),
    bbox_y0      DOUBLE PRECISION NOT NULL CHECK (bbox_y0 >= 0 AND bbox_y0 <= 1),
    bbox_x1      DOUBLE PRECISION NOT NULL CHECK (bbox_x1 > bbox_x0 AND bbox_x1 <= 1),
    bbox_y1      DOUBLE PRECISION NOT NULL CHECK (bbox_y1 > bbox_y0 AND bbox_y1 <= 1),
    risk_level   TEXT NOT NULL CHECK (risk_level IN ('info', 'material', 'critical')),
    tags         TEXT[] NOT NULL DEFAULT '{}',
    -- Weighted full-text vector prioritizing exact clause codes and headings
    tsv          tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('english', coalesce(clause_code, '')), 'A') ||
        setweight(to_tsvector('english', coalesce(heading, '')), 'A') ||
        setweight(to_tsvector('english', coalesce(section_name, '')), 'B') ||
        setweight(to_tsvector('english', coalesce(body, '')), 'C')
    ) STORED,
    -- 128-dim normalized dense semantic embedding
    embedding    vector(128) NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_clauses_page ON clauses (page_number);
CREATE INDEX IF NOT EXISTS idx_clauses_doc_code ON clauses (doc_id, clause_code);
CREATE INDEX IF NOT EXISTS idx_clauses_tsv_gin ON clauses USING GIN (tsv);
CREATE INDEX IF NOT EXISTS idx_clauses_trgm_body ON clauses USING GIN (body gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_clauses_trgm_code ON clauses USING GIN (clause_code gin_trgm_ops);
CREATE INDEX IF NOT EXISTS idx_clauses_embedding_hnsw
    ON clauses USING hnsw (embedding vector_cosine_ops)
    WITH (m = 16, ef_construction = 64);

CREATE TABLE IF NOT EXISTS annotations (
    annotation_id   TEXT PRIMARY KEY,
    clause_id       TEXT NOT NULL REFERENCES clauses(clause_id) ON DELETE CASCADE,
    doc_id          TEXT NOT NULL,
    page_number     INTEGER NOT NULL,
    bbox_x0         DOUBLE PRECISION NOT NULL,
    bbox_y0         DOUBLE PRECISION NOT NULL,
    bbox_x1         DOUBLE PRECISION NOT NULL,
    bbox_y1         DOUBLE PRECISION NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'verified', 'flagged', 'amended')),
    reviewer        TEXT NOT NULL DEFAULT 'analyst',
    note            TEXT NOT NULL DEFAULT '',
    version         BIGINT NOT NULL DEFAULT 1 CHECK (version >= 1),
    etag            TEXT NOT NULL,
    idempotency_key TEXT UNIQUE,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_annotations_clause ON annotations (clause_id);
CREATE INDEX IF NOT EXISTS idx_annotations_status ON annotations (status, updated_at DESC);

CREATE TABLE IF NOT EXISTS annotation_audit_log (
    audit_id        BIGSERIAL PRIMARY KEY,
    annotation_id   TEXT NOT NULL REFERENCES annotations(annotation_id) ON DELETE CASCADE,
    prev_status     TEXT,
    next_status     TEXT NOT NULL,
    prev_version    BIGINT NOT NULL DEFAULT 0,
    next_version    BIGINT NOT NULL,
    reviewer        TEXT NOT NULL,
    note            TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    recorded_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
