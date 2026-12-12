#!/usr/bin/env python3
"""Generate and verify the 500-page VerdictStream legal/insurance PDF corpus."""

from __future__ import annotations

import argparse
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path


def main() -> int:
    parser = argparse.ArgumentParser(description="Generate and verify the VerdictStream 500-page PDF corpus.")
    parser.add_argument("--pages", type=int, default=500, help="Number of pages to generate (default: 500)")
    parser.add_argument("--out", type=str, default="corpus", help="Output directory relative to repo root")
    args = parser.parse_args()

    repo_root = Path(__file__).resolve().parent.parent
    out_dir = (repo_root / args.out).resolve()
    server_dir = repo_root / "server"

    go_bin = shutil.which("go") or "/usr/local/go/bin/go"
    if not os.path.exists(go_bin):
        print(f"ERROR: Go binary not found at {go_bin}", file=sys.stderr)
        return 1

    cmd = [go_bin, "run", "./cmd/gen-corpus", "-out", str(out_dir), "-pages", str(args.pages)]
    subprocess.run(cmd, cwd=server_dir, check=True)

    pdf_path = out_dir / f"case_{args.pages}p.pdf"
    manifest_path = out_dir / "manifest.json"
    clauses_path = out_dir / "clauses.json"

    # Verify generated PDF structure using PyMuPDF (fitz) if available
    try:
        import fitz  # type: ignore

        doc = fitz.open(str(pdf_path))
        assert len(doc) == args.pages, f"Expected {args.pages} PDF pages, got {len(doc)}"
        p1_text = doc[0].get_text()
        p42_text = doc[41].get_text() if args.pages >= 42 else ""
        p25_rect = doc[24].rect if args.pages >= 25 else doc[0].rect
        p1_rect = doc[0].rect
        doc.close()

        assert "Apex Logistics" in p1_text or "POL-2026-88412" in p1_text, "Page 1 missing policy header"
        if args.pages >= 42:
            assert "Section 14(b)(ii)" in p42_text, "Page 42 missing Section 14(b)(ii) anchor"
        if args.pages >= 25:
            assert p25_rect.width > p25_rect.height, "Page 25 should be landscape"
            assert p1_rect.height > p1_rect.width, "Page 1 should be portrait"
        print(
            f"Verified PDF via PyMuPDF: {args.pages} pages, "
            f"p1={int(p1_rect.width)}x{int(p1_rect.height)}pt portrait, "
            f"p25={int(p25_rect.width)}x{int(p25_rect.height)}pt landscape."
        )
    except ImportError:
        print("PyMuPDF not installed; skipping Python PDF parse verification.")

    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    clauses = json.loads(clauses_path.read_text(encoding="utf-8"))
    assert manifest["totalPages"] == args.pages
    assert len(manifest["pages"]) == args.pages
    assert len(clauses) == manifest["totalClauses"]
    print(f"Verified manifest ({len(manifest['pages'])} pages) and clauses ({len(clauses)} indexed clauses).")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
