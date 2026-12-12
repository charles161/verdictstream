package corpus

// BBox is a normalized [x0, y0, x1, y1] bounding box in top-left page coordinates [0..1].
type BBox [4]float64

// Document describes a logical exhibit within the multi-document packet.
type Document struct {
	DocID       string `json:"docId"`
	ExhibitCode string `json:"exhibitCode"`
	Title       string `json:"title"`
	Category    string `json:"category"`
	StartPage   int    `json:"startPage"`
	EndPage     int    `json:"endPage"`
	DocketRef   string `json:"docketRef"`
}

// Clause is an addressable legal or insurance evidence block with exact page geometry.
type Clause struct {
	ID          string   `json:"id"`
	DocID       string   `json:"docId"`
	ExhibitCode string   `json:"exhibitCode"`
	DocTitle    string   `json:"docTitle"`
	Page        int      `json:"page"`
	Section     string   `json:"section"`
	ClauseCode  string   `json:"clauseCode"`
	Heading     string   `json:"heading"`
	Body        string   `json:"body"`
	Lines       []string `json:"lines,omitempty"`
	BBox        BBox     `json:"bbox"`
	RiskLevel   string   `json:"riskLevel"` // info | material | critical
	Tags        []string `json:"tags"`
}

// TableRow represents a structured row on landscape financial/loss schedule exhibits.
type TableRow struct {
	Period      string `json:"period"`
	Category    string `json:"category"`
	ClaimedUSD  string `json:"claimedUsd"`
	AuditedUSD  string `json:"auditedUsd"`
	VarianceUSD string `json:"varianceUsd"`
	Status      string `json:"status"`
}

// PageSpec holds the full layout and vector geometry for one page of the 500-page packet.
type PageSpec struct {
	Page        int        `json:"page"`
	DocID       string     `json:"docId"`
	ExhibitCode string     `json:"exhibitCode"`
	DocTitle    string     `json:"docTitle"`
	BatesNumber string     `json:"batesNumber"`
	WidthPt     float64    `json:"widthPt"`
	HeightPt    float64    `json:"heightPt"`
	Orientation string     `json:"orientation"` // portrait | landscape
	Section     string     `json:"section"`
	Header      string     `json:"header"`
	Footer      string     `json:"footer"`
	Watermark   string     `json:"watermark,omitempty"`
	Clauses     []Clause   `json:"clauses"`
	TableRows   []TableRow `json:"tableRows,omitempty"`
}

// PageManifestEntry is the ultra-compact geometry record sent on boot to guarantee 0.00 CLS.
type PageManifestEntry struct {
	Page        int     `json:"p"`
	WidthPt     float64 `json:"w"`
	HeightPt    float64 `json:"h"`
	DocID       string  `json:"d"`
	Section     string  `json:"s"`
	Orientation string  `json:"o"`
}

// Manifest is returned by GET /api/corpus/manifest for instant zero-CLS viewport reservation.
type Manifest struct {
	CaseTitle     string              `json:"caseTitle"`
	DocketNumber  string              `json:"docketNumber"`
	TotalPages    int                 `json:"totalPages"`
	TotalClauses  int                 `json:"totalClauses"`
	PDFPath       string              `json:"pdfUrl"`
	Documents     []Document          `json:"documents"`
	Pages         []PageManifestEntry `json:"pages"`
	PresetQueries []PresetQuery       `json:"presetQueries"`
}

// PresetQuery exposes high-signal legal and underwriting investigation queries.
type PresetQuery struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Query string `json:"query"`
}

// SearchIndexItem is the compact client-side Worker search entry.
type SearchIndexItem struct {
	ID          string `json:"id"`
	DocID       string `json:"docId"`
	ExhibitCode string `json:"exhibitCode"`
	Page        int    `json:"page"`
	ClauseCode  string `json:"clauseCode"`
	Section     string `json:"section"`
	Heading     string `json:"heading"`
	Snippet     string `json:"snippet"`
	BBox        BBox   `json:"bbox"`
	RiskLevel   string `json:"riskLevel"`
}

// Corpus holds all generated exhibits, pages, and indexed clauses.
type Corpus struct {
	CaseTitle    string     `json:"caseTitle"`
	DocketNumber string     `json:"docketNumber"`
	Documents    []Document `json:"documents"`
	Pages        []PageSpec `json:"pages"`
	Clauses      []Clause   `json:"clauses"`
}
