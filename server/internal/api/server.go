package api

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/charles161/verdictstream/server/internal/annotations"
	"github.com/charles161/verdictstream/server/internal/corpus"
	"github.com/charles161/verdictstream/server/internal/search"
	"github.com/charles161/verdictstream/server/internal/stream"
)

// Server wires VerdictStream's corpus, hybrid RRF search, SSE streamer, annotations, and static UI.
type Server struct {
	corpus      *corpus.Corpus
	manifest    []byte
	searchIndex []byte
	pdfPath     string
	staticDir   string
	engine      *search.HybridEngine
	annotations *annotations.Store
	sse         *stream.Handler
	mux         *http.ServeMux
}

// Config configures the HTTP API server.
type Config struct {
	Corpus    *corpus.Corpus
	PDFPath   string
	StaticDir string
}

// NewServer constructs a ready-to-serve VerdictStream HTTP handler.
func NewServer(cfg Config) (*Server, error) {
	c := cfg.Corpus
	if c == nil {
		c = corpus.GenerateCorpus(500)
	}
	manifestBytes, err := json.Marshal(c.BuildManifest())
	if err != nil {
		return nil, err
	}
	searchIdxBytes, err := json.Marshal(c.BuildSearchIndex())
	if err != nil {
		return nil, err
	}

	eng := search.NewHybridEngine(c.Clauses, len(c.Pages))
	annStore := annotations.NewStore()

	// Pre-seed two realistic audit annotations so first-time users see live review states immediately
	if len(c.Pages) >= 148 {
		for _, cl := range c.Pages[41].Clauses {
			if cl.ClauseCode == "Section 14(b)(ii)" {
				_, _, _ = annStore.Create(annotations.CreateInput{
					ID:         "ann-seed-42",
					ClauseID:   cl.ID,
					DocID:      cl.DocID,
					Page:       cl.Page,
					ClauseCode: cl.ClauseCode,
					BBox:       cl.BBox,
					Status:     "verified",
					Reviewer:   "E. Vance (Risk)",
					Note:       "Ensuing-loss carve-back confirmed against OEM firmware patch ticket.",
				})
			}
		}
		for _, cl := range c.Pages[188].Clauses {
			if strings.Contains(cl.ClauseCode, "CLM-99104") {
				_, _, _ = annStore.Create(annotations.CreateInput{
					ID:         "ann-seed-189",
					ClauseID:   cl.ID,
					DocID:      cl.DocID,
					Page:       cl.Page,
					ClauseCode: cl.ClauseCode,
					BBox:       cl.BBox,
					Status:     "flagged",
					Reviewer:   "S. Alverez (CPA)",
					Note:       "26% holdback exceeds Section 16.3 cap of 18%; dispute $190,154 delta.",
				})
				break
			}
		}
	}

	s := &Server{
		corpus:      c,
		manifest:    manifestBytes,
		searchIndex: searchIdxBytes,
		pdfPath:     cfg.PDFPath,
		staticDir:   cfg.StaticDir,
		engine:      eng,
		annotations: annStore,
		sse:         stream.NewHandler(eng),
		mux:         http.NewServeMux(),
	}
	s.routes()
	return s, nil
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /api/corpus/manifest", s.handleManifest)
	s.mux.HandleFunc("GET /api/corpus/search-index", s.handleSearchIndex)
	s.mux.HandleFunc("GET /api/corpus/pdf", s.handlePDF)
	s.mux.HandleFunc("GET /api/pages/{page}", s.handlePage)
	s.mux.HandleFunc("GET /api/pages", s.handlePageRange)
	s.mux.HandleFunc("GET /api/search", s.handleSearch)
	s.mux.Handle("GET /api/analyze/stream", s.sse)
	s.mux.HandleFunc("GET /api/annotations", s.handleListAnnotations)
	s.mux.HandleFunc("POST /api/annotations", s.handleCreateAnnotation)
	s.mux.HandleFunc("PATCH /api/annotations/{id}", s.handlePatchAnnotation)
	s.mux.HandleFunc("GET /api/annotations/audit", s.handleAuditLog)

	if s.staticDir != "" {
		s.mux.HandleFunc("/", s.handleStatic)
	}
}

// ServeHTTP applies CORS headers and selective gzip compression (bypassing SSE & PDF).
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if strings.HasPrefix(r.URL.Path, "/api/") {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, If-Match, Idempotency-Key, X-Simulate-Failure")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "ETag")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}

	// Never buffer SSE streams or already-compressed PDF bytes through gzip middleware
	if r.URL.Path == "/api/analyze/stream" || r.URL.Path == "/api/corpus/pdf" || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		s.mux.ServeHTTP(w, r)
		return
	}

	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Add("Vary", "Accept-Encoding")
	gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
	defer gz.Close()

	grw := &gzipResponseWriter{ResponseWriter: w, Writer: gz}
	s.mux.ServeHTTP(grw, r)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"pages":   len(s.corpus.Pages),
		"clauses": len(s.corpus.Clauses),
	})
}

func (s *Server) handleManifest(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.manifest)
}

func (s *Server) handleSearchIndex(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.searchIndex)
}

func (s *Server) handlePDF(w http.ResponseWriter, r *http.Request) {
	if s.pdfPath != "" {
		if _, err := os.Stat(s.pdfPath); err == nil {
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", `inline; filename="verdictstream_case_500p.pdf"`)
			http.ServeFile(w, r, s.pdfPath)
			return
		}
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `inline; filename="verdictstream_case_500p.pdf"`)
	_ = corpus.WritePDF(w, s.corpus)
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	pageStr := r.PathValue("page")
	pageNum, err := strconv.Atoi(pageStr)
	if err != nil || pageNum < 1 || pageNum > len(s.corpus.Pages) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "page out of range"})
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=600")
	writeJSON(w, http.StatusOK, s.corpus.Pages[pageNum-1])
}

func (s *Server) handlePageRange(w http.ResponseWriter, r *http.Request) {
	start, _ := strconv.Atoi(r.URL.Query().Get("start"))
	end, _ := strconv.Atoi(r.URL.Query().Get("end"))
	if start < 1 {
		start = 1
	}
	if end < start {
		end = start
	}
	if end > len(s.corpus.Pages) {
		end = len(s.corpus.Pages)
	}
	if end-start > 20 {
		end = start + 20
	}
	w.Header().Set("Cache-Control", "public, max-age=600")
	writeJSON(w, http.StatusOK, map[string]any{
		"start": start,
		"end":   end,
		"pages": s.corpus.Pages[start-1 : end],
	})
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	limit := 10
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			limit = v
		}
	}
	res := s.engine.Search(q, limit)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleListAnnotations(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"annotations": s.annotations.List(),
	})
}

func (s *Server) handleAuditLog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"entries": s.annotations.AuditLog(),
	})
}

func (s *Server) handleCreateAnnotation(w http.ResponseWriter, r *http.Request) {
	if s.maybeInjectFault(w, r, "") {
		return
	}

	var in annotations.CreateInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	in.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if in.Status == "" {
		in.Status = "pending"
	}

	ann, created, err := s.annotations.Create(in)
	if err != nil {
		if errors.Is(err, annotations.ErrInvalidStatus) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("ETag", ann.ETag)
	code := http.StatusOK
	if created {
		code = http.StatusCreated
	}
	writeJSON(w, code, ann)
}

func (s *Server) handlePatchAnnotation(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.maybeInjectFault(w, r, id) {
		return
	}

	var in annotations.PatchInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json payload"})
		return
	}
	in.ExpectedETag = r.Header.Get("If-Match")
	in.IdempotencyKey = strings.TrimSpace(r.Header.Get("Idempotency-Key"))

	ann, err := s.annotations.Patch(id, in)
	if err != nil {
		var conflict *annotations.ConflictError
		switch {
		case errors.As(err, &conflict):
			w.Header().Set("ETag", conflict.Current.ETag)
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":   "concurrent modification detected",
				"code":    "VERSION_CONFLICT",
				"current": conflict.Current,
			})
		case errors.Is(err, annotations.ErrNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "annotation not found"})
		case errors.Is(err, annotations.ErrInvalidStatus):
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		default:
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		}
		return
	}

	w.Header().Set("ETag", ann.ETag)
	writeJSON(w, http.StatusOK, ann)
}

// maybeInjectFault provides deterministic latency/500/409 injection for optimistic rollback testing.
func (s *Server) maybeInjectFault(w http.ResponseWriter, r *http.Request, annID string) bool {
	if rawDelay := r.URL.Query().Get("delay_ms"); rawDelay != "" {
		if ms, err := strconv.Atoi(rawDelay); err == nil && ms > 0 && ms <= 5000 {
			time.Sleep(time.Duration(ms) * time.Millisecond)
		}
	}

	simHeader := strings.TrimSpace(r.Header.Get("X-Simulate-Failure"))
	if simHeader == "500" {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": "simulated database write timeout (HTTP 500)",
			"code":  "SIMULATED_500",
		})
		return true
	}
	if simHeader == "409" {
		var cur any
		if annID != "" {
			if existing, ok := s.annotations.Get(annID); ok {
				cur = existing
			}
		}
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":   "simulated concurrent reviewer edit conflict (HTTP 409)",
			"code":    "VERSION_CONFLICT",
			"current": cur,
		})
		return true
	}

	if rawRate := r.URL.Query().Get("fail_rate"); rawRate != "" {
		if rate, err := strconv.ParseFloat(rawRate, 64); err == nil && rate > 0 {
			if rate >= 1.0 || rand.Float64() < rate {
				writeJSON(w, http.StatusInternalServerError, map[string]string{
					"error": "injected fault via fail_rate query parameter",
					"code":  "INJECTED_FAILURE",
				})
				return true
			}
		}
	}
	return false
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	reqPath := filepath.Clean(r.URL.Path)
	if reqPath == "/" {
		reqPath = "/index.html"
	}
	fullPath := filepath.Join(s.staticDir, strings.TrimPrefix(reqPath, "/"))
	// Ensure path stays within staticDir
	absStatic, _ := filepath.Abs(s.staticDir)
	absTarget, _ := filepath.Abs(fullPath)
	if !strings.HasPrefix(absTarget, absStatic) {
		http.NotFound(w, r)
		return
	}

	fi, err := os.Stat(fullPath)
	if err != nil || fi.IsDir() {
		fullPath = filepath.Join(s.staticDir, "index.html")
	}

	if strings.HasPrefix(r.URL.Path, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFile(w, r, fullPath)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type gzipResponseWriter struct {
	http.ResponseWriter
	io.Writer
}

func (g *gzipResponseWriter) Write(b []byte) (int, error) {
	return g.Writer.Write(b)
}
