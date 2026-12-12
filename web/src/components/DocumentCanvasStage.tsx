import React, {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from 'react';
import { LruBitmapCache } from '../lib/lruBitmapCache';
import type { Annotation, BBox, HighlightTarget, Manifest, ReviewStatus } from '../lib/types';
import {
  buildVirtualLayout,
  computeScrollTopForTarget,
  findVisibleRange,
  type PageSlot,
} from '../lib/virtualLayout';

export interface ViewerTelemetry {
  activePage: number;
  mountedPages: number;
  lruEntries: number;
  lruMax: number;
  lruHits: number;
  lruMisses: number;
  lruEvictions: number;
  lastRenderMs: number;
  lastHitMs: number;
}

export interface DocumentCanvasStageHandle {
  scrollToPage: (page: number, bbox?: BBox, smooth?: boolean) => void;
  getScrollContainer: () => HTMLDivElement | null;
}

interface DocumentCanvasStageProps {
  manifest: Manifest | null;
  highlights: HighlightTarget[];
  activeHighlightId: string | null;
  annotationsByClause: Record<string, Annotation>;
  onActivePageChange: (page: number) => void;
  onTelemetryChange: (telemetry: ViewerTelemetry) => void;
  onHighlightClick: (citationId: string) => void;
}

interface WorkerRenderedMsg {
  type: 'rendered';
  requestId: number;
  page: number;
  width: number;
  height: number;
  renderMs: number;
  bitmap: ImageBitmap;
}

declare global {
  interface Window {
    __verdictStreamMetrics?: {
      workerRenderMs: number[];
      cacheHitMs: number[];
      citationJumpPaintMs: number[];
      sseTtftMs: number | null;
      sseTokenToBBoxMs: number[];
      lruStats: () => ReturnType<LruBitmapCache['stats']>;
      mountedPages: number;
      activePage: number;
    };
  }
}

const PageTileCanvas = React.memo(function PageTileCanvas({
  slot,
  tileVersion,
  getCachedBitmap,
  pageHighlights,
  activeHighlightId,
  annotationsByClause,
  onHighlightClick,
}: {
  slot: PageSlot;
  tileVersion: number;
  getCachedBitmap: (page: number, width: number) => ImageBitmap | undefined;
  pageHighlights: HighlightTarget[];
  activeHighlightId: string | null;
  annotationsByClause: Record<string, Annotation>;
  onHighlightClick: (citationId: string) => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const bmp = getCachedBitmap(slot.page, slot.width);
    if (!bmp) return;

    if (canvas.width !== bmp.width || canvas.height !== bmp.height) {
      canvas.width = bmp.width;
      canvas.height = bmp.height;
    }
    const ctx = canvas.getContext('2d', { alpha: false });
    if (ctx) {
      ctx.drawImage(bmp, 0, 0);
    }
  }, [slot.page, slot.width, tileVersion, getCachedBitmap]);

  return (
    <article
      className="vs-page-slot"
      data-page={slot.page}
      data-orientation={slot.orientation}
      style={{
        width: `${slot.width}px`,
        height: `${slot.height}px`,
        transform: `translate3d(-50%, ${slot.top}px, 0)`,
      }}
    >
      <canvas
        ref={canvasRef}
        className="vs-page-canvas"
        style={{ width: `${slot.width}px`, height: `${slot.height}px` }}
        aria-label={`Page ${slot.page} - ${slot.section}`}
      />
      <div className="vs-page-badge" aria-hidden="true">
        p. {slot.page} {slot.orientation === 'landscape' ? 'LANDSCAPE' : ''}
      </div>

      {/* GPU-composited bounding-box citation overlay layer */}
      <div className="vs-bbox-layer" aria-label={`Citations on page ${slot.page}`}>
        {pageHighlights.map((hl) => {
          const ann = annotationsByClause[hl.clauseId];
          const status: ReviewStatus = ann?.status ?? hl.status ?? 'pending';
          const isActive = hl.citationId === activeHighlightId;
          const left = hl.bbox[0] * slot.width;
          const top = hl.bbox[1] * slot.height;
          const width = (hl.bbox[2] - hl.bbox[0]) * slot.width;
          const height = (hl.bbox[3] - hl.bbox[1]) * slot.height;

          return (
            <button
              key={hl.citationId}
              type="button"
              className={`vs-bbox-rect vs-bbox-${status}${isActive ? ' vs-bbox-active' : ''}`}
              data-citation-id={hl.citationId}
              data-clause-id={hl.clauseId}
              style={{
                width: `${width}px`,
                height: `${height}px`,
                transform: `translate3d(${left}px, ${top}px, 0)`,
              }}
              onClick={() => onHighlightClick(hl.citationId)}
              title={`${hl.marker} ${hl.clauseCode} (${Math.round(hl.confidence * 100)}% match)`}
            >
              <span className="vs-bbox-tag">
                {hl.marker} {Math.round(hl.confidence * 100)}%
                {status !== 'pending' ? ` · ${status.toUpperCase()}` : ''}
              </span>
            </button>
          );
        })}
      </div>
    </article>
  );
});

export const DocumentCanvasStage = React.memo(
  forwardRef<DocumentCanvasStageHandle, DocumentCanvasStageProps>(function DocumentCanvasStage(
    {
      manifest,
      highlights,
      activeHighlightId,
      annotationsByClause,
      onActivePageChange,
      onTelemetryChange,
      onHighlightClick,
    },
    ref,
  ) {
    const scrollRef = useRef<HTMLDivElement | null>(null);
    const workerRef = useRef<Worker | null>(null);
    const cacheRef = useRef<LruBitmapCache<ImageBitmap>>(new LruBitmapCache(24, 42 * 1024 * 1024));
    const pendingPagesRef = useRef<Set<number>>(new Set());
    const reqCounterRef = useRef(0);
    const rafScrollRef = useRef<number | null>(null);
    const lastRenderMsRef = useRef(0);
    const lastHitMsRef = useRef(0);
    const lastReportedPageRef = useRef(1);
    const lastTelemetryAtRef = useRef(0);

    const [stageSize, setStageSize] = useState({ width: 720, height: 760 });
    const [scrollTop, setScrollTop] = useState(0);
    const [tileVersions, setTileVersions] = useState<Record<number, number>>({});

    // Initialize shared telemetry inspection surface
    useEffect(() => {
      if (!window.__verdictStreamMetrics) {
        window.__verdictStreamMetrics = {
          workerRenderMs: [],
          cacheHitMs: [],
          citationJumpPaintMs: [],
          sseTtftMs: null,
          sseTokenToBBoxMs: [],
          lruStats: () => cacheRef.current.stats(),
          mountedPages: 0,
          activePage: 1,
        };
      } else {
        window.__verdictStreamMetrics.lruStats = () => cacheRef.current.stats();
      }
    }, []);

    // Measure stage dimensions cleanly via ResizeObserver (no layout shift)
    useEffect(() => {
      const el = scrollRef.current;
      if (!el) return;
      const update = () => {
        const w = Math.floor(el.clientWidth);
        const h = Math.floor(el.clientHeight);
        if (w > 100 && h > 100) {
          setStageSize((prev) => (prev.width === w && prev.height === h ? prev : { width: w, height: h }));
        }
      };
      update();
      const ro = new ResizeObserver(update);
      ro.observe(el);
      return () => ro.disconnect();
    }, []);

    // Spawn OffscreenCanvas tiling Web Worker once
    useEffect(() => {
      const worker = new Worker(new URL('../workers/pageTile.worker.ts', import.meta.url), {
        type: 'module',
      });
      workerRef.current = worker;
      const cache = cacheRef.current;

      worker.onmessage = (ev: MessageEvent<WorkerRenderedMsg | { type: 'error'; page: number }>) => {
        const msg = ev.data;
        if (msg.type === 'error') {
          pendingPagesRef.current.delete(msg.page);
          return;
        }
        if (msg.type === 'rendered') {
          pendingPagesRef.current.delete(msg.page);
          const key = `${msg.page}@${msg.width}`;
          cache.set(key, msg.page, msg.bitmap, msg.renderMs);
          lastRenderMsRef.current = msg.renderMs;
          window.__verdictStreamMetrics?.workerRenderMs.push(msg.renderMs);
          setTileVersions((prev) => ({
            ...prev,
            [msg.page]: (prev[msg.page] ?? 0) + 1,
          }));
        }
      };

      return () => {
        worker.terminate();
        workerRef.current = null;
        pendingPagesRef.current.clear();
        cache.clear();
      };
    }, []);

    // Pre-computed exact 500-page geometry (0.000 CLS)
    const layout = useMemo(() => {
      if (!manifest) return buildVirtualLayout([], stageSize.width);
      return buildVirtualLayout(manifest.pages, stageSize.width);
    }, [manifest, stageSize.width]);

    const visible = useMemo(
      () => findVisibleRange(layout.slots, scrollTop, stageSize.height, 1),
      [layout.slots, scrollTop, stageSize.height],
    );

    const visibleSlots = useMemo(() => {
      if (visible.endIndex < visible.startIndex) return [];
      return layout.slots.slice(visible.startIndex, visible.endIndex + 1);
    }, [layout.slots, visible.startIndex, visible.endIndex]);

    // Group highlights by page for O(1) slot lookup
    const highlightsByPage = useMemo(() => {
      const map = new Map<number, HighlightTarget[]>();
      for (const h of highlights) {
        let list = map.get(h.page);
        if (!list) {
          list = [];
          map.set(h.page, list);
        }
        list.push(h);
      }
      return map;
    }, [highlights]);

    // Dispatch Worker rasterization for visible + 1-ahead pages; cancel out-of-window jobs
    useEffect(() => {
      const worker = workerRef.current;
      if (!worker || visibleSlots.length === 0) return;

      const wantedPages = new Set<number>();
      for (const slot of visibleSlots) {
        wantedPages.add(slot.page);
      }
      // Speculative 1-ahead prefetch beyond overscan for buttery scrolling
      const nextIdx = visible.endIndex + 1;
      if (nextIdx < layout.slots.length) {
        wantedPages.add(layout.slots[nextIdx].page);
      }

      // Cancel stale in-flight page jobs no longer near viewport
      for (const pendingPage of Array.from(pendingPagesRef.current)) {
        if (!wantedPages.has(pendingPage)) {
          worker.postMessage({ type: 'cancel', page: pendingPage });
          pendingPagesRef.current.delete(pendingPage);
        }
      }

      const dpr = Math.min(2, window.devicePixelRatio || 1);
      const apiBase = window.location.origin;

      const requestSlot = (slot: PageSlot) => {
        const key = `${slot.page}@${slot.width}`;
        const t0 = performance.now();
        const cached = cacheRef.current.get(key);
        if (cached) {
          const hitMs = Math.round((performance.now() - t0) * 1000) / 1000;
          lastHitMsRef.current = hitMs;
          window.__verdictStreamMetrics?.cacheHitMs.push(hitMs);
          return;
        }
        if (pendingPagesRef.current.has(slot.page)) return;
        pendingPagesRef.current.add(slot.page);
        reqCounterRef.current += 1;
        worker.postMessage({
          type: 'render',
          requestId: reqCounterRef.current,
          page: slot.page,
          width: slot.width,
          height: slot.height,
          dpr,
          apiBase,
        });
      };

      for (const slot of visibleSlots) {
        requestSlot(slot);
      }
      if (nextIdx < layout.slots.length) {
        requestSlot(layout.slots[nextIdx]);
      }

      const st = cacheRef.current.stats();
      if (window.__verdictStreamMetrics) {
        window.__verdictStreamMetrics.mountedPages = visibleSlots.length;
        window.__verdictStreamMetrics.activePage = visible.activePage;
      }
      if (lastReportedPageRef.current !== visible.activePage) {
        lastReportedPageRef.current = visible.activePage;
        onActivePageChange(visible.activePage);
      }
      const nowMs = performance.now();
      if (nowMs - lastTelemetryAtRef.current >= 160) {
        lastTelemetryAtRef.current = nowMs;
        onTelemetryChange({
          activePage: visible.activePage,
          mountedPages: visibleSlots.length,
          lruEntries: st.entries,
          lruMax: st.maxEntries,
          lruHits: st.hits,
          lruMisses: st.misses,
          lruEvictions: st.evictions,
          lastRenderMs: lastRenderMsRef.current,
          lastHitMs: lastHitMsRef.current,
        });
      }
    }, [visibleSlots, visible.endIndex, visible.activePage, layout.slots, onActivePageChange, onTelemetryChange]);

    // Refresh telemetry after tile finishes rendering (throttled to avoid root re-render storms)
    useEffect(() => {
      const nowMs = performance.now();
      if (nowMs - lastTelemetryAtRef.current < 160 && Object.keys(tileVersions).length > 2) {
        return;
      }
      lastTelemetryAtRef.current = nowMs;
      const st = cacheRef.current.stats();
      onTelemetryChange({
        activePage: visible.activePage,
        mountedPages: visibleSlots.length,
        lruEntries: st.entries,
        lruMax: st.maxEntries,
        lruHits: st.hits,
        lruMisses: st.misses,
        lruEvictions: st.evictions,
        lastRenderMs: lastRenderMsRef.current,
        lastHitMs: lastHitMsRef.current,
      });
    }, [tileVersions, visible.activePage, visibleSlots.length, onTelemetryChange]);

    const getCachedBitmap = useCallback((page: number, width: number) => {
      return cacheRef.current.get(`${page}@${width}`)?.bitmap;
    }, []);

    // Coalesce scroll events to rAF so rapid 500-page scrolling stays locked at 60fps
    const handleScroll = useCallback(() => {
      if (rafScrollRef.current !== null) return;
      rafScrollRef.current = requestAnimationFrame(() => {
        rafScrollRef.current = null;
        if (scrollRef.current) {
          setScrollTop(scrollRef.current.scrollTop);
        }
      });
    }, []);

    useEffect(() => {
      return () => {
        if (rafScrollRef.current !== null) cancelAnimationFrame(rafScrollRef.current);
      };
    }, []);

    useImperativeHandle(
      ref,
      () => ({
        scrollToPage: (page: number, bbox?: BBox, smooth = false) => {
          const el = scrollRef.current;
          if (!el || layout.slots.length === 0) return;
          const t0 = performance.now();
          const targetTop = computeScrollTopForTarget(layout.slots, page, bbox, el.clientHeight);
          el.scrollTo({ top: targetTop, behavior: smooth ? 'smooth' : 'auto' });
          setScrollTop(targetTop);
          requestAnimationFrame(() => {
            const elapsed = Math.round((performance.now() - t0) * 100) / 100;
            window.__verdictStreamMetrics?.citationJumpPaintMs.push(elapsed);
          });
        },
        getScrollContainer: () => scrollRef.current,
      }),
      [layout.slots],
    );

    return (
      <section className="vs-viewer-pane" aria-label="Virtualized 500-page document canvas">
        <div
          ref={scrollRef}
          className="vs-scroll-viewport"
          onScroll={handleScroll}
          tabIndex={0}
          aria-label="500-page evidence binder scroll viewport"
        >
          <div
            className="vs-virtual-spacer"
            style={{ height: `${layout.totalHeight}px` }}
            data-total-pages={manifest?.totalPages ?? 0}
            data-mounted-pages={visibleSlots.length}
          >
            {visibleSlots.map((slot) => (
              <PageTileCanvas
                key={slot.page}
                slot={slot}
                tileVersion={tileVersions[slot.page] ?? 0}
                getCachedBitmap={getCachedBitmap}
                pageHighlights={highlightsByPage.get(slot.page) ?? EMPTY_HIGHLIGHTS}
                activeHighlightId={activeHighlightId}
                annotationsByClause={annotationsByClause}
                onHighlightClick={onHighlightClick}
              />
            ))}
          </div>
        </div>
      </section>
    );
  }),
);

const EMPTY_HIGHLIGHTS: HighlightTarget[] = [];
