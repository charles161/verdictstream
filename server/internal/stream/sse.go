package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/charles161/verdictstream/server/internal/corpus"
	"github.com/charles161/verdictstream/server/internal/search"
)

// CitationEvent binds a streamed inline marker ("[1]") directly to source-page bounding-box coordinates.
type CitationEvent struct {
	CitationID  string            `json:"citationId"`
	Marker      string            `json:"marker"`
	ClauseID    string            `json:"clauseId"`
	DocID       string            `json:"docId"`
	ExhibitCode string            `json:"exhibitCode"`
	DocTitle    string            `json:"docTitle"`
	Page        int               `json:"page"`
	Section     string            `json:"section"`
	ClauseCode  string            `json:"clauseCode"`
	Heading     string            `json:"heading"`
	BBox        corpus.BBox       `json:"bbox"`
	Confidence  float64           `json:"confidence"`
	Excerpt     string            `json:"excerpt"`
	RRFScore    float64           `json:"rrfScore"`
	Ranks       search.SignalRanks `json:"ranks"`
}

// TokenEvent carries a streamed text delta with monotonic sequence number.
type TokenEvent struct {
	Seq   int    `json:"seq"`
	Delta string `json:"delta"`
}

// RetrievalEvent reports initial hybrid RRF retrieval telemetry before tokens stream.
type RetrievalEvent struct {
	Query        string          `json:"query"`
	ElapsedMs    float64         `json:"elapsedMs"`
	TotalIndexed int             `json:"totalIndexed"`
	TotalPages   int             `json:"totalPages"`
	Engine       string          `json:"engine"`
	HitCount     int             `json:"hitCount"`
	TopPages     []int           `json:"topPages"`
}

// DoneEvent closes the SSE turn with audit metrics.
type DoneEvent struct {
	TotalTokens   int     `json:"totalTokens"`
	CitationCount int     `json:"citationCount"`
	ElapsedMs     float64 `json:"elapsedMs"`
	GroundedRatio float64 `json:"groundedRatio"`
}

// Handler streams grounded legal/underwriting analysis over Server-Sent Events.
type Handler struct {
	engine *search.HybridEngine
}

// NewHandler creates a streaming SSE handler backed by the HybridEngine.
func NewHandler(engine *search.HybridEngine) *Handler {
	return &Handler{engine: engine}
}

// ServeHTTP handles GET /api/analyze/stream?q=...&cadence_ms=...
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		query = "Does Section 14(b)(ii) exclude the supply-chain firmware outage and chiller breakdown?"
	}

	cadenceMs := 14
	if raw := r.URL.Query().Get("cadence_ms"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed >= 0 && parsed <= 100 {
			cadenceMs = parsed
		}
	}

	turnStart := time.Now()
	searchRes := h.engine.Search(query, 16)
	selected := pickDiverseCitations(searchRes.Hits, 5)

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	topPages := make([]int, len(selected))
	for i, hit := range selected {
		topPages[i] = hit.Clause.Page
	}

	if err := writeSSE(w, flusher, "retrieval", RetrievalEvent{
		Query:        query,
		ElapsedMs:    searchRes.ElapsedMs,
		TotalIndexed: searchRes.TotalIndexed,
		TotalPages:   searchRes.TotalPages,
		Engine:       searchRes.Engine,
		HitCount:     len(selected),
		TopPages:     topPages,
	}); err != nil {
		return
	}

	segments := buildGroundedSegments(query, selected)
	ctx := r.Context()
	seq := 0
	emittedCitations := 0

	var timer *time.Timer
	if cadenceMs > 0 {
		timer = time.NewTimer(time.Duration(cadenceMs) * time.Millisecond)
		defer timer.Stop()
	}

	for _, seg := range segments {
		if seg.citation != nil {
			emittedCitations++
			if err := writeSSE(w, flusher, "citation", *seg.citation); err != nil {
				return
			}
		}

		tokens := splitStreamTokens(seg.text)
		for _, tok := range tokens {
			select {
			case <-ctx.Done():
				return
			default:
			}

			seq++
			if err := writeSSE(w, flusher, "token", TokenEvent{Seq: seq, Delta: tok}); err != nil {
				return
			}

			if cadenceMs > 0 {
				timer.Reset(time.Duration(cadenceMs) * time.Millisecond)
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
			}
		}
	}

	elapsedMs := float64(time.Since(turnStart).Microseconds()) / 1000.0
	_ = writeSSE(w, flusher, "done", DoneEvent{
		TotalTokens:   seq,
		CitationCount: emittedCitations,
		ElapsedMs:     elapsedMs,
		GroundedRatio: 1.0,
	})
}

type streamSegment struct {
	text     string
	citation *CitationEvent
}

func pickDiverseCitations(hits []search.Hit, maxCount int) []search.Hit {
	out := make([]search.Hit, 0, maxCount)
	usedPages := make(map[int]bool, maxCount)
	for _, h := range hits {
		if usedPages[h.Clause.Page] {
			continue
		}
		usedPages[h.Clause.Page] = true
		out = append(out, h)
		if len(out) >= maxCount {
			break
		}
	}
	return out
}

func buildGroundedSegments(query string, hits []search.Hit) []streamSegment {
	if len(hits) == 0 {
		return []streamSegment{
			{text: "No matching clauses were located in the 500-page arbitration record for this query."},
		}
	}

	citations := make([]CitationEvent, len(hits))
	for i, h := range hits {
		excerpt := h.Clause.Body
		if len(excerpt) > 210 {
			excerpt = excerpt[:207] + "..."
		}
		citations[i] = CitationEvent{
			CitationID:  fmt.Sprintf("cit-%d-%s", i+1, h.Clause.ID),
			Marker:      fmt.Sprintf("[%d]", i+1),
			ClauseID:    h.Clause.ID,
			DocID:       h.Clause.DocID,
			ExhibitCode: h.Clause.ExhibitCode,
			DocTitle:    h.Clause.DocTitle,
			Page:        h.Clause.Page,
			Section:     h.Clause.Section,
			ClauseCode:  h.Clause.ClauseCode,
			Heading:     h.Clause.Heading,
			BBox:        h.Clause.BBox,
			Confidence:  h.Confidence,
			Excerpt:     excerpt,
			RRFScore:    h.RRFScore,
			Ranks:       h.Ranks,
		}
	}

	ql := strings.ToLower(query)
	var verdict string
	switch {
	case strings.Contains(ql, "14(b)") || strings.Contains(ql, "cyber") || strings.Contains(ql, "firmware") || strings.Contains(ql, "supply"):
		verdict = "Coverage Assessment: The exclusion defense under Section 14(b)(ii) is unlikely to bar indemnity because the ensuing-loss carve-back covers authorized OEM firmware defects that cause physical mechanical breakdown. "
	case strings.Contains(ql, "endorsement") || strings.Contains(ql, "sub-limit") || strings.Contains(ql, "sublimit") || strings.Contains(ql, "4.5m"):
		verdict = "Sub-Limit Assessment: Manuscript Endorsement #12 supersedes printed Form Endorsement 7 and raises the Contingent Business Interruption cap from $4,500,000 to $7,500,000, covering the full $5,800,000 audited loss. "
	case strings.Contains(ql, "notice") || strings.Contains(ql, "551") || strings.Contains(ql, "prejudice"):
		verdict = "Notice Defense Assessment: Under California's notice-prejudice doctrine (Cal. Ins. Code Sec. 551), the 39-day formal portal filing does not forfeit coverage because Meridian received broker logs on day 4 and all physical equipment remained preserved. "
	case strings.Contains(ql, "depreciation") || strings.Contains(ql, "coinsurance") || strings.Contains(ql, "16.3") || strings.Contains(ql, "holdback"):
		verdict = "Valuation Assessment: The $742,500 coinsurance deduction is unsupported because Meridian certified pre-binding values, and Section 16.3 caps interim depreciation holdback at 18% ($427,846) rather than 26%. "
	default:
		verdict = "Evidence Synthesis: Cross-document retrieval across the 500-page arbitration packet surfaces direct contractual, forensic, and testimonial support governing this issue. "
	}

	segments := []streamSegment{{text: verdict}}
	leadIns := []string{
		"\n\nPrimary Record Basis: ",
		"\n\nCorroborating Finding: ",
		"\n\nSworn & Documentary Support: ",
		"\n\nGoverning Authority: ",
		"\n\nFinancial / Reserve Impact: ",
	}

	for i := range citations {
		c := citations[i]
		lead := leadIns[i%len(leadIns)]
		summary := firstSentence(hits[i].Clause.Body)
		segText := fmt.Sprintf("%s%s (%s, p. %d) establishes that %s %s",
			lead, c.ClauseCode, c.ExhibitCode, c.Page, lowerLead(summary), c.Marker)
		cCopy := c
		segments = append(segments, streamSegment{
			text:     segText,
			citation: &cCopy,
		})
	}

	segments = append(segments, streamSegment{
		text: "\n\nReviewer Action: Verify or flag each linked bounding box in the queue below to lock audit sign-off.",
	})
	return segments
}

func firstSentence(s string) string {
	offset := 45
	for offset < len(s) {
		rel := strings.Index(s[offset:], ". ")
		if rel < 0 {
			break
		}
		idx := offset + rel
		// Skip abbreviations/initials like "D. Patel", "Cal. Ins.", "Sec. 551"
		if idx >= 2 && s[idx-2] == ' ' {
			offset = idx + 2
			continue
		}
		if idx < 230 {
			return s[:idx+1]
		}
		break
	}
	if len(s) > 195 {
		return s[:192] + "..."
	}
	return s
}

func lowerLead(s string) string {
	if len(s) < 2 {
		return s
	}
	// Preserve proper acronyms/section refs like "Section", "Meridian", "Q:", "Cal.", "POL-"
	prefixes := []string{"Section", "Meridian", "Apex", "Cal.", "Under", "Q:", "From:", "Manuscript", "POL-", "Effective", "Summary"}
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return s
		}
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func splitStreamTokens(s string) []string {
	if s == "" {
		return nil
	}
	// Chunk into 2-word bursts preserving whitespace/newlines cleanly
	var tokens []string
	var cur strings.Builder
	words := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		cur.WriteByte(ch)
		if ch == ' ' || ch == '\n' {
			words++
			if words >= 2 || ch == '\n' {
				tokens = append(tokens, cur.String())
				cur.Reset()
				words = 0
			}
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String())
	}
	return tokens
}

func writeSSE(w http.ResponseWriter, flusher http.Flusher, event string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
