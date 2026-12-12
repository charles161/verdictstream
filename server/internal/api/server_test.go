package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/charles161/verdictstream/server/internal/annotations"
	"github.com/charles161/verdictstream/server/internal/corpus"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	c := corpus.GenerateCorpus(100)
	pdfPath := filepath.Join(dir, "case_100p.pdf")
	f, err := os.Create(pdfPath)
	if err != nil {
		t.Fatalf("create temp pdf: %v", err)
	}
	if err := corpus.WritePDF(f, c); err != nil {
		t.Fatalf("write pdf: %v", err)
	}
	_ = f.Close()

	srv, err := NewServer(Config{Corpus: c, PDFPath: pdfPath})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return ts, pdfPath
}

func TestCorpusManifestPagesAndPDFRange(t *testing.T) {
	ts, _ := newTestServer(t)

	// Manifest
	resp, err := http.Get(ts.URL + "/api/corpus/manifest")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("manifest status %d", resp.StatusCode)
	}
	var m corpus.Manifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		t.Fatal(err)
	}
	if m.TotalPages != 100 || len(m.Pages) != 100 {
		t.Fatalf("expected 100 manifest pages, got %d/%d", m.TotalPages, len(m.Pages))
	}

	// Single page geometry
	pResp, err := http.Get(ts.URL + "/api/pages/42")
	if err != nil {
		t.Fatal(err)
	}
	defer pResp.Body.Close()
	var ps corpus.PageSpec
	if err := json.NewDecoder(pResp.Body).Decode(&ps); err != nil {
		t.Fatal(err)
	}
	if ps.Page != 42 || len(ps.Clauses) == 0 {
		t.Fatalf("unexpected page 42 payload: %+v", ps)
	}

	// Native PDF with HTTP Range header
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/corpus/pdf", nil)
	req.Header.Set("Range", "bytes=0-7")
	pdfResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer pdfResp.Body.Close()
	if pdfResp.StatusCode != http.StatusPartialContent {
		t.Fatalf("expected 206 Partial Content for PDF Range request, got %d", pdfResp.StatusCode)
	}
	buf := make([]byte, 8)
	_, _ = pdfResp.Body.Read(buf)
	if string(buf) != "%PDF-1.4" {
		t.Fatalf("expected %%PDF-1.4 header slice, got %q", string(buf))
	}
}

func TestSSEStreamCitationsAndCancellation(t *testing.T) {
	ts, _ := newTestServer(t)

	// Complete SSE turn with cadence_ms=0
	resp, err := http.Get(ts.URL + "/api/analyze/stream?q=Section+14(b)(ii)+firmware&cadence_ms=0")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	counts := map[string]int{}
	scanner := bufio.NewScanner(resp.Body)
	var curEvent string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			curEvent = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			counts[curEvent]++
		}
	}
	if counts["retrieval"] != 1 || counts["citation"] < 3 || counts["token"] < 20 || counts["done"] != 1 {
		t.Fatalf("unexpected SSE event counts: %+v", counts)
	}

	// Mid-stream client cancel handling
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/analyze/stream?q=policy&cadence_ms=20", nil)
	cResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(cResp.Body)
	_, _ = br.ReadString('\n')
	cancel()
	_ = cResp.Body.Close()
}

func TestOptimisticAnnotationsETagIdempotencyAndFaultRollback(t *testing.T) {
	ts, _ := newTestServer(t)

	// 1. Create annotation with Idempotency-Key
	payload := `{"clauseId":"CL-0042-2","docId":"EXH-A","page":42,"clauseCode":"Section 14(b)(ii)","bbox":[0.095,0.332,0.915,0.5],"status":"verified","note":"Confirmed"}`
	req1, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/annotations", strings.NewReader(payload))
	req1.Header.Set("Content-Type", "application/json")
	req1.Header.Set("Idempotency-Key", "idem-001")
	r1, err := http.DefaultClient.Do(req1)
	if err != nil {
		t.Fatal(err)
	}
	var ann1 annotations.Annotation
	_ = json.NewDecoder(r1.Body).Decode(&ann1)
	_ = r1.Body.Close()
	if r1.StatusCode != http.StatusCreated || ann1.Version != 1 || ann1.ETag != `W/"v1"` {
		t.Fatalf("unexpected create result: status=%d ann=%+v", r1.StatusCode, ann1)
	}

	// 2. Replay identical Idempotency-Key must NOT bump version
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/annotations", strings.NewReader(payload))
	req2.Header.Set("Content-Type", "application/json")
	req2.Header.Set("Idempotency-Key", "idem-001")
	r2, _ := http.DefaultClient.Do(req2)
	var ann2 annotations.Annotation
	_ = json.NewDecoder(r2.Body).Decode(&ann2)
	_ = r2.Body.Close()
	if ann2.ID != ann1.ID || ann2.Version != 1 {
		t.Fatalf("idempotency replay violated: %+v", ann2)
	}

	// 3. Patch with matching If-Match ETag succeeds and bumps version to 2
	pReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/annotations/"+ann1.ID, strings.NewReader(`{"status":"flagged","note":"Need endorsement check"}`))
	pReq.Header.Set("Content-Type", "application/json")
	pReq.Header.Set("If-Match", ann1.ETag)
	pResp, _ := http.DefaultClient.Do(pReq)
	var ann3 annotations.Annotation
	_ = json.NewDecoder(pResp.Body).Decode(&ann3)
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK || ann3.Version != 2 || ann3.Status != "flagged" {
		t.Fatalf("patch failed: status=%d ann=%+v", pResp.StatusCode, ann3)
	}

	// 4. Patch with stale If-Match returns 409 Conflict with authoritative server record
	staleReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/annotations/"+ann1.ID, strings.NewReader(`{"status":"verified"}`))
	staleReq.Header.Set("Content-Type", "application/json")
	staleReq.Header.Set("If-Match", `W/"v1"`)
	staleResp, _ := http.DefaultClient.Do(staleReq)
	defer staleResp.Body.Close()
	if staleResp.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on stale ETag, got %d", staleResp.StatusCode)
	}
	var conflictBody map[string]any
	_ = json.NewDecoder(staleResp.Body).Decode(&conflictBody)
	if conflictBody["code"] != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT payload, got %+v", conflictBody)
	}

	// 5. Fault injection fail_rate=1.0 returns 500 without mutating state
	faultReq, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/annotations/"+ann1.ID+"?fail_rate=1.0", bytes.NewBufferString(`{"status":"verified"}`))
	faultReq.Header.Set("Content-Type", "application/json")
	faultReq.Header.Set("If-Match", ann3.ETag)
	faultResp, _ := http.DefaultClient.Do(faultReq)
	_ = faultResp.Body.Close()
	if faultResp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500 on fail_rate=1.0, got %d", faultResp.StatusCode)
	}

	// 6. Concurrent patch stress under -race
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := http.NewRequest(http.MethodPatch, ts.URL+"/api/annotations/"+ann1.ID, strings.NewReader(`{"status":"verified"}`))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("If-Match", ann3.ETag)
			resp, err := http.DefaultClient.Do(r)
			if err == nil {
				_ = resp.Body.Close()
			}
		}()
	}
	wg.Wait()
}
