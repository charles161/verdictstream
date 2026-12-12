package search

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charles161/verdictstream/server/internal/corpus"
)

// HybridSearchSQL executes single-query PostgreSQL 16 Reciprocal Rank Fusion across
// tsvector BM25 (ts_rank_cd), pg_trgm trigram similarity, and pgvector HNSW cosine distance.
// Bind parameters:
//   $1: query text (for websearch_to_tsquery and pg_trgm similarity)
//   $2: pgvector literal "[v0,v1,...,v127]"
//   $3: RRF smoothing constant k (default 60.0)
//   $4: candidate pool cap per signal (default 80)
//   $5: final result limit
const HybridSearchSQL = `
WITH
bm25_hits AS (
    SELECT
        clause_id,
        ROW_NUMBER() OVER (
            ORDER BY ts_rank_cd(tsv, websearch_to_tsquery('english', $1)) DESC, page_number ASC
        ) AS bm25_rank
    FROM clauses
    WHERE tsv @@ websearch_to_tsquery('english', $1)
    LIMIT $4
),
trgm_hits AS (
    SELECT
        clause_id,
        ROW_NUMBER() OVER (
            ORDER BY GREATEST(similarity(clause_code, $1), similarity(body, $1)) DESC, page_number ASC
        ) AS trgm_rank
    FROM clauses
    WHERE clause_code % $1 OR body % $1
    LIMIT $4
),
vec_hits AS (
    SELECT
        clause_id,
        1.0 - (embedding <=> $2::vector) AS cosine_sim,
        ROW_NUMBER() OVER (ORDER BY embedding <=> $2::vector ASC) AS vec_rank
    FROM clauses
    ORDER BY embedding <=> $2::vector ASC
    LIMIT $4
),
fused AS (
    SELECT
        COALESCE(b.clause_id, t.clause_id, v.clause_id) AS clause_id,
        COALESCE(b.bm25_rank, 0) AS bm25_rank,
        COALESCE(t.trgm_rank, 0) AS trgm_rank,
        COALESCE(v.vec_rank, 0) AS vec_rank,
        COALESCE(v.cosine_sim, 0.0) AS cosine_sim,
        (CASE WHEN b.bm25_rank IS NOT NULL THEN 1.05 / ($3 + b.bm25_rank) ELSE 0.0 END) +
        (CASE WHEN t.trgm_rank IS NOT NULL THEN 0.85 / ($3 + t.trgm_rank) ELSE 0.0 END) +
        (CASE WHEN v.vec_rank  IS NOT NULL THEN 0.90 / ($3 + v.vec_rank)  ELSE 0.0 END) AS rrf_score
    FROM bm25_hits b
    FULL OUTER JOIN trgm_hits t USING (clause_id)
    FULL OUTER JOIN vec_hits  v USING (clause_id)
)
SELECT
    c.clause_id,
    c.doc_id,
    d.exhibit_code,
    d.title,
    c.page_number,
    c.section_name,
    c.clause_code,
    c.heading,
    c.body,
    c.bbox_x0,
    c.bbox_y0,
    c.bbox_x1,
    c.bbox_y1,
    c.risk_level,
    f.rrf_score,
    f.bm25_rank,
    f.trgm_rank,
    f.vec_rank,
    f.cosine_sim
FROM fused f
JOIN clauses c ON c.clause_id = f.clause_id
JOIN documents d ON d.doc_id = c.doc_id
ORDER BY f.rrf_score DESC, c.page_number ASC
LIMIT $5;
`

// FormatPGVector serializes a float32 slice as a pgvector literal "[x0,x1,...]".
func FormatPGVector(v []float32) string {
	var sb strings.Builder
	sb.Grow(len(v)*9 + 2)
	sb.WriteByte('[')
	for i, val := range v {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(strconv.FormatFloat(float64(val), 'f', 5, 32))
	}
	sb.WriteByte(']')
	return sb.String()
}

// PostgresStore executes HybridSearchSQL against a PostgreSQL 16 database with pg_trgm + pgvector.
type PostgresStore struct {
	db           *sql.DB
	rrfK         float64
	candidateCap int
}

// NewPostgresStore wraps an existing *sql.DB connection pool.
func NewPostgresStore(db *sql.DB) *PostgresStore {
	return &PostgresStore{
		db:           db,
		rrfK:         DefaultRRFK,
		candidateCap: 80,
	}
}

// Search executes the PostgreSQL single-query RRF pipeline.
func (s *PostgresStore) Search(ctx context.Context, query string, limit int) (SearchResponse, error) {
	start := time.Now()
	if limit <= 0 {
		limit = 8
	}
	q := strings.TrimSpace(query)
	vecLiteral := FormatPGVector(ComputeEmbedding(q))

	rows, err := s.db.QueryContext(ctx, HybridSearchSQL, q, vecLiteral, s.rrfK, s.candidateCap, limit)
	if err != nil {
		return SearchResponse{}, fmt.Errorf("postgres hybrid rrf query: %w", err)
	}
	defer rows.Close()

	maxTheoretical := (1.05 + 0.85 + 0.90) / (s.rrfK + 1.0)
	var hits []Hit
	for rows.Next() {
		var h Hit
		if err := rows.Scan(
			&h.Clause.ID,
			&h.Clause.DocID,
			&h.Clause.ExhibitCode,
			&h.Clause.DocTitle,
			&h.Clause.Page,
			&h.Clause.Section,
			&h.Clause.ClauseCode,
			&h.Clause.Heading,
			&h.Clause.Body,
			&h.Clause.BBox[0],
			&h.Clause.BBox[1],
			&h.Clause.BBox[2],
			&h.Clause.BBox[3],
			&h.Clause.RiskLevel,
			&h.RRFScore,
			&h.Ranks.BM25,
			&h.Ranks.Trigram,
			&h.Ranks.Vector,
			&h.Ranks.Cosine,
		); err != nil {
			return SearchResponse{}, fmt.Errorf("scan hybrid rrf row: %w", err)
		}
		ratio := h.RRFScore / maxTheoretical
		if ratio > 1.0 {
			ratio = 1.0
		}
		h.Confidence = math.Round((0.64+0.35*ratio)*1000) / 1000
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		return SearchResponse{}, fmt.Errorf("iterate hybrid rrf rows: %w", err)
	}

	return SearchResponse{
		Query:     q,
		ElapsedMs: math.Round(float64(time.Since(start).Microseconds())/10.0) / 100.0,
		Engine:    "postgres-tsvector-pgtrgm-pgvector-rrf",
		Hits:      hits,
	}, nil
}

// VerifySchemaHasRequiredPrimitives checks that migrations SQL defines all expected Postgres indexes.
func VerifySchemaHasRequiredPrimitives(schemaSQL string) []string {
	required := []string{
		"CREATE EXTENSION IF NOT EXISTS pg_trgm",
		"CREATE EXTENSION IF NOT EXISTS vector",
		"tsvector GENERATED ALWAYS AS",
		"USING GIN (tsv)",
		"gin_trgm_ops",
		"vector_cosine_ops",
		"idempotency_key TEXT UNIQUE",
		"version         BIGINT NOT NULL",
	}
	var missing []string
	for _, needle := range required {
		if !strings.Contains(schemaSQL, needle) {
			missing = append(missing, needle)
		}
	}
	return missing
}

// Ensure compile-time type alignment with corpus.Clause.
var _ corpus.Clause
