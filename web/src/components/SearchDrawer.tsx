import React from 'react';
import type { SearchIndexItem } from '../lib/types';

interface SearchDrawerProps {
  query: string;
  results: SearchIndexItem[];
  totalMatches: number;
  elapsedMs: number;
  indexCount: number;
  onSelect: (item: SearchIndexItem) => void;
  onClose: () => void;
}

export const SearchDrawer = React.memo(function SearchDrawer({
  query,
  results,
  totalMatches,
  elapsedMs,
  indexCount,
  onSelect,
  onClose,
}: SearchDrawerProps) {
  if (!query.trim()) return null;

  return (
    <div className="vs-search-popover" role="region" aria-label="500-page Worker search results">
      <div className="vs-search-pop-header">
        <span>
          <strong>{totalMatches}</strong> matches across {indexCount.toLocaleString()} clauses in{' '}
          <code>{elapsedMs.toFixed(2)}ms</code> (Web Worker)
        </span>
        <button type="button" className="vs-btn vs-btn-xs vs-btn-ghost" onClick={onClose}>
          Esc
        </button>
      </div>

      {results.length === 0 ? (
        <div className="vs-search-empty">No matching clauses in the 500-page packet.</div>
      ) : (
        <ul className="vs-search-results">
          {results.map((item) => (
            <li key={item.id}>
              <button
                type="button"
                className="vs-search-hit"
                onClick={() => onSelect(item)}
              >
                <div className="vs-search-hit-top">
                  <span className="vs-cit-code">{item.clauseCode}</span>
                  <span className="vs-cit-page-pill">
                    {item.exhibitCode} · p. {item.page}
                  </span>
                </div>
                <div className="vs-search-hit-head">{item.heading}</div>
                <div className="vs-search-hit-snip">{item.snippet}</div>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
});
