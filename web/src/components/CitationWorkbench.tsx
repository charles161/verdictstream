import React, { useMemo, useState } from 'react';
import type {
  Annotation,
  CitationEvent,
  DoneEvent,
  PresetQuery,
  RetrievalEvent,
  ReviewStatus,
  RollbackBanner,
} from '../lib/types';

export type FaultMode = 'none' | '500' | '409';

interface CitationWorkbenchProps {
  presets: PresetQuery[];
  query: string;
  onQueryChange: (q: string) => void;
  onRunStream: (q?: string) => void;
  onStopStream: () => void;
  isStreaming: boolean;
  streamText: string;
  retrieval: RetrievalEvent | null;
  doneInfo: DoneEvent | null;
  ttftMs: number | null;
  citations: CitationEvent[];
  activeCitationId: string | null;
  annotationsByClause: Record<string, Annotation>;
  pendingClauseIds: Record<string, boolean>;
  faultMode: FaultMode;
  onFaultModeChange: (mode: FaultMode) => void;
  rollbackBanner: RollbackBanner | null;
  onDismissRollback: () => void;
  onRetryRollback: () => void;
  onJumpToCitation: (citation: CitationEvent) => void;
  onHoverCitation: (citation: CitationEvent | null) => void;
  onReviewAction: (citation: CitationEvent, status: ReviewStatus, note?: string) => void;
  onUndoReview: (citation: CitationEvent) => void;
  canUndoClause: (clauseId: string) => boolean;
}

export const CitationWorkbench = React.memo(function CitationWorkbench({
  presets,
  query,
  onQueryChange,
  onRunStream,
  onStopStream,
  isStreaming,
  streamText,
  retrieval,
  doneInfo,
  ttftMs,
  citations,
  activeCitationId,
  annotationsByClause,
  pendingClauseIds,
  faultMode,
  onFaultModeChange,
  rollbackBanner,
  onDismissRollback,
  onRetryRollback,
  onJumpToCitation,
  onHoverCitation,
  onReviewAction,
  onUndoReview,
  canUndoClause,
}: CitationWorkbenchProps) {
  const [editingNoteClauseId, setEditingNoteClauseId] = useState<string | null>(null);
  const [noteDraft, setNoteDraft] = useState('');

  const citationsByMarker = useMemo(() => {
    const m = new Map<string, CitationEvent>();
    for (const c of citations) {
      m.set(c.marker, c);
    }
    return m;
  }, [citations]);

  // Parse inline [1]..[N] markers into clickable interactive citation chips
  const renderedNarrative = useMemo(() => {
    if (!streamText) return null;
    const parts = streamText.split(/(\[\d+\])/g);
    return parts.map((part, idx) => {
      const match = /^\[\d+\]$/.test(part);
      if (match) {
        const cit = citationsByMarker.get(part);
        if (cit) {
          const isActive = cit.citationId === activeCitationId;
          return (
            <button
              key={`mk-${idx}-${cit.citationId}`}
              type="button"
              className={`vs-inline-cit${isActive ? ' vs-inline-cit-active' : ''}`}
              data-inline-marker={part}
              data-citation-id={cit.citationId}
              onClick={() => onJumpToCitation(cit)}
              onMouseEnter={() => onHoverCitation(cit)}
              onMouseLeave={() => onHoverCitation(null)}
              title={`Jump to ${cit.exhibitCode}, Page ${cit.page} (${cit.clauseCode})`}
            >
              {part}
              <span className="vs-inline-cit-pg">p.{cit.page}</span>
            </button>
          );
        }
      }
      return <React.Fragment key={`tx-${idx}`}>{part}</React.Fragment>;
    });
  }, [streamText, citationsByMarker, activeCitationId, onJumpToCitation, onHoverCitation]);

  const verifiedCount = useMemo(
    () => citations.filter((c) => annotationsByClause[c.clauseId]?.status === 'verified').length,
    [citations, annotationsByClause],
  );
  const flaggedCount = useMemo(
    () => citations.filter((c) => annotationsByClause[c.clauseId]?.status === 'flagged').length,
    [citations, annotationsByClause],
  );

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    onRunStream(query);
  };

  return (
    <aside className="vs-workbench-pane" aria-label="Grounded AI citation analysis and review queue">
      {/* Query & Preset Controls */}
      <div className="vs-wb-section vs-query-box">
        <div className="vs-wb-header-row">
          <h2 className="vs-wb-title">Grounded Evidence Synthesis</h2>
          <span className="vs-engine-badge" title="Hybrid BM25 + pg_trgm + pgvector RRF">
            Hybrid RRF + SSE
          </span>
        </div>

        <form className="vs-query-form" onSubmit={handleSubmit}>
          <label htmlFor="vs-query-input" className="sr-only">
            Legal or underwriting evidence query
          </label>
          <input
            id="vs-query-input"
            type="text"
            className="vs-query-input"
            value={query}
            onChange={(e) => onQueryChange(e.target.value)}
            placeholder="Ask about clauses, exclusions, sub-limits, or testimony..."
          />
          {isStreaming ? (
            <button type="button" className="vs-btn vs-btn-stop" onClick={onStopStream}>
              Stop
            </button>
          ) : (
            <button type="submit" className="vs-btn vs-btn-primary" data-testid="stream-btn">
              Analyze
            </button>
          )}
        </form>

        <div className="vs-preset-row" role="group" aria-label="Case investigation presets">
          {presets.map((p) => (
            <button
              key={p.id}
              type="button"
              className={`vs-preset-chip${query === p.query ? ' vs-preset-chip-active' : ''}`}
              onClick={() => {
                onQueryChange(p.query);
                onRunStream(p.query);
              }}
            >
              {p.label}
            </button>
          ))}
        </div>
      </div>

      {/* Streaming Narrative & Retrieval Telemetry */}
      <div className="vs-wb-section vs-stream-box">
        <div className="vs-stream-meta">
          <span className="vs-mono-pill">
            {retrieval
              ? `RRF ${retrieval.elapsedMs.toFixed(2)}ms · ${retrieval.totalIndexed.toLocaleString()} clauses${ttftMs !== null ? ` · TTFT ${ttftMs.toFixed(1)}ms` : ''}`
              : 'Ready to retrieve across 500 pages'}
          </span>
          {doneInfo && (
            <span className="vs-mono-pill vs-pill-green">
              {doneInfo.citationCount} citations · 100% grounded
            </span>
          )}
          {isStreaming && <span className="vs-live-dot">STREAMING</span>}
        </div>

        <div className="vs-narrative-body" data-testid="sse-narrative" aria-live="polite">
          {renderedNarrative ?? (
            <p className="vs-empty-hint">
              Select a preset question or enter a clause query to stream grounded findings linked
              directly to exact page bounding boxes.
            </p>
          )}
        </div>
      </div>

      {/* Rollback / Conflict Banner */}
      {rollbackBanner && (
        <div className="vs-rollback-banner" role="alert" data-testid="rollback-banner">
          <div className="vs-rollback-head">
            <strong>
              Optimistic Rollback ({rollbackBanner.code})
            </strong>
            <span>
              {rollbackBanner.clauseCode} (p. {rollbackBanner.page}) reverted{' '}
              {rollbackBanner.attemptedStatus} -&gt; {rollbackBanner.restoredStatus}
            </span>
          </div>
          <p className="vs-rollback-msg">{rollbackBanner.reason}</p>
          {rollbackBanner.serverCurrent && (
            <div className="vs-conflict-diff">
              Server authoritative state: <code>{rollbackBanner.serverCurrent.status}</code> (
              <code>{rollbackBanner.serverCurrent.etag}</code>, reviewer{' '}
              {rollbackBanner.serverCurrent.reviewer})
            </div>
          )}
          <div className="vs-rollback-actions">
            <button type="button" className="vs-btn vs-btn-sm vs-btn-primary" onClick={onRetryRollback}>
              Retry on Live Sync
            </button>
            <button type="button" className="vs-btn vs-btn-sm vs-btn-ghost" onClick={onDismissRollback}>
              Dismiss
            </button>
          </div>
        </div>
      )}

      {/* Optimistic Review Queue */}
      <div className="vs-wb-section vs-queue-box">
        <div className="vs-queue-header">
          <div>
            <h3 className="vs-wb-subtitle">
              Evidence Review Queue ({citations.length})
            </h3>
            <span className="vs-queue-tally">
              {verifiedCount} verified · {flaggedCount} flagged
            </span>
          </div>

          <div
            className="vs-fault-toggle"
            role="group"
            aria-label="Server sync fault injection mode"
            data-testid="fault-mode-group"
            title="Inject deterministic server error to verify optimistic rollback"
          >
            <button
              type="button"
              data-fault-mode="none"
              className={`vs-fault-btn${faultMode === 'none' ? ' is-active' : ''}`}
              onClick={() => onFaultModeChange('none')}
            >
              Live
            </button>
            <button
              type="button"
              data-fault-mode="500"
              className={`vs-fault-btn${faultMode === '500' ? ' is-active vs-fault-danger' : ''}`}
              onClick={() => onFaultModeChange('500')}
            >
              Sim 500
            </button>
            <button
              type="button"
              data-fault-mode="409"
              className={`vs-fault-btn${faultMode === '409' ? ' is-active vs-fault-danger' : ''}`}
              onClick={() => onFaultModeChange('409')}
            >
              Sim 409
            </button>
          </div>
        </div>

        <div className="vs-citation-list" data-testid="citation-queue">
          {citations.map((cit) => {
            const ann = annotationsByClause[cit.clauseId];
            const status: ReviewStatus = ann?.status ?? 'pending';
            const isPendingSync = Boolean(pendingClauseIds[cit.clauseId]);
            const isActive = cit.citationId === activeCitationId;
            const isEditingNote = editingNoteClauseId === cit.clauseId;

            return (
              <div
                key={cit.citationId}
                className={`vs-cit-card vs-cit-card-${status}${isActive ? ' vs-cit-card-active' : ''}`}
                data-citation-card={cit.citationId}
                data-clause-id={cit.clauseId}
                data-review-status={status}
                onMouseEnter={() => onHoverCitation(cit)}
                onMouseLeave={() => onHoverCitation(null)}
              >
                <div className="vs-cit-card-top">
                  <button
                    type="button"
                    className="vs-cit-jump-btn"
                    data-jump-citation={cit.citationId}
                    onClick={() => onJumpToCitation(cit)}
                  >
                    <span className="vs-cit-marker">{cit.marker}</span>
                    <span className="vs-cit-code">{cit.clauseCode}</span>
                    <span className="vs-cit-page-pill">
                      {cit.exhibitCode} · p. {cit.page}
                    </span>
                  </button>
                  <span className={`vs-status-pill vs-status-${status}`}>
                    {isPendingSync ? 'SAVING...' : status.toUpperCase()}
                  </span>
                </div>

                <div className="vs-cit-heading">{cit.heading}</div>
                <p className="vs-cit-excerpt">{cit.excerpt}</p>

                <div className="vs-cit-signals">
                  <span>Conf {Math.round(cit.confidence * 100)}%</span>
                  <span>BM25 #{cit.ranks.bm25Rank || '-'}</span>
                  <span>TRGM #{cit.ranks.trgmRank || '-'}</span>
                  <span>VEC #{cit.ranks.vecRank || '-'}</span>
                  {ann?.etag && <span className="vs-etag-chip">{ann.etag}</span>}
                </div>

                {ann?.note && !isEditingNote && (
                  <div className="vs-cit-note-display">
                    Note: {ann.note}
                  </div>
                )}

                {isEditingNote && (
                  <form
                    className="vs-note-form"
                    onSubmit={(e) => {
                      e.preventDefault();
                      onReviewAction(cit, status === 'pending' ? 'amended' : status, noteDraft);
                      setEditingNoteClauseId(null);
                    }}
                  >
                    <input
                      type="text"
                      className="vs-note-input"
                      value={noteDraft}
                      onChange={(e) => setNoteDraft(e.target.value)}
                      placeholder="Add counsel audit note..."
                      autoFocus
                    />
                    <button type="submit" className="vs-btn vs-btn-xs vs-btn-primary">
                      Save
                    </button>
                    <button
                      type="button"
                      className="vs-btn vs-btn-xs vs-btn-ghost"
                      onClick={() => setEditingNoteClauseId(null)}
                    >
                      Cancel
                    </button>
                  </form>
                )}

                <div className="vs-cit-actions">
                  <button
                    type="button"
                    className={`vs-act-btn vs-act-verify${status === 'verified' ? ' is-selected' : ''}`}
                    data-action="verify"
                    onClick={() => onReviewAction(cit, 'verified')}
                  >
                    Verify
                  </button>
                  <button
                    type="button"
                    className={`vs-act-btn vs-act-flag${status === 'flagged' ? ' is-selected' : ''}`}
                    data-action="flag"
                    onClick={() => onReviewAction(cit, 'flagged')}
                  >
                    Flag
                  </button>
                  <button
                    type="button"
                    className="vs-act-btn vs-act-note"
                    data-action="note"
                    onClick={() => {
                      setNoteDraft(ann?.note ?? '');
                      setEditingNoteClauseId(isEditingNote ? null : cit.clauseId);
                    }}
                  >
                    Note
                  </button>
                  {canUndoClause(cit.clauseId) && (
                    <button
                      type="button"
                      className="vs-act-btn vs-act-undo"
                      data-action="undo"
                      onClick={() => onUndoReview(cit)}
                    >
                      Undo
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      </div>
    </aside>
  );
});
