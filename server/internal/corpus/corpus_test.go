package corpus

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestGenerateCorpus500PagesInvariants(t *testing.T) {
	c := GenerateCorpus(500)
	if len(c.Pages) != 500 {
		t.Fatalf("expected 500 pages, got %d", len(c.Pages))
	}
	if len(c.Documents) != 5 {
		t.Fatalf("expected 5 exhibits, got %d", len(c.Documents))
	}
	if len(c.Clauses) < 1800 {
		t.Fatalf("expected >=1800 clauses across 500 pages, got %d", len(c.Clauses))
	}

	var portraitCount, landscapeCount int
	for i, p := range c.Pages {
		if p.Page != i+1 {
			t.Fatalf("page index mismatch at %d: got %d", i, p.Page)
		}
		if p.Orientation == "landscape" {
			landscapeCount++
			if p.WidthPt != LandscapeWidthPt || p.HeightPt != LandscapeHeightPt {
				t.Fatalf("page %d landscape dimensions mismatch: %vx%v", p.Page, p.WidthPt, p.HeightPt)
			}
			if len(p.TableRows) == 0 {
				t.Fatalf("page %d landscape exhibit missing table rows", p.Page)
			}
		} else {
			portraitCount++
			if p.WidthPt != PortraitWidthPt || p.HeightPt != PortraitHeightPt {
				t.Fatalf("page %d portrait dimensions mismatch: %vx%v", p.Page, p.WidthPt, p.HeightPt)
			}
		}
		for _, cl := range p.Clauses {
			if cl.BBox[0] < 0 || cl.BBox[1] < 0 || cl.BBox[2] > 1 || cl.BBox[3] > 1 ||
				cl.BBox[2] <= cl.BBox[0] || cl.BBox[3] <= cl.BBox[1] {
				t.Fatalf("invalid bbox on clause %s (p.%d): %+v", cl.ID, p.Page, cl.BBox)
			}
		}
	}

	if landscapeCount != 20 || portraitCount != 480 {
		t.Fatalf("expected 480 portrait + 20 landscape pages, got %d + %d", portraitCount, landscapeCount)
	}

	// Verify manifest compactness
	manifestBytes, err := json.Marshal(c.BuildManifest())
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if len(manifestBytes) > 80_000 {
		t.Fatalf("manifest too large for instant zero-CLS boot: %d bytes", len(manifestBytes))
	}
}

func TestWritePDFValidStructure(t *testing.T) {
	c := GenerateCorpus(30)
	var buf bytes.Buffer
	if err := WritePDF(&buf, c); err != nil {
		t.Fatalf("WritePDF failed: %v", err)
	}
	data := buf.String()
	if !strings.HasPrefix(data, "%PDF-1.4\n") {
		t.Fatalf("missing PDF-1.4 header")
	}
	if !strings.Contains(data, "/Count 30") {
		t.Fatalf("missing /Count 30 in Pages catalog")
	}
	if !strings.Contains(data, "/MediaBox [0 0 792.0 612.0]") {
		t.Fatalf("missing landscape MediaBox on page 25")
	}
	if !strings.Contains(data, "xref\n") || !strings.HasSuffix(data, "%%EOF\n") {
		t.Fatalf("missing xref or EOF trailer")
	}
}
