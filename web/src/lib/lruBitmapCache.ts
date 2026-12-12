export interface ClosableBitmap {
  readonly width: number;
  readonly height: number;
  close(): void;
}

export interface CachedTile<T extends ClosableBitmap = ImageBitmap> {
  key: string;
  page: number;
  bitmap: T;
  bytes: number;
  renderMs: number;
}

export interface LruCacheStats {
  entries: number;
  maxEntries: number;
  bytes: number;
  maxBytes: number;
  hits: number;
  misses: number;
  evictions: number;
}

/**
 * Bounded LRU cache for Worker-rendered ImageBitmap tiles.
 * Explicitly invokes bitmap.close() on eviction so GPU texture memory stays bounded
 * across rapid 500-page scrolling.
 */
export class LruBitmapCache<T extends ClosableBitmap = ImageBitmap> {
  private readonly map = new Map<string, CachedTile<T>>();
  private readonly maxEntries: number;
  private readonly maxBytes: number;
  private currentBytes = 0;
  private hits = 0;
  private misses = 0;
  private evictions = 0;

  constructor(maxEntries = 24, maxBytes = 40 * 1024 * 1024) {
    this.maxEntries = Math.max(2, maxEntries);
    this.maxBytes = Math.max(4 * 1024 * 1024, maxBytes);
  }

  get(key: string): CachedTile<T> | undefined {
    const entry = this.map.get(key);
    if (!entry) {
      this.misses++;
      return undefined;
    }
    // Promote to most-recently-used tail
    this.map.delete(key);
    this.map.set(key, entry);
    this.hits++;
    return entry;
  }

  has(key: string): boolean {
    return this.map.has(key);
  }

  set(key: string, page: number, bitmap: T, renderMs: number): void {
    const existing = this.map.get(key);
    if (existing) {
      this.currentBytes -= existing.bytes;
      if (existing.bitmap !== bitmap) {
        existing.bitmap.close();
      }
      this.map.delete(key);
    }

    const bytes = Math.max(1, bitmap.width * bitmap.height * 4);
    const tile: CachedTile<T> = { key, page, bitmap, bytes, renderMs };
    this.map.set(key, tile);
    this.currentBytes += bytes;

    while (
      this.map.size > this.maxEntries ||
      (this.currentBytes > this.maxBytes && this.map.size > 1)
    ) {
      const oldestKey = this.map.keys().next().value;
      if (oldestKey === undefined) break;
      const evicted = this.map.get(oldestKey);
      this.map.delete(oldestKey);
      if (evicted) {
        this.currentBytes -= evicted.bytes;
        evicted.bitmap.close();
        this.evictions++;
      }
    }
  }

  clear(): void {
    for (const entry of this.map.values()) {
      entry.bitmap.close();
    }
    this.map.clear();
    this.currentBytes = 0;
  }

  stats(): LruCacheStats {
    return {
      entries: this.map.size,
      maxEntries: this.maxEntries,
      bytes: this.currentBytes,
      maxBytes: this.maxBytes,
      hits: this.hits,
      misses: this.misses,
      evictions: this.evictions,
    };
  }
}
