import type { CitationEvent, DoneEvent, RetrievalEvent } from './types';

export interface StreamCallbacks {
  onRetrieval: (ev: RetrievalEvent) => void;
  onCitation: (ev: CitationEvent, receivedAtMs: number) => void;
  onToken: (delta: string, seq: number, receivedAtMs: number) => void;
  onDone: (ev: DoneEvent) => void;
  onError: (err: Error) => void;
}

/**
 * Incremental fetch-based SSE reader with AbortController cancellation and zero frame blocking.
 */
export async function streamAnalysisSSE(
  query: string,
  callbacks: StreamCallbacks,
  signal: AbortSignal,
  cadenceMs = 14,
): Promise<void> {
  const params = new URLSearchParams({
    q: query,
    cadence_ms: String(cadenceMs),
  });
  const resp = await fetch(`/api/analyze/stream?${params.toString()}`, {
    headers: { Accept: 'text/event-stream' },
    signal,
  });

  if (!resp.ok || !resp.body) {
    throw new Error(`SSE stream failed with HTTP ${resp.status}`);
  }

  const reader = resp.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let currentEvent = 'message';
  let dataLines: string[] = [];

  const dispatch = () => {
    if (dataLines.length === 0) return;
    const raw = dataLines.join('\n');
    dataLines = [];
    const evType = currentEvent;
    currentEvent = 'message';
    const now = performance.now();

    try {
      const parsed = JSON.parse(raw) as unknown;
      if (evType === 'retrieval') {
        callbacks.onRetrieval(parsed as RetrievalEvent);
      } else if (evType === 'citation') {
        callbacks.onCitation(parsed as CitationEvent, now);
      } else if (evType === 'token') {
        const tok = parsed as { seq: number; delta: string };
        callbacks.onToken(tok.delta, tok.seq, now);
      } else if (evType === 'done') {
        callbacks.onDone(parsed as DoneEvent);
      }
    } catch {
      // Ignore malformed heartbeat frames
    }
  };

  try {
    while (true) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });

      let nlIdx = buffer.indexOf('\n');
      while (nlIdx !== -1) {
        const line = buffer.slice(0, nlIdx).replace(/\r$/, '');
        buffer = buffer.slice(nlIdx + 1);

        if (line === '') {
          dispatch();
        } else if (line.startsWith('event:')) {
          currentEvent = line.slice(6).trim();
        } else if (line.startsWith('data:')) {
          dataLines.push(line.slice(5).trimStart());
        }
        nlIdx = buffer.indexOf('\n');
      }
    }
    if (dataLines.length > 0) dispatch();
  } catch (err) {
    if (signal.aborted) return;
    callbacks.onError(err instanceof Error ? err : new Error(String(err)));
  } finally {
    reader.releaseLock();
  }
}
