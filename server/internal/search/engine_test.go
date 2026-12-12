package search

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charles161/verdictstream/server/internal/corpus"
)

func TestHybridRRFExactFuzzyAndSemanticRecall(t *testing.T) {
	c := corpus.GenerateCorpus(500)
	eng := NewHybridEngine(c.Clauses, len(c.Pages))

	t.Run("exact statutory code Section 14(b)(ii)", func(t *testing.T) {
		res := eng.Search("Section 14(b)(ii) cyber exclusion firmware", 5)
		if len(res.Hits) == 0 {
			t.Fatal("expected hits")
		}
		if res.Hits[0].Clause.Page != 42 {
			t.Fatalf("expected Page 42 as top hit for Section 14(b)(ii), got page %d (%s)",
				res.Hits[0].Clause.Page, res.Hits[0].Clause.ClauseCode)
		}
		if res.Hits[0].Ranks.BM25 == 0 || res.Hits[0].Ranks.Vector == 0 {
			t.Fatalf("expected multi-signal RRF ranks, got %+v", res.Hits[0].Ranks)
		}
	})

	t.Run("fuzzy trigram typo Endorsment 12", func(t *testing.T) {
		res := eng.Search("Manuscrpt Endorsment #12 sublimit 7500000", 5)
		if len(res.Hits) == 0 {
			t.Fatal("expected hits")
		}
		foundP444 := false
		for _, h := range res.Hits[:3] {
			if h.Clause.Page == 444 || h.Clause.Page == 312 {
				foundP444 = true
			}
		}
		if !foundP444 {
			t.Fatalf("expected Endorsement #12 pages (444 or 312) in top 3, got page %d", res.Hits[0].Clause.Page)
		}
	})

	t.Run("semantic paraphrase delayed filing forfeiture", func(t *testing.T) {
		res := eng.Search("late notice prejudice rule California 551", 5)
		if len(res.Hits) == 0 {
			t.Fatal("expected hits")
		}
		foundNotice := false
		for _, h := range res.Hits[:3] {
			if h.Clause.Page == 355 || h.Clause.Page == 19 {
				foundNotice = true
			}
		}
		if !foundNotice {
			t.Fatalf("expected Page 355 or 19 in top 3, got page %d", res.Hits[0].Clause.Page)
		}
	})
}

func TestHybridEngineConcurrentRaceSafety(t *testing.T) {
	c := corpus.GenerateCorpus(500)
	eng := NewHybridEngine(c.Clauses, len(c.Pages))
	queries := []string{
		"Section 14(b)(ii) cyber exclusion",
		"Manuscript Endorsement #12 sublimit",
		"Cal. Ins. Code 551 notice prejudice",
		"coinsurance penalty 742500 depreciation holdback",
		"Firmware Patch 4.2 compressor seizure",
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				q := queries[(worker+j)%len(queries)]
				res := eng.Search(q, 6)
				if len(res.Hits) == 0 {
					t.Errorf("worker %d empty hits for %q", worker, q)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestHybridSearch10000PagesLatencyBudget(t *testing.T) {
	c := corpus.GenerateCorpus(10000)
	eng := NewHybridEngine(c.Clauses, len(c.Pages))
	queries := []string{
		"Section 14(b)(ii) cyber exclusion firmware",
		"Manuscript Endorsement #12 business interruption sublimit",
		"Cal. Ins. Code 551 late notice prejudice",
		"coinsurance penalty depreciation holdback Section 16.3",
		"actuarial reserve adjustment carve-back exposure",
	}

	const runs = 40
	latencies := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		res := eng.Search(queries[i%len(queries)], 8)
		ms := float64(time.Since(start).Microseconds()) / 1000.0
		if len(res.Hits) == 0 {
			t.Fatalf("no hits on 10,000-page index for %q", queries[i%len(queries)])
		}
		latencies = append(latencies, ms)
	}

	sort.Float64s(latencies)
	p50 := latencies[len(latencies)/2]
	p95 := latencies[int(float64(len(latencies))*0.95)]
	t.Logf("10,000-page (%d clauses) Hybrid RRF latency: p50=%.2fms p95=%.2fms", len(c.Clauses), p50, p95)
	if p95 > 25.0 {
		t.Fatalf("10K-page RRF p95 exceeded 25ms budget: %.2fms", p95)
	}
}

func TestPostgresSchemaAndQueryContract(t *testing.T) {
	schemaPath := filepath.Join("..", "..", "migrations", "001_schema.sql")
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatalf("read schema migration: %v", err)
	}
	missing := VerifySchemaHasRequiredPrimitives(string(raw))
	if len(missing) > 0 {
		t.Fatalf("schema missing required Postgres primitives: %v", missing)
	}

	for _, needle := range []string{"ts_rank_cd", "similarity(", "<=> $2::vector", "FULL OUTER JOIN", "$1", "$2", "$3", "$4", "$5"} {
		if !strings.Contains(HybridSearchSQL, needle) {
			t.Fatalf("HybridSearchSQL missing %q", needle)
		}
	}

	// Verify PostgresStore executes HybridSearchSQL and scans rows cleanly via mock sql.DB driver
	db := sql.OpenDB(&mockPGConnector{})
	defer db.Close()

	store := NewPostgresStore(db)
	res, err := store.Search(context.Background(), "Section 14(b)(ii) firmware", 5)
	if err != nil {
		t.Fatalf("PostgresStore.Search failed: %v", err)
	}
	if len(res.Hits) != 1 || res.Hits[0].Clause.Page != 42 || res.Hits[0].Clause.ClauseCode != "Section 14(b)(ii)" {
		t.Fatalf("unexpected PostgresStore hit: %+v", res.Hits)
	}
	if res.Engine != "postgres-tsvector-pgtrgm-pgvector-rrf" {
		t.Fatalf("unexpected engine label: %s", res.Engine)
	}
}

func BenchmarkHybridSearch500Pages(b *testing.B) {
	c := corpus.GenerateCorpus(500)
	eng := NewHybridEngine(c.Clauses, len(c.Pages))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = eng.Search("Section 14(b)(ii) cyber exclusion firmware breakdown", 8)
	}
}

func BenchmarkHybridSearch10000Pages(b *testing.B) {
	c := corpus.GenerateCorpus(10000)
	eng := NewHybridEngine(c.Clauses, len(c.Pages))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = eng.Search("Section 14(b)(ii) cyber exclusion firmware breakdown", 8)
	}
}

// --- Minimal zero-dep database/sql/driver mock for PostgresStore contract verification ---

type mockPGConnector struct{}

func (m *mockPGConnector) Connect(context.Context) (driver.Conn, error) { return &mockPGConn{}, nil }
func (m *mockPGConnector) Driver() driver.Driver                        { return nil }

type mockPGConn struct{}

func (c *mockPGConn) Prepare(string) (driver.Stmt, error) { return nil, nil }
func (c *mockPGConn) Close() error                        { return nil }
func (c *mockPGConn) Begin() (driver.Tx, error)           { return nil, nil }

func (c *mockPGConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if !strings.Contains(query, "bm25_hits") || len(args) != 5 {
		return nil, driver.ErrBadConn
	}
	vecArg, ok := args[1].Value.(string)
	if !ok || !strings.HasPrefix(vecArg, "[") || !strings.HasSuffix(vecArg, "]") {
		return nil, driver.ErrBadConn
	}
	return &mockPGRows{}, nil
}

type mockPGRows struct{ idx int }

func (r *mockPGRows) Columns() []string {
	return []string{
		"clause_id", "doc_id", "exhibit_code", "title", "page_number", "section_name",
		"clause_code", "heading", "body", "bbox_x0", "bbox_y0", "bbox_x1", "bbox_y1",
		"risk_level", "rrf_score", "bm25_rank", "trgm_rank", "vec_rank", "cosine_sim",
	}
}

func (r *mockPGRows) Close() error { return nil }

func (r *mockPGRows) Next(dest []driver.Value) error {
	if r.idx > 0 {
		return io.EOF
	}
	r.idx++
	vals := []driver.Value{
		"CL-0042-2", "EXH-A", "Exhibit A", "Apex Commercial Umbrella Policy", int64(42),
		"Article XIV - Exclusions", "Section 14(b)(ii)", "Cyber Incident Exclusion",
		"Section 14(b)(ii) carve-back covers authorized firmware defects.",
		0.095, 0.332, 0.915, 0.500, "critical", 0.0442, int64(1), int64(1), int64(1), 0.91,
	}
	copy(dest, vals)
	return nil
}
