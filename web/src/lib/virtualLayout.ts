import type { BBox, PageManifestEntry } from './types';

export interface PageSlot {
  page: number;
  docId: string;
  section: string;
  orientation: 'portrait' | 'landscape';
  top: number;
  width: number;
  height: number;
}

export interface VirtualLayout {
  slots: PageSlot[];
  totalHeight: number;
  gap: number;
  paddingTop: number;
  paddingBottom: number;
}

/**
 * Computes exact pixel geometry for all 500 mixed portrait/landscape pages
 * solely from the lightweight page-dimension manifest. Because every page height
 * is reserved up front, cumulative layout shift (CLS) stays strictly 0.000.
 */
export function buildVirtualLayout(
  pages: PageManifestEntry[],
  stageWidth: number,
  gap = 20,
  paddingTop = 18,
  paddingBottom = 36,
): VirtualLayout {
  const usableWidth = Math.max(260, Math.min(760, stageWidth - 28));
  const slots: PageSlot[] = new Array(pages.length);
  let cursorY = paddingTop;

  for (let i = 0; i < pages.length; i++) {
    const p = pages[i];
    // Landscape exhibit schedules get slightly wider horizontal fit inside the viewport
    const targetW =
      p.o === 'landscape'
        ? Math.max(260, Math.min(820, stageWidth - 24))
        : usableWidth;
    const width = Math.round(targetW);
    const height = Math.round((width * p.h) / p.w);

    slots[i] = {
      page: p.p,
      docId: p.d,
      section: p.s,
      orientation: p.o,
      top: cursorY,
      width,
      height,
    };
    cursorY += height + gap;
  }

  const totalHeight = Math.max(
    paddingTop + paddingBottom,
    cursorY - (pages.length > 0 ? gap : 0) + paddingBottom,
  );

  return { slots, totalHeight, gap, paddingTop, paddingBottom };
}

/**
 * O(log N) binary-search visible range over variable-height page slots.
 */
export function findVisibleRange(
  slots: PageSlot[],
  scrollTop: number,
  viewportHeight: number,
  overscan = 1,
): { startIndex: number; endIndex: number; activePage: number } {
  const n = slots.length;
  if (n === 0) {
    return { startIndex: 0, endIndex: -1, activePage: 1 };
  }

  const viewBottom = scrollTop + Math.max(100, viewportHeight);
  const viewMid = scrollTop + Math.max(100, viewportHeight) * 0.35;

  // Binary search first slot whose bottom >= scrollTop
  let lo = 0;
  let hi = n - 1;
  let first = n - 1;
  while (lo <= hi) {
    const mid = (lo + hi) >>> 1;
    const s = slots[mid];
    if (s.top + s.height >= scrollTop) {
      first = mid;
      hi = mid - 1;
    } else {
      lo = mid + 1;
    }
  }

  let last = first;
  while (last + 1 < n && slots[last + 1].top <= viewBottom) {
    last++;
  }

  // Determine active page nearest viewport upper-third focal line
  let activeIdx = first;
  for (let i = first; i <= last; i++) {
    const s = slots[i];
    if (s.top <= viewMid && s.top + s.height >= viewMid) {
      activeIdx = i;
      break;
    }
  }

  return {
    startIndex: Math.max(0, first - overscan),
    endIndex: Math.min(n - 1, last + overscan),
    activePage: slots[activeIdx].page,
  };
}

/**
 * Computes exact scrollTop that brings (page, bbox) cleanly into the upper-third of the viewport.
 */
export function computeScrollTopForTarget(
  slots: PageSlot[],
  page: number,
  bbox?: BBox,
  viewportHeight = 700,
): number {
  const idx = Math.max(0, Math.min(slots.length - 1, page - 1));
  const slot = slots[idx];
  if (!slot) return 0;

  if (!bbox) {
    return Math.max(0, Math.round(slot.top - 14));
  }
  // If the target bounding box sits in the upper half of the page, align cleanly to the page top
  // so both the Bates/Exhibit header and the highlighted clause stay completely inside the frame.
  if (bbox[3] * slot.height + 24 < viewportHeight) {
    return Math.max(0, Math.round(slot.top - 12));
  }
  const boxCenterY = slot.top + ((bbox[1] + bbox[3]) * 0.5) * slot.height;
  return Math.max(0, Math.round(boxCenterY - viewportHeight * 0.44));
}
