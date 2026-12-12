package corpus

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
)

// WritePDF generates a valid, spec-compliant PDF 1.4 document with FlateDecode streams,
// real mixed portrait/landscape MediaBoxes, typography, borders, and clause coordinates
// matching PageSpec.Clauses bounding boxes.
func WritePDF(w io.Writer, c *Corpus) error {
	var buf bytes.Buffer
	writeStr := func(s string) {
		buf.WriteString(s)
	}

	// PDF Header with binary marker comment
	writeStr("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	// Object layout:
	// 1: Catalog
	// 2: Pages
	// 3: Font /F1 (Times-Roman)
	// 4: Font /F2 (Helvetica-Bold)
	// 5: Font /F3 (Courier)
	// For each page i in 0..N-1:
	//   pageObj = 6 + i*2
	//   streamObj = 7 + i*2
	totalPages := len(c.Pages)
	totalObjs := 5 + totalPages*2
	offsets := make([]int, totalObjs+1)

	// 1: Catalog
	offsets[1] = buf.Len()
	writeStr("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2: Pages tree
	offsets[2] = buf.Len()
	var kids strings.Builder
	for i := 0; i < totalPages; i++ {
		if i > 0 {
			kids.WriteByte(' ')
		}
		fmt.Fprintf(&kids, "%d 0 R", 6+i*2)
	}
	fmt.Fprintf(&buf, "2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", kids.String(), totalPages)

	// 3, 4, 5: Standard Type1 fonts (zero external font embedding bloat)
	offsets[3] = buf.Len()
	writeStr("3 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Times-Roman /Encoding /WinAnsiEncoding >>\nendobj\n")
	offsets[4] = buf.Len()
	writeStr("4 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\nendobj\n")
	offsets[5] = buf.Len()
	writeStr("5 0 obj\n<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>\nendobj\n")

	// Pages & compressed streams
	for i, page := range c.Pages {
		pageObj := 6 + i*2
		streamObj := 7 + i*2

		offsets[pageObj] = buf.Len()
		fmt.Fprintf(&buf,
			"%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.1f %.1f] /Resources << /Font << /F1 3 0 R /F2 4 0 R /F3 5 0 R >> >> /Contents %d 0 R >>\nendobj\n",
			pageObj, page.WidthPt, page.HeightPt, streamObj,
		)

		rawStream := buildPDFPageStream(page)
		var compressed bytes.Buffer
		zw, err := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
		if err != nil {
			return err
		}
		if _, err := zw.Write([]byte(rawStream)); err != nil {
			return err
		}
		if err := zw.Close(); err != nil {
			return err
		}

		offsets[streamObj] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n<< /Length %d /Filter /FlateDecode >>\nstream\n", streamObj, compressed.Len())
		buf.Write(compressed.Bytes())
		writeStr("\nendstream\nendobj\n")
	}

	// Cross-reference table
	xrefOffset := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n", totalObjs+1)
	writeStr("0000000000 65535 f \n")
	for id := 1; id <= totalObjs; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}

	// Trailer
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefOffset)

	_, err := w.Write(buf.Bytes())
	return err
}

func buildPDFPageStream(p PageSpec) string {
	var sb strings.Builder
	w, h := p.WidthPt, p.HeightPt
	toPDFY := func(normY float64) float64 {
		return h * (1.0 - normY)
	}

	// Archival page margin rule and header bar
	sb.WriteString("0.97 0.96 0.94 rg\n")
	fmt.Fprintf(&sb, "0 %.2f %.2f %.2f re f\n", h*0.925, w, h*0.075)
	sb.WriteString("0.78 0.75 0.70 RG 0.7 w\n")
	fmt.Fprintf(&sb, "%.2f %.2f m %.2f %.2f l S\n", w*0.06, h*0.925, w*0.94, h*0.925)
	fmt.Fprintf(&sb, "%.2f %.2f m %.2f %.2f l S\n", w*0.06, h*0.075, w*0.94, h*0.075)

	// Running header text
	sb.WriteString("0.18 0.17 0.15 rg\n")
	fmt.Fprintf(&sb, "BT /F2 8 Tf %.2f %.2f Td (%s) Tj ET\n", w*0.07, h*0.955, pdfEscape(p.Header))
	fmt.Fprintf(&sb, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", w*0.80, h*0.955, pdfEscape(p.BatesNumber))

	// Section banner
	sb.WriteString("0.10 0.09 0.08 rg\n")
	fmt.Fprintf(&sb, "BT /F2 12 Tf %.2f %.2f Td (%s) Tj ET\n", w*0.07, toPDFY(0.112), pdfEscape(p.Section))

	// Landscape financial schedule table if present
	if len(p.TableRows) > 0 {
		tableTop := toPDFY(0.16)
		rowH := 28.0
		sb.WriteString("0.92 0.90 0.86 rg\n")
		fmt.Fprintf(&sb, "%.2f %.2f %.2f %.2f re f\n", w*0.07, tableTop-rowH, w*0.86, rowH)
		sb.WriteString("0.15 0.14 0.12 rg\n")
		fmt.Fprintf(&sb, "BT /F2 8.5 Tf %.2f %.2f Td (PERIOD          CATEGORY                                CLAIMED       AUDITED       VARIANCE     STATUS) Tj ET\n",
			w*0.08, tableTop-18)

		for rIdx, row := range p.TableRows {
			ry := tableTop - float64(rIdx+2)*rowH
			sb.WriteString("0.82 0.80 0.76 RG 0.5 w\n")
			fmt.Fprintf(&sb, "%.2f %.2f m %.2f %.2f l S\n", w*0.07, ry, w*0.93, ry)
			sb.WriteString("0.12 0.11 0.10 rg\n")
			line := fmt.Sprintf("%-14s  %-38s  %-12s  %-12s  %-11s  %s",
				row.Period, row.Category, row.ClaimedUSD, row.AuditedUSD, row.VarianceUSD, row.Status)
			fmt.Fprintf(&sb, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", w*0.08, ry+10, pdfEscape(line))
		}
	}

	// Clauses positioned strictly inside their BBox coordinates
	for _, cl := range p.Clauses {
		x0 := cl.BBox[0] * w
		yTop := toPDFY(cl.BBox[1])
		boxW := (cl.BBox[2] - cl.BBox[0]) * w
		boxH := (cl.BBox[3] - cl.BBox[1]) * h
		yBot := yTop - boxH

		// Subtle archival box border
		sb.WriteString("0.86 0.84 0.80 RG 0.5 w\n")
		fmt.Fprintf(&sb, "%.2f %.2f %.2f %.2f re S\n", x0, yBot, boxW, boxH)

		// Clause code + heading
		sb.WriteString("0.55 0.16 0.12 rg\n")
		fmt.Fprintf(&sb, "BT /F3 8 Tf %.2f %.2f Td (%s) Tj ET\n", x0+8, yTop-14, pdfEscape(cl.ClauseCode))
		sb.WriteString("0.10 0.09 0.08 rg\n")
		fmt.Fprintf(&sb, "BT /F2 9.5 Tf %.2f %.2f Td (%s) Tj ET\n", x0+8, yTop-28, pdfEscape(cl.Heading))

		// Body lines
		sb.WriteString("0.16 0.15 0.14 rg\n")
		lineY := yTop - 43
		for li, ln := range cl.Lines {
			if li >= 6 || lineY < yBot+8 {
				break
			}
			fmt.Fprintf(&sb, "BT /F1 9 Tf %.2f %.2f Td (%s) Tj ET\n", x0+8, lineY, pdfEscape(ln))
			lineY -= 12.2
		}
	}

	// Footer
	sb.WriteString("0.38 0.36 0.33 rg\n")
	fmt.Fprintf(&sb, "BT /F3 7.5 Tf %.2f %.2f Td (%s) Tj ET\n", w*0.07, h*0.045, pdfEscape(p.Footer))
	return sb.String()
}

func pdfEscape(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	for _, r := range s {
		switch {
		case r == '\\':
			sb.WriteString(`\\`)
		case r == '(':
			sb.WriteString(`\(`)
		case r == ')':
			sb.WriteString(`\)`)
		case r == '§':
			sb.WriteString("Sec.")
		case r < 32 || r > 126:
			sb.WriteByte(' ')
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}
