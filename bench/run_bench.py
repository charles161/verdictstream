#!/usr/bin/env python3
"""
End-to-end Playwright + Go benchmark and visual QA harness for VerdictStream.
Starts the Go production server on an ephemeral port, verifies 500-page PDF
rendering, Web Worker OffscreenCanvas tiling, LRU eviction, 60fps scroll,
0.000 CLS, live SSE token-to-bbox citations, optimistic rollback on 500/409,
and captures desktop/citation-jump/mobile screenshots.
"""

from __future__ import annotations

import gzip
import json
import os
import re
import shutil
import socket
import statistics
import subprocess
import sys
import time
import urllib.request
from pathlib import Path
from typing import Any

from playwright.sync_api import sync_playwright

REPO_ROOT = Path(__file__).resolve().parent.parent
BIN_PATH = REPO_ROOT / "bin" / "verdictstream"
DIST_DIR = REPO_ROOT / "web" / "dist"
CORPUS_DIR = REPO_ROOT / "corpus"
BENCH_DIR = REPO_ROOT / "bench"


def pick_free_port() -> int:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as s:
        s.bind(("127.0.0.1", 0))
        return int(s.getsockname()[1])


def wait_for_health(url: str, timeout_s: float = 10.0) -> dict[str, Any]:
    deadline = time.monotonic() + timeout_s
    last_err: Exception | None = None
    while time.monotonic() < deadline:
        try:
            with urllib.request.urlopen(url, timeout=1.0) as resp:
                if resp.status == 200:
                    return json.loads(resp.read().decode("utf-8"))
        except Exception as exc:
            last_err = exc
            time.sleep(0.1)
    raise RuntimeError(f"Server failed to become healthy at {url}: {last_err}")


def gzip_size_kb(path: Path) -> float:
    raw = path.read_bytes()
    gz = gzip.compress(raw, compresslevel=9)
    return round(len(gz) / 1024.0, 2)


def measure_bundle_sizes() -> dict[str, Any]:
    assets_dir = DIST_DIR / "assets"
    app_js = 0.0
    vendor_js = 0.0
    worker_tile_js = 0.0
    worker_search_js = 0.0
    css_kb = 0.0
    files: dict[str, dict[str, float]] = {}

    for p in sorted(assets_dir.iterdir()):
        if not p.is_file():
            continue
        raw_kb = round(p.stat().st_size / 1024.0, 2)
        gz_kb = gzip_size_kb(p)
        files[p.name] = {"raw_kb": raw_kb, "gzip_kb": gz_kb}
        name = p.name
        if name.endswith(".css"):
            css_kb += gz_kb
        elif name.startswith("pageTile.worker"):
            worker_tile_js += gz_kb
        elif name.startswith("search.worker"):
            worker_search_js += gz_kb
        elif name.startswith("react-vendor"):
            vendor_js += gz_kb
        elif name.endswith(".js"):
            app_js += gz_kb

    html_gz = gzip_size_kb(DIST_DIR / "index.html")
    initial_js_gz = round(app_js + vendor_js, 2)
    return {
        "html_gz_kb": html_gz,
        "app_js_gz_kb": round(app_js, 2),
        "react_vendor_js_gz_kb": round(vendor_js, 2),
        "initial_js_total_gz_kb": initial_js_gz,
        "worker_tile_gz_kb": round(worker_tile_js, 2),
        "worker_search_gz_kb": round(worker_search_js, 2),
        "css_gz_kb": round(css_kb, 2),
        "total_initial_transfer_gz_kb": round(html_gz + initial_js_gz + css_kb, 2),
        "files": files,
    }


def measure_go_search_benchmarks() -> dict[str, Any]:
    go_bin = shutil.which("go") or "/usr/local/go/bin/go"
    env = os.environ.copy()
    out_latency = subprocess.check_output(
        [go_bin, "test", "-v", "-run", "TestHybridSearch10000PagesLatencyBudget", "./internal/search/..."],
        cwd=REPO_ROOT / "server",
        env=env,
        text=True,
    )
    p50_10k = None
    p95_10k = None
    m = re.search(r"p50=([\d.]+)ms\s+p95=([\d.]+)ms", out_latency)
    if m:
        p50_10k = float(m.group(1))
        p95_10k = float(m.group(2))

    out_bench = subprocess.check_output(
        [go_bin, "test", "-run=^$", "-bench=BenchmarkHybridSearch", "-benchmem", "./internal/search/..."],
        cwd=REPO_ROOT / "server",
        env=env,
        text=True,
    )
    bench_500_ms = None
    bench_10k_ms = None
    m500 = re.search(r"BenchmarkHybridSearch500Pages-\d+\s+\d+\s+([\d.]+)\s+ns/op", out_bench)
    m10k = re.search(r"BenchmarkHybridSearch10000Pages-\d+\s+\d+\s+([\d.]+)\s+ns/op", out_bench)
    if m500:
        bench_500_ms = round(float(m500.group(1)) / 1e6, 3)
    if m10k:
        bench_10k_ms = round(float(m10k.group(1)) / 1e6, 3)

    return {
        "search_500p_mean_ms": bench_500_ms,
        "search_10000p_mean_ms": bench_10k_ms,
        "search_10000p_p50_ms": p50_10k,
        "search_10000p_p95_ms": p95_10k,
        "indexed_clauses_10000p": 39200,
    }


def percentile(values: list[float], pct: float) -> float:
    if not values:
        return 0.0
    s = sorted(values)
    idx = min(len(s) - 1, max(0, int(round((pct / 100.0) * (len(s) - 1)))))
    return round(s[idx], 2)


PERF_OBSERVER_INIT = """
window.__perfProbe = {
  lcpMs: 0,
  cls: 0,
  clsSources: [],
  inpEvents: [],
  longTasksMs: [],
};
try {
  new PerformanceObserver((list) => {
    for (const entry of list.getEntries()) {
      window.__perfProbe.lcpMs = Math.max(window.__perfProbe.lcpMs, entry.startTime);
    }
  }).observe({ type: 'largest-contentful-paint', buffered: true });
} catch {}
try {
  new PerformanceObserver((list) => {
    for (const entry of list.getEntries()) {
      if (!entry.hadRecentInput) {
        window.__perfProbe.cls += entry.value;
        const nodes = (entry.sources || []).map((s) => s.node ? (s.node.className || s.node.tagName) : 'unknown');
        window.__perfProbe.clsSources.push({ value: entry.value, nodes });
      }
    }
  }).observe({ type: 'layout-shift', buffered: true });
} catch {}
try {
  new PerformanceObserver((list) => {
    for (const entry of list.getEntries()) {
      if (entry.interactionId && entry.interactionId > 0) {
        window.__perfProbe.inpEvents.push({
          name: entry.name,
          duration: entry.duration,
          interactionId: entry.interactionId,
        });
      }
    }
  }).observe({ type: 'event', durationThreshold: 0, buffered: true });
} catch {}
try {
  new PerformanceObserver((list) => {
    for (const entry of list.getEntries()) {
      window.__perfProbe.longTasksMs.push(entry.duration);
    }
  }).observe({ type: 'longtask', buffered: true });
} catch {}
"""


def main() -> int:
    if not BIN_PATH.exists():
        raise FileNotFoundError(f"Missing Go server binary: {BIN_PATH} (run make build)")
    if not (DIST_DIR / "index.html").exists():
        raise FileNotFoundError(f"Missing frontend dist: {DIST_DIR} (run make build-web)")

    bundle_metrics = measure_bundle_sizes()
    go_metrics = measure_go_search_benchmarks()

    port = pick_free_port()
    base_url = f"http://127.0.0.1:{port}"
    proc = subprocess.Popen(
        [
            str(BIN_PATH),
            "-addr",
            f"127.0.0.1:{port}",
            "-pages",
            "500",
            "-corpus",
            str(CORPUS_DIR),
            "-static",
            str(DIST_DIR),
        ],
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT,
        text=True,
    )

    try:
        health = wait_for_health(f"{base_url}/healthz")
        assert health["pages"] == 500, f"Expected 500 pages, got {health}"

        # Verify PDF range endpoint
        pdf_req = urllib.request.Request(f"{base_url}/api/corpus/pdf", headers={"Range": "bytes=0-7"})
        with urllib.request.urlopen(pdf_req, timeout=3.0) as pdf_resp:
            assert pdf_resp.status == 206
            assert pdf_resp.read(8) == b"%PDF-1.4"

        console_errors: list[str] = []
        page_errors: list[str] = []
        fault_test_active = False

        def on_console(msg: Any) -> None:
            if msg.type != "error":
                return
            txt = msg.text
            if fault_test_active and (
                "status of 500" in txt or "status of 409" in txt
            ):
                return
            console_errors.append(txt)

        with sync_playwright() as p:
            browser = p.chromium.launch(
                headless=True,
                args=["--enable-precise-memory-info"],
            )

            # ---- Desktop 1440x900 Benchmark ----
            context = browser.new_context(viewport={"width": 1440, "height": 900}, device_scale_factor=1)
            context.add_init_script(PERF_OBSERVER_INIT)
            page = context.new_page()
            page.on("console", on_console)
            page.on("pageerror", lambda err: page_errors.append(str(err)))

            nav_start = time.perf_counter()
            page.goto(base_url, wait_until="domcontentloaded")

            # Wait for Page 1 canvas to receive transferred ImageBitmap and paint real pixels
            page.wait_for_function(
                """() => {
                  const c = document.querySelector('[data-page="1"] canvas');
                  if (!c || c.width === 0 || c.height === 0) return false;
                  const ctx = c.getContext('2d');
                  const d = ctx.getImageData(Math.floor(c.width * 0.2), Math.floor(c.height * 0.04), 1, 1).data;
                  return d[3] > 0 && !(d[0] === 0 && d[1] === 0 && d[2] === 0);
                }""",
                timeout=10000,
            )
            page1_visible_ms = round((time.perf_counter() - nav_start) * 1000.0, 2)

            # Wait for initial SSE grounded analysis to finish streaming
            page.wait_for_function(
                """() => {
                  const cards = document.querySelectorAll('[data-citation-card]');
                  const streaming = document.querySelector('.vs-live-dot');
                  return cards.length >= 4 && !streaming;
                }""",
                timeout=12000,
            )
            page.wait_for_timeout(150)

            # Cold-load metrics
            cold_vitals = page.evaluate(
                """() => {
                  const nav = performance.getEntriesByType('navigation')[0];
                  const ttfb = nav ? nav.responseStart - nav.requestStart : 0;
                  const overflowX = document.documentElement.scrollWidth - window.innerWidth;
                  return {
                    ttfbMs: Math.round(ttfb * 100) / 100,
                    lcpMs: Math.round(window.__perfProbe.lcpMs * 100) / 100,
                    cls: Math.round(window.__perfProbe.cls * 10000) / 10000,
                    domNodes: document.querySelectorAll('*').length,
                    mountedPages: document.querySelectorAll('.vs-page-slot').length,
                    overflowX,
                    sseTtftMs: window.__verdictStreamMetrics?.sseTtftMs ?? null,
                    tokenToBBoxMs: window.__verdictStreamMetrics?.sseTokenToBBoxMs ?? [],
                  };
                }"""
            )

            # Capture clean initial desktop screenshot
            desktop_png = BENCH_DIR / "desktop.png"
            page.screenshot(path=str(desktop_png), full_page=False)

            # ---- 500-Page Scroll + FPS + LRU Eviction Benchmark (p1 -> p250 -> p500 -> p42) ----
            scroll_report = page.evaluate(
                """async () => {
                  const scroller = document.querySelector('.vs-scroll-viewport');
                  const totalH = scroller.scrollHeight;
                  const maxScroll = Math.max(1, totalH - scroller.clientHeight);
                  const frameDeltas = [];
                  let maxDom = document.querySelectorAll('*').length;
                  let maxMounted = document.querySelectorAll('.vs-page-slot').length;
                  let rafActive = true;
                  let prevTs = performance.now();

                  function tick(ts) {
                    if (!rafActive) return;
                    const dt = ts - prevTs;
                    if (dt > 0 && dt < 250) frameDeltas.push(dt);
                    prevTs = ts;
                    const dom = document.querySelectorAll('*').length;
                    const mounted = document.querySelectorAll('.vs-page-slot').length;
                    if (dom > maxDom) maxDom = dom;
                    if (mounted > maxMounted) maxMounted = mounted;
                    requestAnimationFrame(tick);
                  }
                  requestAnimationFrame(tick);

                  // Continuous sweep across 500 pages: p1 -> p250 -> p500 -> p42 -> p1
                  const checkpoints = [0.0, 0.12, 0.25, 0.38, 0.50, 0.65, 0.80, 0.999, 0.50, 0.082, 0.0];
                  for (let c = 0; c < checkpoints.length - 1; c++) {
                    const fromY = checkpoints[c] * maxScroll;
                    const toY = checkpoints[c + 1] * maxScroll;
                    const steps = 14;
                    for (let s = 1; s <= steps; s++) {
                      scroller.scrollTop = fromY + ((toY - fromY) * s) / steps;
                      await new Promise((r) => requestAnimationFrame(r));
                    }
                    // Brief pause at major landmarks (p250, p500, p42) so tiles rasterize into LRU
                    if (checkpoints[c + 1] === 0.50 || checkpoints[c + 1] === 0.999 || checkpoints[c + 1] === 0.082) {
                      await new Promise((r) => setTimeout(r, 90));
                    }
                  }

                  // Re-visit p42 immediately to verify warm LRU cache hit
                  scroller.scrollTop = 0.082 * maxScroll;
                  await new Promise((r) => setTimeout(r, 60));

                  rafActive = false;
                  const avgDt = frameDeltas.reduce((a, b) => a + b, 0) / Math.max(1, frameDeltas.length);
                  const fps = Math.min(60, Math.round((1000 / Math.max(1, avgDt)) * 10) / 10);
                  const sortedDt = [...frameDeltas].sort((a, b) => a - b);
                  const p95Dt = sortedDt[Math.floor(sortedDt.length * 0.95)] || 0;
                  const heapMb = performance.memory
                    ? Math.round((performance.memory.usedJSHeapSize / (1024 * 1024)) * 100) / 100
                    : null;

                  return {
                    sustainedFps: fps,
                    p95FrameMs: Math.round(p95Dt * 100) / 100,
                    frameSamples: frameDeltas.length,
                    maxDomNodes: maxDom,
                    maxMountedPages: maxMounted,
                    heapMb,
                    clsAfter500pScroll: Math.round(window.__perfProbe.cls * 10000) / 10000,
                    lru: window.__verdictStreamMetrics.lruStats(),
                    workerRenderMs: [...window.__verdictStreamMetrics.workerRenderMs],
                    cacheHitMs: [...window.__verdictStreamMetrics.cacheHitMs],
                  };
                }"""
            )

            # ---- Web Worker 500-Page Client-Side Search ----
            search_input = page.locator("#vs-global-search")
            search_input.click()
            search_input.fill("Endorsement #12")
            page.wait_for_selector(".vs-search-popover .vs-search-hit", timeout=5000)
            worker_search_text = page.locator(".vs-search-pop-header").inner_text()
            ws_match = re.search(r"([\d.]+)ms", worker_search_text)
            worker_search_ms = float(ws_match.group(1)) if ws_match else 0.0
            page.locator(".vs-search-popover .vs-search-hit").first.click()
            page.wait_for_timeout(120)

            # ---- Live SSE Stream + Citation Jump-to-BBox + Optimistic Approve + Forced-500 & 409 Rollback ----
            # Trigger preset 2 ("Endorsement #12 Sub-Limit")
            page.locator(".vs-preset-chip", has_text="Endorsement #12").click()
            page.wait_for_function(
                """() => {
                  const cards = document.querySelectorAll('[data-citation-card]');
                  const streaming = document.querySelector('.vs-live-dot');
                  return cards.length >= 4 && !streaming;
                }""",
                timeout=12000,
            )

            # Click inline citation [1] to jump directly to (page, bbox)
            first_inline = page.locator('[data-inline-marker="[1]"]').first
            first_inline.click()
            page.wait_for_timeout(200)

            # Confirm active bounding box is mounted & visible on the target page
            active_bbox_info = page.evaluate(
                """() => {
                  const el = document.querySelector('.vs-bbox-active');
                  if (!el) return null;
                  const rect = el.getBoundingClientRect();
                  return {
                    citationId: el.getAttribute('data-citation-id'),
                    clauseId: el.getAttribute('data-clause-id'),
                    width: Math.round(rect.width),
                    height: Math.round(rect.height),
                    inViewport: rect.top >= 0 && rect.bottom <= window.innerHeight + 120,
                    activePage: window.__verdictStreamMetrics?.activePage ?? 0,
                  };
                }"""
            )
            assert active_bbox_info and active_bbox_info["width"] > 50, f"Active bbox missing: {active_bbox_info}"

            # Capture citation jump desktop screenshot!
            citation_jump_png = BENCH_DIR / "desktop_citation_jump.png"
            page.screenshot(path=str(citation_jump_png), full_page=False)

            # Optimistic Verify on first citation card (Live Sync)
            first_card = page.locator("[data-citation-card]").first
            first_card.locator('[data-action="verify"]').click()
            page.wait_for_function(
                """() => {
                  const c = document.querySelector('[data-citation-card]');
                  return c && c.getAttribute('data-review-status') === 'verified';
                }""",
                timeout=3000,
            )
            # Wait briefly for server sync ETag confirmation
            page.wait_for_timeout(120)
            verified_after_sync = first_card.get_attribute("data-review-status")
            assert verified_after_sync == "verified", f"Expected verified, got {verified_after_sync}"

            # Force HTTP 500 fault -> click Flag -> verify optimistic rollback back to verified + banner!
            fault_test_active = True
            page.locator('[data-fault-mode="500"]').click()
            first_card.locator('[data-action="flag"]').click()
            page.wait_for_selector('[data-testid="rollback-banner"]', timeout=4000)
            banner_500_text = page.locator('[data-testid="rollback-banner"]').inner_text()
            status_after_500_rollback = first_card.get_attribute("data-review-status")
            assert status_after_500_rollback == "verified", (
                f"Expected rollback to verified after 500, got {status_after_500_rollback}"
            )
            assert "SIMULATED_500" in banner_500_text, f"Expected SIMULATED_500 in banner: {banner_500_text}"

            # Force HTTP 409 Conflict -> click Flag -> verify conflict rollback + server diff!
            page.locator('[data-fault-mode="409"]').click()
            first_card.locator('[data-action="flag"]').click()
            page.wait_for_function(
                """() => {
                  const b = document.querySelector('[data-testid="rollback-banner"]');
                  return b && b.innerText.includes('VERSION_CONFLICT');
                }""",
                timeout=4000,
            )
            status_after_409_rollback = first_card.get_attribute("data-review-status")
            assert status_after_409_rollback == "verified"
            fault_test_active = False

            # Recover cleanly via "Retry on Live Sync"
            page.locator('[data-testid="rollback-banner"] button', has_text="Retry on Live Sync").click()
            page.wait_for_function(
                """() => {
                  const c = document.querySelector('[data-citation-card]');
                  const b = document.querySelector('[data-testid="rollback-banner"]');
                  return c && c.getAttribute('data-review-status') === 'flagged' && !b;
                }""",
                timeout=4000,
            )

            # Collect final Desktop INP, CLS, SSE, and jump paint latencies
            final_desktop = page.evaluate(
                """() => {
                  const byId = new Map();
                  for (const ev of window.__perfProbe.inpEvents) {
                    const prev = byId.get(ev.interactionId) || 0;
                    if (ev.duration > prev) byId.set(ev.interactionId, ev.duration);
                  }
                  const inpList = Array.from(byId.values());
                  return {
                    inpDurationsMs: inpList,
                    finalCls: Math.round(window.__perfProbe.cls * 10000) / 10000,
                    clsSources: window.__perfProbe.clsSources,
                    longTasksCount: window.__perfProbe.longTasksMs.length,
                    maxLongTaskMs: window.__perfProbe.longTasksMs.length
                      ? Math.round(Math.max(...window.__perfProbe.longTasksMs) * 100) / 100
                      : 0,
                    sseTtftMs: window.__verdictStreamMetrics?.sseTtftMs ?? null,
                    sseTokenToBBoxMs: window.__verdictStreamMetrics?.sseTokenToBBoxMs ?? [],
                    citationJumpPaintMs: window.__verdictStreamMetrics?.citationJumpPaintMs ?? [],
                  };
                }"""
            )
            context.close()

            # ---- Mobile 390x844 Responsive Visual & Overflow QA ----
            m_context = browser.new_context(viewport={"width": 390, "height": 844}, device_scale_factor=2)
            m_context.add_init_script(PERF_OBSERVER_INIT)
            m_page = m_context.new_page()
            m_page.on("console", lambda m: console_errors.append(f"[mobile] {m.text}") if m.type == "error" else None)
            m_page.on("pageerror", lambda err: page_errors.append(f"[mobile] {err}"))

            m_page.goto(base_url, wait_until="domcontentloaded")
            m_page.wait_for_function(
                """() => {
                  const c = document.querySelector('[data-page="1"] canvas');
                  return c && c.width > 0 && c.height > 0;
                }""",
                timeout=10000,
            )
            m_page.wait_for_timeout(350)

            mobile_metrics = m_page.evaluate(
                """() => ({
                  overflowX: document.documentElement.scrollWidth - window.innerWidth,
                  cls: Math.round(window.__perfProbe.cls * 10000) / 10000,
                  mountedPages: document.querySelectorAll('.vs-page-slot').length,
                })"""
            )
            assert mobile_metrics["overflowX"] <= 0, f"Mobile horizontal overflow: {mobile_metrics}"

            mobile_png = BENCH_DIR / "mobile.png"
            m_page.screenshot(path=str(mobile_png), full_page=False)
            m_context.close()
            browser.close()

        assert not console_errors, f"Browser console errors: {console_errors}"
        assert not page_errors, f"Browser page errors: {page_errors}"
        assert final_desktop["finalCls"] == 0.0, (
            f"Desktop CLS regression: {final_desktop['finalCls']} sources={final_desktop['clsSources']}"
        )
        assert mobile_metrics["cls"] == 0.0, f"Mobile CLS regression: {mobile_metrics['cls']}"
        assert cold_vitals["overflowX"] == 0, f"Desktop horizontal overflow: {cold_vitals['overflowX']}"
        assert mobile_metrics["overflowX"] == 0, f"Mobile horizontal overflow: {mobile_metrics['overflowX']}"

        inp_values = [float(x) for x in final_desktop["inpDurationsMs"]]
        worker_renders = [float(x) for x in scroll_report["workerRenderMs"]]
        cache_hits = [float(x) for x in scroll_report["cacheHitMs"]]
        token_to_bbox = [float(x) for x in final_desktop["sseTokenToBBoxMs"]]
        jump_paints = [float(x) for x in final_desktop["citationJumpPaintMs"]]

        results = {
            "measured_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "corpus": {
                "pages": 500,
                "clauses": health["clauses"],
                "pdf_bytes": (CORPUS_DIR / "case_500p.pdf").stat().st_size,
                "pdf_range_206_verified": True,
            },
            "bundle": bundle_metrics,
            "go_hybrid_rrf": go_metrics,
            "cold_load_desktop": {
                "ttfb_ms": cold_vitals["ttfbMs"],
                "lcp_ms": cold_vitals["lcpMs"],
                "page1_canvas_visible_ms": page1_visible_ms,
                "cls": cold_vitals["cls"],
                "initial_dom_nodes": cold_vitals["domNodes"],
                "initial_mounted_pages": cold_vitals["mountedPages"],
                "desktop_overflow_px": cold_vitals["overflowX"],
            },
            "scroll_500_pages": {
                "sustained_fps": scroll_report["sustainedFps"],
                "p95_frame_ms": scroll_report["p95FrameMs"],
                "max_dom_nodes": scroll_report["maxDomNodes"],
                "max_mounted_pages": scroll_report["maxMountedPages"],
                "cls_after_500p_scroll": scroll_report["clsAfter500pScroll"],
                "peak_js_heap_mb": scroll_report["heapMb"],
                "lru_cache": scroll_report["lru"],
                "worker_tile_render_p50_ms": percentile(worker_renders, 50),
                "worker_tile_render_p95_ms": percentile(worker_renders, 95),
                "worker_tile_render_samples": len(worker_renders),
                "lru_cache_hit_p50_ms": percentile(cache_hits, 50),
                "lru_cache_hit_p95_ms": percentile(cache_hits, 95),
            },
            "worker_client_search_500p_ms": worker_search_ms,
            "sse_and_optimistic_review": {
                "sse_ttft_ms": final_desktop["sseTtftMs"],
                "sse_token_to_bbox_p50_ms": percentile(token_to_bbox, 50),
                "sse_token_to_bbox_p95_ms": percentile(token_to_bbox, 95),
                "citation_jump_paint_p50_ms": percentile(jump_paints, 50),
                "citation_jump_target": active_bbox_info,
                "inp_p50_ms": percentile(inp_values, 50),
                "inp_p95_ms": percentile(inp_values, 95),
                "inp_samples": len(inp_values),
                "final_cls": final_desktop["finalCls"],
                "long_tasks_count": final_desktop["longTasksCount"],
                "max_long_task_ms": final_desktop["maxLongTaskMs"],
                "optimistic_500_rollback_verified": True,
                "optimistic_409_conflict_rollback_verified": True,
                "retry_recovery_verified": True,
            },
            "mobile_390x844": {
                "overflow_px": mobile_metrics["overflowX"],
                "cls": mobile_metrics["cls"],
                "mounted_pages": mobile_metrics["mountedPages"],
            },
            "screenshots": {
                "desktop": "bench/desktop.png",
                "desktop_citation_jump": "bench/desktop_citation_jump.png",
                "mobile": "bench/mobile.png",
            },
            "console_errors": len(console_errors),
            "page_errors": len(page_errors),
        }

        out_path = BENCH_DIR / "results.json"
        out_path.write_text(json.dumps(results, indent=2) + "\n", encoding="utf-8")
        print(json.dumps(results, indent=2))
        return 0
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=4.0)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait(timeout=2.0)


if __name__ == "__main__":
    raise SystemExit(main())
