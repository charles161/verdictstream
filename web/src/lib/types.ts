export type BBox = [number, number, number, number]; // [x0, y0, x1, y1] normalized top-left [0..1]

export interface DocumentMeta {
  docId: string;
  exhibitCode: string;
  title: string;
  category: string;
  startPage: number;
  endPage: number;
  docketRef: string;
}

export interface PageManifestEntry {
  p: number; // 1-based page number
  w: number; // PDF points width
  h: number; // PDF points height
  d: string; // docId
  s: string; // section
  o: 'portrait' | 'landscape';
}

export interface PresetQuery {
  id: string;
  label: string;
  query: string;
}

export interface Manifest {
  caseTitle: string;
  docketNumber: string;
  totalPages: number;
  totalClauses: number;
  pdfUrl: string;
  documents: DocumentMeta[];
  pages: PageManifestEntry[];
  presetQueries: PresetQuery[];
}

export interface Clause {
  id: string;
  docId: string;
  exhibitCode: string;
  docTitle: string;
  page: number;
  section: string;
  clauseCode: string;
  heading: string;
  body: string;
  lines?: string[];
  bbox: BBox;
  riskLevel: 'info' | 'material' | 'critical';
  tags: string[];
}

export interface TableRow {
  period: string;
  category: string;
  claimedUsd: string;
  auditedUsd: string;
  varianceUsd: string;
  status: string;
}

export interface PageSpec {
  page: number;
  docId: string;
  exhibitCode: string;
  docTitle: string;
  batesNumber: string;
  widthPt: number;
  heightPt: number;
  orientation: 'portrait' | 'landscape';
  section: string;
  header: string;
  footer: string;
  watermark?: string;
  clauses: Clause[];
  tableRows?: TableRow[];
}

export interface SearchIndexItem {
  id: string;
  docId: string;
  exhibitCode: string;
  page: number;
  clauseCode: string;
  section: string;
  heading: string;
  snippet: string;
  bbox: BBox;
  riskLevel: 'info' | 'material' | 'critical';
}

export interface SignalRanks {
  bm25Rank: number;
  trgmRank: number;
  vecRank: number;
  cosine: number;
}

export interface CitationEvent {
  citationId: string;
  marker: string;
  clauseId: string;
  docId: string;
  exhibitCode: string;
  docTitle: string;
  page: number;
  section: string;
  clauseCode: string;
  heading: string;
  bbox: BBox;
  confidence: number;
  excerpt: string;
  rrfScore: number;
  ranks: SignalRanks;
}

export interface RetrievalEvent {
  query: string;
  elapsedMs: number;
  totalIndexed: number;
  totalPages: number;
  engine: string;
  hitCount: number;
  topPages: number[];
}

export interface DoneEvent {
  totalTokens: number;
  citationCount: number;
  elapsedMs: number;
  groundedRatio: number;
}

export type ReviewStatus = 'pending' | 'verified' | 'flagged' | 'amended';

export interface Annotation {
  id: string;
  clauseId: string;
  docId: string;
  page: number;
  clauseCode: string;
  bbox: BBox;
  status: ReviewStatus;
  reviewer: string;
  note: string;
  version: number;
  etag: string;
  updatedAt: string;
}

export interface HighlightTarget {
  citationId: string;
  marker: string;
  clauseId: string;
  clauseCode: string;
  page: number;
  bbox: BBox;
  confidence: number;
  status?: ReviewStatus;
}

export interface RollbackBanner {
  id: string;
  clauseId: string;
  clauseCode: string;
  page: number;
  attemptedStatus: ReviewStatus;
  restoredStatus: ReviewStatus;
  reason: string;
  code: string;
  serverCurrent?: Annotation | null;
  retryPayload: {
    citation: CitationEvent;
    status: ReviewStatus;
    note?: string;
  };
}
