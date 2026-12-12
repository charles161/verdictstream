/// <reference lib="webworker" />

import type { SearchIndexItem } from '../lib/types';

interface InitMsg {
  type: 'init';
  apiBase: string;
}

interface QueryMsg {
  type: 'query';
  requestId: number;
  q: string;
  limit?: number;
}

type SearchWorkerMsg = InitMsg | QueryMsg;

interface IndexedRecord {
  item: SearchIndexItem;
  codeLower: string;
  headLower: string;
  textLower: string;
}

let records: IndexedRecord[] = [];
let inverted = new Map<string, number[]>();
let ready = false;

self.onmessage = async (event: MessageEvent<SearchWorkerMsg>) => {
  const msg = event.data;

  if (msg.type === 'init') {
    const t0 = performance.now();
    try {
      const resp = await fetch(`${msg.apiBase}/api/corpus/search-index`);
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
      const items = (await resp.json()) as SearchIndexItem[];

      const nextRecords: IndexedRecord[] = new Array(items.length);
      const nextInv = new Map<string, number[]>();

      for (let i = 0; i < items.length; i++) {
        const item = items[i];
        const codeLower = item.clauseCode.toLowerCase();
        const headLower = item.heading.toLowerCase();
        const textLower = `${codeLower} ${headLower} ${item.section.toLowerCase()} ${item.snippet.toLowerCase()}`;
        nextRecords[i] = { item, codeLower, headLower, textLower };

        const seen = new Set<string>();
        for (const tok of tokenize(textLower)) {
          if (seen.has(tok)) continue;
          seen.add(tok);
          let list = nextInv.get(tok);
          if (!list) {
            list = [];
            nextInv.set(tok, list);
          }
          list.push(i);
        }
      }

      records = nextRecords;
      inverted = nextInv;
      ready = true;

      self.postMessage({
        type: 'ready',
        count: records.length,
        buildMs: Math.round((performance.now() - t0) * 100) / 100,
      });
    } catch (err) {
      self.postMessage({
        type: 'error',
        message: err instanceof Error ? err.message : String(err),
      });
    }
    return;
  }

  if (msg.type === 'query') {
    const t0 = performance.now();
    const q = msg.q.trim().toLowerCase();
    const limit = msg.limit ?? 12;

    if (!ready || !q) {
      self.postMessage({
        type: 'results',
        requestId: msg.requestId,
        q: msg.q,
        elapsedMs: 0,
        totalMatches: 0,
        hits: [],
      });
      return;
    }

    const tokens = tokenize(q);
    const scores = new Map<number, number>();

    // Prefix + exact inverted lookup across 500 pages in <5ms
    for (const tok of tokens) {
      const exact = inverted.get(tok);
      if (exact) {
        const idf = Math.log(1 + records.length / (exact.length + 1));
        for (let i = 0; i < exact.length; i++) {
          const idx = exact[i];
          scores.set(idx, (scores.get(idx) ?? 0) + 3.0 * idf);
        }
      } else if (tok.length >= 3) {
        // Prefix scan on vocabulary for instant as-you-type matches
        for (const [term, list] of inverted.entries()) {
          if (term.startsWith(tok)) {
            const idf = Math.log(1 + records.length / (list.length + 1));
            for (let i = 0; i < list.length; i++) {
              const idx = list[i];
              scores.set(idx, (scores.get(idx) ?? 0) + 1.5 * idf);
            }
          }
        }
      }
    }

    // Substring match for exact statutory codes like "14(b)(ii)" or "p. 42"
    if (scores.size < 40 || q.includes('(') || q.includes('#') || q.includes('.')) {
      for (let i = 0; i < records.length; i++) {
        const rec = records[i];
        if (rec.codeLower.includes(q)) {
          scores.set(i, (scores.get(i) ?? 0) + 25);
        } else if (rec.headLower.includes(q)) {
          scores.set(i, (scores.get(i) ?? 0) + 12);
        } else if (rec.textLower.includes(q)) {
          scores.set(i, (scores.get(i) ?? 0) + 6);
        }
      }
    }

    const ranked = Array.from(scores.entries());
    for (let i = 0; i < ranked.length; i++) {
      const idx = ranked[i][0];
      const rec = records[idx];
      if (rec.codeLower.includes(q)) ranked[i][1] += 18;
      if (rec.item.riskLevel === 'critical') ranked[i][1] += 2.5;
    }

    ranked.sort((a, b) => b[1] - a[1] || records[a[0]].item.page - records[b[0]].item.page);
    const hits = ranked.slice(0, limit).map(([idx]) => records[idx].item);
    const elapsedMs = Math.round((performance.now() - t0) * 100) / 100;

    self.postMessage({
      type: 'results',
      requestId: msg.requestId,
      q: msg.q,
      elapsedMs,
      totalMatches: ranked.length,
      hits,
    });
  }
};

function tokenize(text: string): string[] {
  const raw = text.split(/[^a-z0-9]+/);
  const out: string[] = [];
  for (let i = 0; i < raw.length; i++) {
    if (raw[i].length >= 2) out.push(raw[i]);
  }
  return out;
}
