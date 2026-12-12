import React, {
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { CitationWorkbench, type FaultMode } from './components/CitationWorkbench';
import {
  DocumentCanvasStage,
  type DocumentCanvasStageHandle,
  type ViewerTelemetry,
} from './components/DocumentCanvasStage';
import { SearchDrawer } from './components/SearchDrawer';
import { enqueuePendingMutation, removePendingMutation } from './lib/idbQueue';
import { streamAnalysisSSE } from './lib/sseClient';
import type {
  Annotation,
  CitationEvent,
  DoneEvent,
  HighlightTarget,
  Manifest,
  RetrievalEvent,
  ReviewStatus,
  RollbackBanner,
  SearchIndexItem,
} from './lib/types';

type MobileTab = 'document' | 'citations';

interface SearchWorkerReply {
  type: 'ready' | 'results' | 'error';
  count?: number;
  requestId?: number;
  elapsedMs?: number;
  totalMatches?: number;
  hits?: SearchIndexItem[];
}

export function App() {
  const viewerRef = useRef<DocumentCanvasStageHandle | null>(null);
  const sseAbortRef = useRef<AbortController | null>(null);
  const searchWorkerRef = useRef<Worker | null>(null);
  const searchReqIdRef = useRef(0);
  const tokenBufferRef = useRef('');
  const tokenFlushRafRef = useRef<number | null>(null);
  const undoStackRef = useRef<Record<string, Annotation | null>>({});

  const [manifest, setManifest] = useState<Manifest | null>(null);
  const [activePage, setActivePage] = useState(1);
  const [pageInput, setPageInput] = useState('1');
  const [mobileTab, setMobileTab] = useState<MobileTab>('document');

  const [telemetry, setTelemetry] = useState<ViewerTelemetry>({
    activePage: 1,
    mountedPages: 0,
    lruEntries: 0,
    lruMax: 24,
    lruHits: 0,
    lruMisses: 0,
    lruEvictions: 0,
    lastRenderMs: 0,
    lastHitMs: 0,
  });

  // Client-side Worker search state
  const [searchQuery, setSearchQuery] = useState('');
  const deferredSearchQuery = useDeferredValue(searchQuery);
  const [searchResults, setSearchResults] = useState<SearchIndexItem[]>([]);
  const [searchTotal, setSearchTotal] = useState(0);
  const [searchElapsedMs, setSearchElapsedMs] = useState(0);
  const [searchIndexCount, setSearchIndexCount] = useState(0);
  const [searchOpen, setSearchOpen] = useState(false);

  // SSE analysis & citation stream state
  const [analysisQuery, setAnalysisQuery] = useState(
    'Does Section 14(b)(ii) exclude the supply-chain firmware outage and chiller breakdown?',
  );
  const [isStreaming, setIsStreaming] = useState(false);
  const [streamText, setStreamText] = useState('');
  const [retrieval, setRetrieval] = useState<RetrievalEvent | null>(null);
  const [doneInfo, setDoneInfo] = useState<DoneEvent | null>(null);
  const [ttftMs, setTtftMs] = useState<number | null>(null);
  const [citations, setCitations] = useState<CitationEvent[]>([]);
  const [activeCitationId, setActiveCitationId] = useState<string | null>(null);
  const [hoveredCitation, setHoveredCitation] = useState<CitationEvent | null>(null);

  // Optimistic annotations state
  const [annotationsByClause, setAnnotationsByClause] = useState<Record<string, Annotation>>({});
  const [pendingClauseIds, setPendingClauseIds] = useState<Record<string, boolean>>({});
  const [faultMode, setFaultMode] = useState<FaultMode>('none');
  const [rollbackBanner, setRollbackBanner] = useState<RollbackBanner | null>(null);
  const [undoVersion, setUndoVersion] = useState(0);

  // Boot: load compact 500-page geometry manifest + existing annotations in parallel
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const [mResp, aResp] = await Promise.all([
          fetch('/api/corpus/manifest'),
          fetch('/api/annotations'),
        ]);
        if (!cancelled && mResp.ok) {
          const m = (await mResp.json()) as Manifest;
          setManifest(m);
        }
        if (!cancelled && aResp.ok) {
          const aJson = (await aResp.json()) as { annotations: Annotation[] };
          const map: Record<string, Annotation> = {};
          for (const ann of aJson.annotations ?? []) {
            map[ann.clauseId] = ann;
          }
          setAnnotationsByClause(map);
        }
      } catch {
        // Handled cleanly in empty state
      }
    })();
    return () => {
      cancelled = true;
    };
  }, []);

  // Spawn Search Web Worker lazily after first paint so LCP stays minimal
  useEffect(() => {
    const worker = new Worker(new URL('./workers/search.worker.ts', import.meta.url), {
      type: 'module',
    });
    searchWorkerRef.current = worker;

    worker.onmessage = (ev: MessageEvent<SearchWorkerReply>) => {
      const msg = ev.data;
      if (msg.type === 'ready' && msg.count !== undefined) {
        setSearchIndexCount(msg.count);
      } else if (msg.type === 'results' && msg.requestId === searchReqIdRef.current) {
        setSearchResults(msg.hits ?? []);
        setSearchTotal(msg.totalMatches ?? 0);
        setSearchElapsedMs(msg.elapsedMs ?? 0);
      }
    };

    const timer = window.setTimeout(() => {
      worker.postMessage({ type: 'init', apiBase: window.location.origin });
    }, 60);

    return () => {
      window.clearTimeout(timer);
      worker.terminate();
      searchWorkerRef.current = null;
    };
  }, []);

  // Dispatch deferred search queries to Search Web Worker
  useEffect(() => {
    const worker = searchWorkerRef.current;
    if (!worker) return;
    const q = deferredSearchQuery.trim();
    if (!q) {
      setSearchResults([]);
      setSearchTotal(0);
      setSearchOpen(false);
      return;
    }
    searchReqIdRef.current += 1;
    setSearchOpen(true);
    worker.postMessage({
      type: 'query',
      requestId: searchReqIdRef.current,
      q,
      limit: 12,
    });
  }, [deferredSearchQuery]);

  // Keep page jumper input synchronized with scroll position
  useEffect(() => {
    setPageInput(String(activePage));
  }, [activePage]);

  // Keyboard shortcuts: '/' focuses search, Escape closes popover
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setSearchOpen(false);
      } else if (
        (e.key === '/' || (e.key.toLowerCase() === 'k' && (e.metaKey || e.ctrlKey))) &&
        document.activeElement?.tagName !== 'INPUT'
      ) {
        e.preventDefault();
        document.getElementById('vs-global-search')?.focus();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  // Live SSE streaming synthesis handler (rAF-coalesced token flush so canvas never thrashes)
  const runStream = useCallback(
    (overrideQuery?: string) => {
      const q = (overrideQuery ?? analysisQuery).trim();
      if (!q) return;

      sseAbortRef.current?.abort();
      const ac = new AbortController();
      sseAbortRef.current = ac;

      tokenBufferRef.current = '';
      if (tokenFlushRafRef.current !== null) {
        cancelAnimationFrame(tokenFlushRafRef.current);
        tokenFlushRafRef.current = null;
      }

      const startMs = performance.now();
      let firstTokenSeen = false;
      setIsStreaming(true);
      setStreamText('');
      setRetrieval(null);
      setDoneInfo(null);
      setTtftMs(null);
      setCitations([]);
      setActiveCitationId(null);

      void streamAnalysisSSE(
        q,
        {
          onRetrieval: (ev) => {
            setRetrieval(ev);
          },
          onCitation: (ev, receivedAtMs) => {
            setCitations((prev) => [...prev, ev]);
            setActiveCitationId((prev) => prev ?? ev.citationId);
            requestAnimationFrame(() => {
              const paintLag = Math.round((performance.now() - receivedAtMs) * 100) / 100;
              window.__verdictStreamMetrics?.sseTokenToBBoxMs.push(paintLag);
            });
          },
          onToken: (delta, _seq, receivedAtMs) => {
            if (!firstTokenSeen) {
              firstTokenSeen = true;
              const ttft = Math.round((receivedAtMs - startMs) * 100) / 100;
              setTtftMs(ttft);
              if (window.__verdictStreamMetrics) {
                window.__verdictStreamMetrics.sseTtftMs = ttft;
              }
            }
            tokenBufferRef.current += delta;
            if (tokenFlushRafRef.current === null) {
              tokenFlushRafRef.current = requestAnimationFrame(() => {
                tokenFlushRafRef.current = null;
                setStreamText(tokenBufferRef.current);
              });
            }
          },
          onDone: (ev) => {
            if (tokenFlushRafRef.current !== null) {
              cancelAnimationFrame(tokenFlushRafRef.current);
              tokenFlushRafRef.current = null;
            }
            setStreamText(tokenBufferRef.current);
            setDoneInfo(ev);
            setIsStreaming(false);
          },
          onError: () => {
            setIsStreaming(false);
          },
        },
        ac.signal,
        12,
      );
    },
    [analysisQuery],
  );

  // Auto-run initial grounded analysis once manifest loads so workspace opens alive
  const initialStreamedRef = useRef(false);
  useEffect(() => {
    if (manifest && !initialStreamedRef.current) {
      initialStreamedRef.current = true;
      runStream(manifest.presetQueries[0]?.query ?? analysisQuery);
    }
  }, [manifest, runStream, analysisQuery]);

  const stopStream = useCallback(() => {
    sseAbortRef.current?.abort();
    setIsStreaming(false);
  }, []);

  const jumpToCitation = useCallback((cit: CitationEvent) => {
    setActiveCitationId(cit.citationId);
    setMobileTab('document');
    viewerRef.current?.scrollToPage(cit.page, cit.bbox, false);
  }, []);

  const handleSelectSearchHit = useCallback((item: SearchIndexItem) => {
    setSearchOpen(false);
    setMobileTab('document');
    setActiveCitationId(`search-${item.id}`);
    viewerRef.current?.scrollToPage(item.page, item.bbox, false);
  }, []);

  const handleHighlightClick = useCallback((citationId: string) => {
    setActiveCitationId(citationId);
    const card = document.querySelector(`[data-citation-card="${citationId}"]`);
    if (card) {
      card.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    }
  }, []);

  // Optimistic mutation with IndexedDB persistence, ETag/Idempotency-Key, and automatic rollback
  const executeReviewAction = useCallback(
    async (
      cit: CitationEvent,
      nextStatus: ReviewStatus,
      noteOverride?: string,
      overrideFaultMode?: FaultMode,
    ) => {
      const effectiveFault = overrideFaultMode ?? faultMode;
      const existing = annotationsByClause[cit.clauseId] ?? null;
      const prevStatus: ReviewStatus = existing?.status ?? 'pending';
      const nextNote = noteOverride !== undefined ? noteOverride : existing?.note ?? '';
      const idempotencyKey = `mut-${cit.clauseId}-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;

      // Save snapshot for Undo & rollback
      undoStackRef.current[cit.clauseId] = existing ? { ...existing } : null;
      setUndoVersion((v) => v + 1);
      setRollbackBanner(null);

      // 1. Apply immediate optimistic UI state (<16ms INP)
      const optimistic: Annotation = {
        id: existing?.id ?? `opt-${cit.clauseId}`,
        clauseId: cit.clauseId,
        docId: cit.docId,
        page: cit.page,
        clauseCode: cit.clauseCode,
        bbox: cit.bbox,
        status: nextStatus,
        reviewer: existing?.reviewer ?? 'Senior Counsel',
        note: nextNote,
        version: (existing?.version ?? 0) + 1,
        etag: existing?.etag ?? 'W/"v0"',
        updatedAt: new Date().toISOString(),
      };

      setAnnotationsByClause((prev) => ({ ...prev, [cit.clauseId]: optimistic }));
      setPendingClauseIds((prev) => ({ ...prev, [cit.clauseId]: true }));

      // 2. Persist mutation intent asynchronously in IndexedDB
      void enqueuePendingMutation({
        idempotencyKey,
        clauseId: cit.clauseId,
        annotationId: existing?.id,
        status: nextStatus,
        note: nextNote,
        previousStatus: prevStatus,
        createdAt: Date.now(),
      });

      // 3. Reconcile against Go versioned annotation API
      try {
        const headers: Record<string, string> = {
          'Content-Type': 'application/json',
          'Idempotency-Key': idempotencyKey,
        };
        if (effectiveFault === '500') {
          headers['X-Simulate-Failure'] = '500';
        } else if (effectiveFault === '409') {
          headers['X-Simulate-Failure'] = '409';
        }

        let resp: Response;
        if (existing && !existing.id.startsWith('opt-')) {
          headers['If-Match'] = existing.etag;
          resp = await fetch(`/api/annotations/${encodeURIComponent(existing.id)}`, {
            method: 'PATCH',
            headers,
            body: JSON.stringify({
              status: nextStatus,
              note: nextNote,
              reviewer: 'Senior Counsel',
            }),
          });
        } else {
          resp = await fetch('/api/annotations', {
            method: 'POST',
            headers,
            body: JSON.stringify({
              clauseId: cit.clauseId,
              docId: cit.docId,
              page: cit.page,
              clauseCode: cit.clauseCode,
              bbox: cit.bbox,
              status: nextStatus,
              note: nextNote,
              reviewer: 'Senior Counsel',
            }),
          });
        }

        if (!resp.ok) {
          const errJson = (await resp.json().catch(() => ({}))) as {
            error?: string;
            code?: string;
            current?: Annotation | null;
          };

          // Roll back ONLY this clause cleanly to prior snapshot (or authoritative server row)
          setAnnotationsByClause((prev) => {
            const next = { ...prev };
            if (errJson.current) {
              next[cit.clauseId] = errJson.current;
            } else if (existing) {
              next[cit.clauseId] = existing;
            } else {
              delete next[cit.clauseId];
            }
            return next;
          });

          setRollbackBanner({
            id: idempotencyKey,
            clauseId: cit.clauseId,
            clauseCode: cit.clauseCode,
            page: cit.page,
            attemptedStatus: nextStatus,
            restoredStatus: errJson.current?.status ?? prevStatus,
            reason: errJson.error ?? `Server rejected mutation with HTTP ${resp.status}`,
            code: errJson.code ?? `HTTP_${resp.status}`,
            serverCurrent: errJson.current ?? null,
            retryPayload: { citation: cit, status: nextStatus, note: nextNote },
          });
          return;
        }

        const saved = (await resp.json()) as Annotation;
        setAnnotationsByClause((prev) => ({ ...prev, [cit.clauseId]: saved }));
      } catch (err) {
        // Network error rollback
        setAnnotationsByClause((prev) => {
          const next = { ...prev };
          if (existing) next[cit.clauseId] = existing;
          else delete next[cit.clauseId];
          return next;
        });
        setRollbackBanner({
          id: idempotencyKey,
          clauseId: cit.clauseId,
          clauseCode: cit.clauseCode,
          page: cit.page,
          attemptedStatus: nextStatus,
          restoredStatus: prevStatus,
          reason: err instanceof Error ? err.message : 'Network failure during review sync',
          code: 'NETWORK_ERROR',
          retryPayload: { citation: cit, status: nextStatus, note: nextNote },
        });
      } finally {
        setPendingClauseIds((prev) => {
          const next = { ...prev };
          delete next[cit.clauseId];
          return next;
        });
        void removePendingMutation(idempotencyKey);
      }
    },
    [annotationsByClause, faultMode],
  );

  const handleUndoReview = useCallback(
    (cit: CitationEvent) => {
      const prior = undoStackRef.current[cit.clauseId];
      const restoreStatus: ReviewStatus = prior?.status ?? 'pending';
      void executeReviewAction(cit, restoreStatus, prior?.note ?? '');
    },
    [executeReviewAction],
  );

  const canUndoClause = useCallback(
    (clauseId: string) => {
      void undoVersion;
      return Object.prototype.hasOwnProperty.call(undoStackRef.current, clauseId);
    },
    [undoVersion],
  );

  // Merge active citation stream + hovered search/citation overlays for the canvas stage
  const highlights = useMemo<HighlightTarget[]>(() => {
    const out: HighlightTarget[] = citations.map((c) => ({
      citationId: c.citationId,
      marker: c.marker,
      clauseId: c.clauseId,
      clauseCode: c.clauseCode,
      page: c.page,
      bbox: c.bbox,
      confidence: c.confidence,
      status: annotationsByClause[c.clauseId]?.status,
    }));

    // Include hovered citation if not already listed
    if (hoveredCitation && !out.some((h) => h.citationId === hoveredCitation.citationId)) {
      out.push({
        citationId: hoveredCitation.citationId,
        marker: hoveredCitation.marker,
        clauseId: hoveredCitation.clauseId,
        clauseCode: hoveredCitation.clauseCode,
        page: hoveredCitation.page,
        bbox: hoveredCitation.bbox,
        confidence: hoveredCitation.confidence,
      });
    }
    return out;
  }, [citations, hoveredCitation, annotationsByClause]);

  const activeHighlightId = hoveredCitation?.citationId ?? activeCitationId;

  const handlePageJumpSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const num = Math.max(1, Math.min(manifest?.totalPages ?? 500, Number(pageInput) || 1));
    viewerRef.current?.scrollToPage(num, undefined, false);
  };

  return (
    <div className="vs-shell">
      {/* Top Precision Legal Header */}
      <header className="vs-topbar">
        <div className="vs-brand">
          <span className="vs-brand-seal" aria-hidden="true">VS</span>
          <div className="vs-brand-copy">
            <h1 className="vs-brand-name">VerdictStream</h1>
            <span className="vs-docket-sub">
              {manifest ? `${manifest.docketNumber} · ${manifest.totalPages}p · ${manifest.documents.length} Exhibits` : 'Loading 500p dossier...'}
            </span>
          </div>
        </div>

        {/* Off-Main-Thread 500-Page Worker Search */}
        <div className="vs-search-wrap">
          <label htmlFor="vs-global-search" className="sr-only">
            Search all 500 pages in Web Worker
          </label>
          <input
            id="vs-global-search"
            type="search"
            className="vs-search-input"
            value={searchQuery}
            onChange={(e) => setSearchQuery(e.target.value)}
            onFocus={() => searchQuery.trim() && setSearchOpen(true)}
            placeholder="Search 500 pages (e.g. Section 14(b)(ii), Endorsement #12, 551)..."
          />
          <kbd className="vs-search-kbd" aria-hidden="true">/</kbd>
          {searchOpen && (
            <SearchDrawer
              query={searchQuery}
              results={searchResults}
              totalMatches={searchTotal}
              elapsedMs={searchElapsedMs}
              indexCount={searchIndexCount}
              onSelect={handleSelectSearchHit}
              onClose={() => setSearchOpen(false)}
            />
          )}
        </div>

        {/* Page Jumper + Telemetry + Native PDF Link */}
        <div className="vs-topbar-right">
          <form className="vs-page-jumper" onSubmit={handlePageJumpSubmit}>
            <label htmlFor="vs-page-num" className="vs-page-label">Page</label>
            <input
              id="vs-page-num"
              type="number"
              min={1}
              max={manifest?.totalPages ?? 500}
              value={pageInput}
              onChange={(e) => setPageInput(e.target.value)}
              className="vs-page-input"
            />
            <span className="vs-page-total">/ {manifest?.totalPages ?? 500}</span>
          </form>

          <div className="vs-telemetry-pill" data-testid="telemetry-pill" title="Live OffscreenCanvas Worker & LRU cache telemetry">
            <span>DOM {telemetry.mountedPages}p</span>
            <span>LRU {telemetry.lruEntries}/{telemetry.lruMax}</span>
            <span>{telemetry.lastRenderMs.toFixed(1)}ms</span>
          </div>

          <a
            href="/api/corpus/pdf"
            target="_blank"
            rel="noreferrer"
            className="vs-pdf-link"
          >
            500p PDF
          </a>
        </div>
      </header>

      {/* Exhibit Jump Ribbon */}
      <nav className="vs-exhibit-strip" aria-label="Exhibit binder navigation">
        {manifest?.documents.map((doc) => {
          const isCurrent = activePage >= doc.startPage && activePage <= doc.endPage;
          return (
            <button
              key={doc.docId}
              type="button"
              className={`vs-exhibit-pill${isCurrent ? ' vs-exhibit-pill-active' : ''}`}
              onClick={() => {
                setMobileTab('document');
                viewerRef.current?.scrollToPage(doc.startPage, undefined, false);
              }}
            >
              <span className="vs-exhibit-code">{doc.exhibitCode}</span>
              <span className="vs-exhibit-title">{doc.category}</span>
              <span className="vs-exhibit-range">
                p.{doc.startPage}-{doc.endPage}
              </span>
            </button>
          );
        })}
      </nav>

      {/* Mobile Tab Switcher (390px viewport, 0px overflow) */}
      <div className="vs-mobile-tabs" role="tablist" aria-label="Workbench view">
        <button
          type="button"
          role="tab"
          aria-selected={mobileTab === 'document'}
          className={`vs-mobile-tab${mobileTab === 'document' ? ' is-active' : ''}`}
          onClick={() => setMobileTab('document')}
        >
          Document (p.{activePage}/{manifest?.totalPages ?? 500})
        </button>
        <button
          type="button"
          role="tab"
          aria-selected={mobileTab === 'citations'}
          className={`vs-mobile-tab${mobileTab === 'citations' ? ' is-active' : ''}`}
          onClick={() => setMobileTab('citations')}
        >
          AI Citations ({citations.length})
        </button>
      </div>

      {/* Main Split-Pane Stage */}
      <main className={`vs-main-stage vs-mobile-mode-${mobileTab}`}>
        <DocumentCanvasStage
          ref={viewerRef}
          manifest={manifest}
          highlights={highlights}
          activeHighlightId={activeHighlightId}
          annotationsByClause={annotationsByClause}
          onActivePageChange={setActivePage}
          onTelemetryChange={setTelemetry}
          onHighlightClick={handleHighlightClick}
        />

        <CitationWorkbench
          presets={manifest?.presetQueries ?? []}
          query={analysisQuery}
          onQueryChange={setAnalysisQuery}
          onRunStream={runStream}
          onStopStream={stopStream}
          isStreaming={isStreaming}
          streamText={streamText}
          retrieval={retrieval}
          doneInfo={doneInfo}
          ttftMs={ttftMs}
          citations={citations}
          activeCitationId={activeCitationId}
          annotationsByClause={annotationsByClause}
          pendingClauseIds={pendingClauseIds}
          faultMode={faultMode}
          onFaultModeChange={setFaultMode}
          rollbackBanner={rollbackBanner}
          onDismissRollback={() => setRollbackBanner(null)}
          onRetryRollback={() => {
            if (!rollbackBanner) return;
            const { citation, status, note } = rollbackBanner.retryPayload;
            setFaultMode('none');
            void executeReviewAction(citation, status, note, 'none');
          }}
          onJumpToCitation={jumpToCitation}
          onHoverCitation={setHoveredCitation}
          onReviewAction={(cit, st, note) => void executeReviewAction(cit, st, note)}
          onUndoReview={handleUndoReview}
          canUndoClause={canUndoClause}
        />
      </main>
    </div>
  );
}
