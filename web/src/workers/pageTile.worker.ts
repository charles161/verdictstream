/// <reference lib="webworker" />

import type { PageSpec } from '../lib/types';

interface RenderRequest {
  type: 'render';
  requestId: number;
  page: number;
  width: number;
  height: number;
  dpr: number;
  apiBase: string;
}

interface CancelRequest {
  type: 'cancel';
  page: number;
}

type WorkerInMessage = RenderRequest | CancelRequest;

const pageDataCache = new Map<number, PageSpec>();
const inFlightAborts = new Map<number, AbortController>();

self.onmessage = async (event: MessageEvent<WorkerInMessage>) => {
  const msg = event.data;

  if (msg.type === 'cancel') {
    const ac = inFlightAborts.get(msg.page);
    if (ac) {
      ac.abort();
      inFlightAborts.delete(msg.page);
    }
    return;
  }

  if (msg.type === 'render') {
    const startMs = performance.now();
    const prev = inFlightAborts.get(msg.page);
    if (prev) prev.abort();

    const ac = new AbortController();
    inFlightAborts.set(msg.page, ac);

    try {
      let spec = pageDataCache.get(msg.page);
      if (!spec) {
        const resp = await fetch(`${msg.apiBase}/api/pages/${msg.page}`, {
          signal: ac.signal,
        });
        if (!resp.ok) {
          throw new Error(`HTTP ${resp.status} loading page ${msg.page}`);
        }
        spec = (await resp.json()) as PageSpec;
        if (pageDataCache.size > 160) {
          const oldest = pageDataCache.keys().next().value;
          if (oldest !== undefined) pageDataCache.delete(oldest);
        }
        pageDataCache.set(msg.page, spec);
      }

      if (ac.signal.aborted) return;

      const scale = Math.min(2, Math.max(1, msg.dpr));
      const pxW = Math.max(1, Math.round(msg.width * scale));
      const pxH = Math.max(1, Math.round(msg.height * scale));
      const canvas = new OffscreenCanvas(pxW, pxH);
      const ctx = canvas.getContext('2d', { alpha: false });
      if (!ctx) {
        throw new Error('OffscreenCanvas 2D context unavailable');
      }

      ctx.scale(scale, scale);
      paintArchivalPage(ctx, spec, msg.width, msg.height);

      const bitmap = canvas.transferToImageBitmap();
      const renderMs = Math.round((performance.now() - startMs) * 100) / 100;
      inFlightAborts.delete(msg.page);

      self.postMessage(
        {
          type: 'rendered',
          requestId: msg.requestId,
          page: msg.page,
          width: msg.width,
          height: msg.height,
          renderMs,
          bitmap,
        },
        [bitmap],
      );
    } catch (err) {
      inFlightAborts.delete(msg.page);
      if (err instanceof DOMException && err.name === 'AbortError') {
        return;
      }
      self.postMessage({
        type: 'error',
        requestId: msg.requestId,
        page: msg.page,
        message: err instanceof Error ? err.message : String(err),
      });
    }
  }
};

function paintArchivalPage(
  ctx: OffscreenCanvasRenderingContext2D,
  spec: PageSpec,
  w: number,
  h: number,
): void {
  const isLandscape = spec.orientation === 'landscape';

  // Crisp archival paper sheet
  ctx.fillStyle = '#FFFEFA';
  ctx.fillRect(0, 0, w, h);

  // Top header ribbon
  ctx.fillStyle = '#F4EFE6';
  ctx.fillRect(0, 0, w, h * 0.068);

  ctx.strokeStyle = '#DDD5C8';
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(w * 0.055, h * 0.068);
  ctx.lineTo(w * 0.945, h * 0.068);
  ctx.moveTo(w * 0.055, h * 0.928);
  ctx.lineTo(w * 0.945, h * 0.928);
  ctx.stroke();

  // Pleading margin rule & line numbers on portrait sheets
  if (!isLandscape) {
    ctx.strokeStyle = '#E8DFD1';
    ctx.lineWidth = 0.9;
    ctx.beginPath();
    ctx.moveTo(w * 0.072, h * 0.085);
    ctx.lineTo(w * 0.072, h * 0.915);
    ctx.moveTo(w * 0.077, h * 0.085);
    ctx.lineTo(w * 0.077, h * 0.915);
    ctx.stroke();

    ctx.fillStyle = '#ACA395';
    ctx.font = `${Math.max(7.5, w * 0.013)}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    ctx.textAlign = 'right';
    for (let ln = 1; ln <= 28; ln++) {
      const ly = h * (0.145 + (ln - 1) * 0.0268);
      if (ly > h * 0.905) break;
      ctx.fillText(String(ln).padStart(2, '0'), w * 0.062, ly);
    }
    ctx.textAlign = 'left';
  }

  // Running header metadata
  const headerSize = Math.max(7.5, Math.round(w * 0.0145));
  ctx.fillStyle = '#4B453C';
  ctx.font = `600 ${headerSize}px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`;
  ctx.fillText(truncateText(ctx, spec.header, w * 0.68), w * 0.06, h * 0.043);

  ctx.fillStyle = '#7A422B';
  ctx.font = `600 ${headerSize}px ui-monospace, SFMono-Regular, Menlo, monospace`;
  ctx.textAlign = 'right';
  ctx.fillText(spec.batesNumber, w * 0.945, h * 0.043);
  ctx.textAlign = 'left';

  // Exhibit tag & section heading
  const sectionY = h * 0.105;
  const secFont = Math.max(10.5, Math.round(w * 0.0215));
  ctx.fillStyle = '#191714';
  ctx.font = `700 ${secFont}px Georgia, "Iowan Old Style", "Times New Roman", serif`;
  ctx.fillText(truncateText(ctx, spec.section, w * 0.72), w * 0.095, sectionY);

  // Subtle exhibit subtitle
  ctx.fillStyle = '#6D655A';
  ctx.font = `500 ${Math.max(7.5, Math.round(w * 0.0135))}px -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif`;
  const subText = `${spec.exhibitCode.toUpperCase()}  |  ${spec.docTitle}  |  ${isLandscape ? 'LANDSCAPE SCHEDULE' : 'RECORD SHEET'}`;
  ctx.fillText(
    truncateText(ctx, subText, w * 0.84),
    w * 0.095,
    sectionY + Math.max(11, h * 0.019),
  );

  // Optional archival evidence stamp
  if (spec.watermark && w >= 460) {
    ctx.save();
    ctx.translate(w * 0.855, h * 0.102);
    ctx.rotate(-0.06);
    ctx.strokeStyle = 'rgba(180, 62, 42, 0.45)';
    ctx.lineWidth = 1.2;
    ctx.strokeRect(-42, -10, 84, 19);
    ctx.fillStyle = 'rgba(180, 62, 42, 0.78)';
    ctx.font = '700 8px ui-monospace, SFMono-Regular, Menlo, monospace';
    ctx.textAlign = 'center';
    ctx.fillText(spec.watermark, 0, 2.5);
    ctx.restore();
  }

  // Landscape exhibit table (every 25th page)
  if (spec.tableRows && spec.tableRows.length > 0) {
    paintLandscapeTable(ctx, spec, w, h);
  }

  // Render every clause strictly inside its normalized BBox [x0, y0, x1, y1]
  for (const cl of spec.clauses) {
    const x = cl.bbox[0] * w;
    const y = cl.bbox[1] * h;
    const bw = (cl.bbox[2] - cl.bbox[0]) * w;
    const bh = (cl.bbox[3] - cl.bbox[1]) * h;

    // Archival clause frame
    ctx.fillStyle = cl.riskLevel === 'critical' ? '#FDF8F2' : '#FFFFFF';
    ctx.fillRect(x, y, bw, bh);

    ctx.strokeStyle = cl.riskLevel === 'critical' ? '#D9B99F' : '#E7E0D3';
    ctx.lineWidth = cl.riskLevel === 'critical' ? 1.15 : 0.85;
    ctx.strokeRect(x, y, bw, bh);

    // Left accent rule for critical/material clauses
    if (cl.riskLevel !== 'info') {
      ctx.fillStyle = cl.riskLevel === 'critical' ? '#B43E2A' : '#8C6D3F';
      ctx.fillRect(x, y, 2.5, bh);
    }

    const padX = Math.max(8, bw * 0.02);
    const codeFont = Math.max(8, Math.round(w * 0.014));
    const headFont = Math.max(9.5, Math.round(w * 0.0168));
    const bodyFont = Math.max(8.8, Math.round(w * 0.015));

    // Clause code + risk badge
    ctx.fillStyle = '#9E3725';
    ctx.font = `700 ${codeFont}px ui-monospace, SFMono-Regular, Menlo, monospace`;
    ctx.fillText(cl.clauseCode, x + padX, y + Math.max(13, bh * 0.13));

    if (cl.riskLevel === 'critical') {
      ctx.fillStyle = '#9E3725';
      ctx.textAlign = 'right';
      ctx.fillText('CRITICAL EVIDENCE', x + bw - padX, y + Math.max(13, bh * 0.13));
      ctx.textAlign = 'left';
    }

    // Heading
    ctx.fillStyle = '#181613';
    ctx.font = `700 ${headFont}px Georgia, "Iowan Old Style", "Times New Roman", serif`;
    ctx.fillText(
      truncateText(ctx, cl.heading, bw - padX * 2),
      x + padX,
      y + Math.max(27, bh * 0.27),
    );

    // Wrapped clause body text
    ctx.fillStyle = '#2B2722';
    ctx.font = `400 ${bodyFont}px Georgia, "Iowan Old Style", "Times New Roman", serif`;
    const lineHeight = Math.max(12.2, bh * 0.115);
    const wrapped = wrapCanvasText(ctx, cl.body, bw - padX * 2, 5);
    let ly = y + Math.max(41, bh * 0.42);
    for (const ln of wrapped) {
      if (ly > y + bh - 6) break;
      ctx.fillText(ln, x + padX, ly);
      ly += lineHeight;
    }
  }

  // Footer (clipped cleanly for narrow mobile widths)
  ctx.fillStyle = '#6B6358';
  ctx.font = `500 ${Math.max(7.5, Math.round(w * 0.0132))}px ui-monospace, SFMono-Regular, Menlo, monospace`;
  ctx.fillText(truncateText(ctx, spec.footer, w * 0.76), w * 0.06, h * 0.962);
}

function paintLandscapeTable(
  ctx: OffscreenCanvasRenderingContext2D,
  spec: PageSpec,
  w: number,
  h: number,
): void {
  const rows = spec.tableRows ?? [];
  const x = w * 0.07;
  const tw = w * 0.86;
  const topY = h * 0.165;
  const rowH = Math.min(34, (h * 0.34) / (rows.length + 1));

  // Header row
  ctx.fillStyle = '#EFE9DD';
  ctx.fillRect(x, topY, tw, rowH);
  ctx.strokeStyle = '#CFC5B4';
  ctx.lineWidth = 1;
  ctx.strokeRect(x, topY, tw, rowH * (rows.length + 1));

  const cols = [0.015, 0.16, 0.56, 0.69, 0.81, 0.905];
  const headers = ['PERIOD', 'SCHEDULE CATEGORY', 'CLAIMED', 'AUDITED', 'VARIANCE', 'STATUS'];
  ctx.fillStyle = '#332E27';
  ctx.font = `700 ${Math.max(8, Math.round(w * 0.012))}px ui-monospace, SFMono-Regular, Menlo, monospace`;
  headers.forEach((lbl, idx) => {
    ctx.fillText(lbl, x + tw * cols[idx], topY + rowH * 0.62);
  });

  ctx.font = `500 ${Math.max(8.5, Math.round(w * 0.0125))}px ui-monospace, SFMono-Regular, Menlo, monospace`;
  rows.forEach((row, rIdx) => {
    const ry = topY + (rIdx + 1) * rowH;
    if (rIdx % 2 === 1) {
      ctx.fillStyle = '#FAF7F1';
      ctx.fillRect(x + 0.5, ry, tw - 1, rowH);
    }
    ctx.strokeStyle = '#E5DDD0';
    ctx.beginPath();
    ctx.moveTo(x, ry);
    ctx.lineTo(x + tw, ry);
    ctx.stroke();

    ctx.fillStyle = '#1E1B18';
    ctx.fillText(row.period, x + tw * cols[0], ry + rowH * 0.64);
    ctx.fillText(truncateText(ctx, row.category, tw * 0.38), x + tw * cols[1], ry + rowH * 0.64);
    ctx.fillText(row.claimedUsd, x + tw * cols[2], ry + rowH * 0.64);
    ctx.fillText(row.auditedUsd, x + tw * cols[3], ry + rowH * 0.64);
    ctx.fillStyle = row.varianceUsd.startsWith('-') ? '#A53422' : '#1E5B45';
    ctx.fillText(row.varianceUsd, x + tw * cols[4], ry + rowH * 0.64);
    ctx.fillStyle = row.status.includes('Disputed') ? '#A53422' : '#1E5B45';
    ctx.fillText(row.status, x + tw * cols[5], ry + rowH * 0.64);
  });
}

function truncateText(ctx: OffscreenCanvasRenderingContext2D, text: string, maxWidth: number): string {
  if (ctx.measureText(text).width <= maxWidth) return text;
  let end = text.length;
  while (end > 4 && ctx.measureText(text.slice(0, end) + '...').width > maxWidth) {
    end -= 2;
  }
  return text.slice(0, end) + '...';
}

function wrapCanvasText(
  ctx: OffscreenCanvasRenderingContext2D,
  text: string,
  maxWidth: number,
  maxLines: number,
): string[] {
  const words = text.split(/\s+/);
  const lines: string[] = [];
  let current = '';

  for (const word of words) {
    const candidate = current ? `${current} ${word}` : word;
    if (ctx.measureText(candidate).width <= maxWidth) {
      current = candidate;
    } else {
      if (current) lines.push(current);
      if (lines.length >= maxLines - 1) {
        current = truncateText(ctx, `${word} ...`, maxWidth);
        break;
      }
      current = word;
    }
  }
  if (current && lines.length < maxLines) {
    lines.push(current);
  }
  return lines;
}
