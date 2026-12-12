import { describe, expect, it, vi } from 'vitest';
import { LruBitmapCache, type ClosableBitmap } from './lruBitmapCache';
import {
  buildVirtualLayout,
  computeScrollTopForTarget,
  findVisibleRange,
} from './virtualLayout';
import type { PageManifestEntry } from './types';

function mockBitmap(w = 600, h = 800): ClosableBitmap & { closed: boolean } {
  return {
    width: w,
    height: h,
    closed: false,
    close() {
      this.closed = true;
    },
  };
}

describe('LruBitmapCache', () => {
  it('evicts least-recently-used bitmaps and calls bitmap.close()', () => {
    const cache = new LruBitmapCache<ReturnType<typeof mockBitmap>>(3, 64 * 1024 * 1024);
    const b1 = mockBitmap();
    const b2 = mockBitmap();
    const b3 = mockBitmap();
    const b4 = mockBitmap();

    cache.set('1@600', 1, b1, 4.1);
    cache.set('2@600', 2, b2, 3.8);
    cache.set('3@600', 3, b3, 4.0);

    // Access page 1 so page 2 becomes the LRU victim
    expect(cache.get('1@600')?.bitmap).toBe(b1);
    cache.set('4@600', 4, b4, 3.5);

    expect(b2.closed).toBe(true);
    expect(b1.closed).toBe(false);
    expect(b3.closed).toBe(false);
    expect(b4.closed).toBe(false);

    const st = cache.stats();
    expect(st.entries).toBe(3);
    expect(st.hits).toBe(1);
    expect(st.evictions).toBe(1);

    cache.clear();
    expect(b1.closed && b3.closed && b4.closed).toBe(true);
  });

  it('enforces maxBytes budget even below maxEntries', () => {
    // 1000x1000x4 = 4MB per bitmap; maxBytes = 8MB allows at most 2 bitmaps
    const cache = new LruBitmapCache<ReturnType<typeof mockBitmap>>(24, 8 * 1024 * 1024);
    const b1 = mockBitmap(1000, 1000);
    const b2 = mockBitmap(1000, 1000);
    const b3 = mockBitmap(1000, 1000);

    cache.set('1@1000', 1, b1, 2);
    cache.set('2@1000', 2, b2, 2);
    cache.set('3@1000', 3, b3, 2);

    expect(b1.closed).toBe(true);
    expect(cache.stats().entries).toBe(2);
    expect(cache.stats().bytes).toBeLessThanOrEqual(8 * 1024 * 1024);
  });
});

describe('virtualLayout (500 mixed portrait/landscape pages)', () => {
  const pages: PageManifestEntry[] = Array.from({ length: 500 }, (_, i) => {
    const p = i + 1;
    const isLandscape = p % 25 === 0;
    return {
      p,
      w: isLandscape ? 792 : 612,
      h: isLandscape ? 612 : 792,
      d: p <= 110 ? 'EXH-A' : 'EXH-B',
      s: `Section ${p}`,
      o: isLandscape ? 'landscape' : 'portrait',
    };
  });

  it('precomputes exact mixed aspect-ratio slots and keeps mounted window bounded', () => {
    const layout = buildVirtualLayout(pages, 760);
    expect(layout.slots).toHaveLength(500);
    expect(layout.totalHeight).toBeGreaterThan(350_000);

    // Page 25 is landscape (wider than tall), page 24 is portrait (taller than wide)
    expect(layout.slots[24].width).toBeGreaterThan(layout.slots[24].height);
    expect(layout.slots[23].height).toBeGreaterThan(layout.slots[23].width);

    for (const targetPage of [1, 42, 250, 500]) {
      const top = computeScrollTopForTarget(layout.slots, targetPage, [0.1, 0.35, 0.9, 0.5], 800);
      const vis = findVisibleRange(layout.slots, top, 800, 1);
      const mountedCount = vis.endIndex - vis.startIndex + 1;
      expect(mountedCount).toBeGreaterThanOrEqual(2);
      expect(mountedCount).toBeLessThanOrEqual(5);
      expect(vis.activePage).toBe(targetPage);
    }
  });
});

describe('streamAnalysisSSE chunk framing', () => {
  it('parses split SSE chunks into retrieval, citation, token, and done callbacks', async () => {
    const { streamAnalysisSSE } = await import('./sseClient');
    const encoder = new TextEncoder();
    const chunks = [
      'event: retrieval\ndata: {"query":"test","elapsedMs":1.2,"totalIndexed":1960,"totalPages":500,"engine":"hybrid-rrf","hitCount":1,"topPages":[42]}\n\n',
      'event: citation\ndata: {"citationId":"c1","marker":"[1]","clauseId":"CL-0042-2","docId":"EXH-A","exhibitCode":"Exhibit A","docTitle":"Policy","page":42,"section":"Art XIV","clauseCode":"Section 14(b)(ii)","heading":"Cyber","bbox":[0.1,0.3,0.9,0.5],"confidence":0.97,"excerpt":"Ex","rrfScore":0.04,"ranks":{"bm25Rank":1,"trgmRank":1,"vecRank":1,"cosine":0.9}}\n',
      '\nevent: token\ndata: {"seq":1,"delta":"Coverage "}\n\nevent: token\ndata: {"seq":2,"delta":"applies [1]"}\n\nevent: done\ndata: {"totalTokens":2,"citationCount":1,"elapsedMs":15,"groundedRatio":1}\n\n',
    ];

    const stream = new ReadableStream<Uint8Array>({
      start(controller) {
        for (const ch of chunks) controller.enqueue(encoder.encode(ch));
        controller.close();
      },
    });

    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValueOnce(
      new Response(stream, {
        status: 200,
        headers: { 'Content-Type': 'text/event-stream' },
      }),
    );

    const events: string[] = [];
    let text = '';
    await streamAnalysisSSE(
      'Section 14(b)(ii)',
      {
        onRetrieval: () => events.push('retrieval'),
        onCitation: (c) => events.push(`citation:${c.page}`),
        onToken: (d) => {
          text += d;
        },
        onDone: (d) => events.push(`done:${d.citationCount}`),
        onError: (e) => {
          throw e;
        },
      },
      new AbortController().signal,
      0,
    );

    fetchSpy.mockRestore();
    expect(events).toEqual(['retrieval', 'citation:42', 'done:1']);
    expect(text).toBe('Coverage applies [1]');
  });
});
