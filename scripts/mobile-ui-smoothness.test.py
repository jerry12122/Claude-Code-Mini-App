"""Isolated headless mobile UI smoothness baseline and contract tests.

Runs against compiled static assets from internal/static (or a runtime copy via
--static-dir) over loopback HTTP + Playwright route_web_socket mocks (390x844 with native
Playwright touch emulation). Never starts Go MiniApp, real SQLite, native CLI providers,
or external network.
"""
import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

REPO = Path(__file__).resolve().parents[1]
DEFAULT_STATIC = REPO / "internal" / "static"

BASE_SESSIONS = [
    {
        "id": "s-1",
        "name": "會話甲-基準",
        "status": "idle",
        "unread_count": 0,
        "agent_type": "claude",
        "work_dir": "D:/專案/miniapp",
        "git_branch": "main",
        "pinned": False,
        "category_id": None,
        "last_active": "2026-12-01 12:00:00",
    },
    {
        "id": "s-2",
        "name": "會話乙-切換",
        "status": "idle",
        "unread_count": 0,
        "agent_type": "claude",
        "work_dir": "D:/專案/other",
        "git_branch": "dev",
        "pinned": False,
        "category_id": None,
        "last_active": "2026-12-01 11:59:00",
    },
]

TG_SESSION = {
    "id": "s-tg",
    "name": "TG會話-範圍切換",
    "status": "idle",
    "unread_count": 0,
    "agent_type": "telegram",
    "work_dir": "D:/專案/tg",
    "git_branch": "",
    "pinned": False,
    "category_id": None,
    "last_active": "2026-12-01 11:58:00",
}

LRU_EXTRA_SESSIONS = [
    {
        "id": f"s-{i}",
        "name": f"會話LRU-{i}",
        "status": "idle",
        "unread_count": 0,
        "agent_type": "claude",
        "work_dir": "D:/專案/miniapp",
        "git_branch": "main",
        "pinned": False,
        "category_id": None,
        "last_active": f"2026-12-01 11:{50 - i:02d}:00",
    }
    for i in range(3, 10)
]

WATCHED_SOURCES = [
    "index.html",
    "js/app.js",
    "js/chat/ChatView.js",
    "js/chat/ComposerTools.js",
    "js/hooks/useChatSocket.js",
]


def active_sessions(state: dict) -> list[dict]:
    """Return mocked /sessions list for current test state."""
    items = list(BASE_SESSIONS)
    if state.get("include_tg_session"):
        items.append(TG_SESSION)
    if state.get("include_lru_sessions"):
        items.extend(LRU_EXTRA_SESSIONS)
    return items


def build_fixture_assets(work_dir: Path, static_dir: Path) -> tuple[str, dict[str, str]]:
    """Compile JSX scripts with repo Go esbuild and preserve index.html head/styles."""
    index_html = (static_dir / "index.html").read_text(encoding="utf-8")
    babel_srcs = re.findall(
        r'<script[^>]*type="text/babel"[^>]*src="\./(js/[^"]+)"[^>]*></script>',
        index_html,
    )
    chunks = [(static_dir / rel).read_text(encoding="utf-8") for rel in babel_srcs]
    proc = subprocess.run(
        ["go", "run", "github.com/evanw/esbuild/cmd/esbuild", "--loader=jsx", "--target=es2020"],
        input="\n".join(chunks),
        encoding="utf-8",
        capture_output=True,
        cwd=REPO,
        check=True,
    )
    (work_dir / "app.bundle.js").write_text(proc.stdout, encoding="utf-8")

    head_end = index_html.index("</head>") + len("</head>")
    head_html = index_html[:head_end].replace('href="./', 'href="/').replace('src="./', 'src="/')
    page_html = (
        head_html
        + '\n<body class="h-app ra-body">\n'
        + '<div id="root" class="h-app"></div>\n'
        + '<script src="/js/chat/HTMLPreview.js"></script>\n'
        + '<script src="/js/chat/MermaidBlock.js"></script>\n'
        + '<script src="/app.bundle.js"></script>\n'
        + "</body>\n</html>\n"
    )

    hashes = {
        f"internal/static/{rel}": hashlib.sha256((static_dir / rel).read_bytes()).hexdigest()
        for rel in WATCHED_SOURCES
    }
    return page_html, hashes


def json_response(handler: BaseHTTPRequestHandler, code: int, payload) -> None:
    body = json.dumps(payload).encode("utf-8")
    handler.send_response(code)
    handler.send_header("Content-Type", "application/json")
    handler.send_header("Content-Length", str(len(body)))
    handler.end_headers()
    handler.wfile.write(body)


class QuietThreadingHTTPServer(ThreadingHTTPServer):
    """ThreadingHTTPServer that ignores benign client disconnects on shutdown."""

    def handle_error(self, request, client_address):
        _, exc, _ = sys.exc_info()
        if isinstance(exc, (ConnectionResetError, ConnectionAbortedError, BrokenPipeError)):
            return
        super().handle_error(request, client_address)


def make_handler(page_html: str, bundle_path: Path, static_dir: Path, state: dict):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            return

        def do_GET(self):
            self.serve()

        def do_POST(self):
            self.serve()

        def do_PUT(self):
            self.serve()

        def do_PATCH(self):
            self.serve()

        def do_DELETE(self):
            self.serve()

        def serve(self):
            parsed = urlparse(self.path)
            path, method = parsed.path, self.command
            if path in ("/", "/index.html") or re.fullmatch(r"/share/[^/]+", path):
                body = page_html.encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "text/html; charset=utf-8")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)
                return
            if path == "/app.bundle.js":
                data = bundle_path.read_bytes()
                self.send_response(200)
                self.send_header("Content-Type", "text/javascript; charset=utf-8")
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
                return
            file_path = static_dir / path.lstrip("/")
            if method == "GET" and file_path.is_file():
                data = file_path.read_bytes()
                if path.endswith(".css"):
                    kind = "text/css; charset=utf-8"
                elif path.endswith(".woff2"):
                    kind = "font/woff2"
                elif path.endswith(".ico"):
                    kind = "image/x-icon"
                elif path.endswith(".webmanifest"):
                    kind = "application/manifest+json"
                else:
                    kind = "application/javascript; charset=utf-8"
                self.send_response(200)
                self.send_header("Content-Type", kind)
                self.send_header("Content-Length", str(len(data)))
                self.end_headers()
                self.wfile.write(data)
                return
            if path == "/setup/status":
                json_response(self, 200, {"needs_setup": False})
                return
            if path == "/config":
                json_response(self, 200, {"version": "0.0.0", "sha": "test", "password_change": True})
                return
            if path == "/settings/appearance":
                json_response(self, 200, {"stored": False})
                return
            if path == "/settings/general":
                json_response(self, 200, {})
                return
            if path == "/rooms":
                json_response(self, 200, [])
                return
            if path == "/work-dirs":
                json_response(self, 200, ["D:/專案/miniapp", "D:/專案/other"])
                return
            if path == "/sessions" and method == "GET":
                if state.get("force_401"):
                    json_response(self, 401, {"error": "expired"})
                    return
                json_response(self, 200, active_sessions(state))
                return
            if path == "/auth/login" and method == "POST":
                state["force_401"] = False
                json_response(self, 200, {"ok": True, "token": "mock-token"})
                return
            if path == "/auth/password" and method == "POST":
                state["password_change_called"] = True
                json_response(self, 200, {"ok": True})
                return
            if path == "/auth/logout" and method == "POST":
                state["logout_called"] = True
                json_response(self, 200, {"ok": True})
                return
            if path == "/guest/me" and method == "GET":
                json_response(
                    self,
                    200,
                    {
                        "nickname": "GuestUser",
                        "role": "viewer",
                        "mode": "snapshot",
                        "created_at": "2026-12-01T12:00:00Z",
                        "session": BASE_SESSIONS[0],
                    },
                )
                return
            if path == "/session-categories":
                json_response(self, 200, [])
                return
            if re.fullmatch(r"/sessions/[^/]+", path) and method == "GET":
                sid = path.rsplit("/", 1)[1]
                hit = next((s for s in active_sessions(state) if s["id"] == sid), None)
                json_response(self, 200 if hit else 404, hit or {"error": "missing"})
                return
            if re.fullmatch(r"/sessions/[^/]+", path) and method == "PATCH":
                json_response(self, 200, {"ok": True})
                return
            if path.endswith("/messages") and method == "GET":
                if path == "/sessions/s-tg/messages":
                    time.sleep(state.get("tg_http_delay_s", 0))
                    json_response(
                        self,
                        200,
                        state.get(
                            "tg_http_payload",
                            {"messages": [], "next_cursor": None, "has_more": False, "sync_state": "live"},
                        ),
                    )
                    return
                delay = float(state.get("guest_msg_delay_s", 0))
                if delay > 0:
                    time.sleep(delay)
                json_response(self, 200, state.get("guest_messages", []))
                return
            if re.fullmatch(r"/sessions/[^/]+/git/status", path):
                json_response(self, 200, {"is_repo": False})
                return
            if re.fullmatch(r"/sessions/[^/]+/git/branches", path):
                json_response(self, 200, {"branches": ["main"]})
                return
            if path.startswith("/model-options/"):
                json_response(self, 200, [{"model_id": "sonnet", "label": "Sonnet"}])
                return
            json_response(self, 404, {"error": "missing"})

    return Handler


def new_mobile_context(browser, port: int, on_ws, init_script: str | None = None):
    ctx = browser.new_context(
        viewport={"width": 390, "height": 844},
        has_touch=True,
        is_mobile=True,
        service_workers="block",
    )
    expected = ("http", "127.0.0.1", port)

    def allow(route):
        u = urlparse(route.request.url)
        if (u.scheme, u.hostname, u.port) == expected:
            route.continue_()
        else:
            route.abort()

    ctx.route("**/*", allow)
    def allow_ws(ws):
        u = urlparse(ws.url)
        if (u.scheme, u.hostname, u.port) == ("ws", "127.0.0.1", port):
            on_ws(ws)
        else:
            ws.close()

    ctx.route_web_socket(re.compile(r".*"), allow_ws)
    if init_script:
        ctx.add_init_script(init_script)
    page = ctx.new_page()
    page.set_default_timeout(10000)
    return ctx, page


MOCK_VV_INIT = """
(() => {
  const vv = window.visualViewport;
  if (!vv) return;
  const state = { height: 844, offsetTop: 0 };
  Object.defineProperty(vv, 'height', { configurable: true, get: () => state.height });
  Object.defineProperty(vv, 'offsetTop', { configurable: true, get: () => state.offsetTop });
  window.__mockVV = {
    get: () => ({ height: state.height, offsetTop: state.offsetTop }),
    set: (h, top = 0, events = ['resize']) => {
      state.height = h;
      state.offsetTop = top;
      for (const name of events) vv.dispatchEvent(new Event(name));
    },
  };
})();
"""


def open_session(page, name: str) -> None:
    card = page.locator(".ra-session-card", has_text=name)
    expect(card).to_be_visible(timeout=10000)
    card.click()
    expect(page.locator("textarea[data-chat-input]")).to_be_visible(timeout=10000)


def make_messages(count: int, prefix: str = "訊息") -> list[dict]:
    return [
        {
            "id": i + 1,
            "role": "user" if i % 2 == 0 else "claude",
            "content": f"{prefix} #{i + 1} — 測試行內排版與捲動高度穩定性",
            "status": "done",
            "created_at": "2026-12-01T12:00:00Z",
        }
        for i in range(count)
    ]


def _record_step(obs: dict | None, key: str, value) -> None:
    """Record a completed step observation so partial results survive exceptions/interrupts."""
    if obs is None:
        return
    obs.setdefault("metrics", {})[key] = value
    steps = obs.setdefault("stepsCompleted", [])
    if key not in steps:
        steps.append(key)


def _wait_expect_ok(assertion_fn) -> bool:
    """Run a behavioral expect() check; return False on AssertionError instead of raising."""
    try:
        assertion_fn()
        return True
    except AssertionError:
        return False


def evaluate_stream_run_failures(label: str, run: dict) -> list[str]:
    """Evaluate a single streaming run against contract thresholds (including per-frame gap)."""
    failures = []
    final_gap = run.get("finalBottomGapPx")
    if final_gap is None or abs(final_gap) > 2.0:
        failures.append(f"{label} failed to settle at bottom: finalBottomGapPx={final_gap}")
    frames_over = run.get("framesGapOver2Px")
    if frames_over is None or frames_over > 0:
        failures.append(
            f"{label} exceeded 2px bottomGap on {frames_over} frames "
            f"(max={run.get('maxFrameBottomGapPx')}px, p95={run.get('p95FrameBottomGapPx')}px)"
        )
    if (
        run.get("scrollHeightDelta", 0) > 50
        and run.get("scrollHeightEnd", 0) > run.get("clientHeight", 0) + 20
        and run.get("scrollTopDelta", 0) <= 1
    ):
        failures.append(
            f"{label} auto-follow did not advance scrollTop ({run.get('scrollTopDelta')}px) "
            f"as scrollHeight grew {run.get('scrollHeightDelta')}px"
        )
    if run.get("monotonicViolations", 0) > 0:
        failures.append(f"{label} scrollTop was non-monotonic ({run['monotonicViolations']} regressions)")
    return failures


def run_keyboard_case(browser, origin: str, port: int, shots: Path, obs: dict | None = None) -> dict:
    """Verify simulated visible geometry subtracting vv.offsetTop (0 and 334) and fallback."""
    errors = []
    messages = make_messages(14, "鍵盤")

    def on_ws(ws):
        if "/sessions/" in ws.url and "/ws" in ws.url:
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": messages}))

    ctx, page = new_mobile_context(browser, port, on_ws, MOCK_VV_INIT)
    page.on("pageerror", lambda e: errors.append(str(e)))
    try:
        page.goto(origin, wait_until="domcontentloaded")
        open_session(page, "會話甲-基準")
        page.wait_for_timeout(120)

        probe_js = """() => {
          const header = document.querySelector('.ra-chat-header');
          const comp = document.querySelector('.ra-chat-composer');
          const app = document.querySelector('.h-app');
          const root = document.documentElement;
          const vv = window.visualViewport;
          const vvOffsetTop = vv ? vv.offsetTop : 0;
          const vvHeight = vv ? vv.height : window.innerHeight;
          const hRect = header ? header.getBoundingClientRect() : null;
          const cRect = comp ? comp.getBoundingClientRect() : null;
          const aRect = app ? app.getBoundingClientRect() : null;
          return {
            kbOpen: root.classList.contains('ra-kb-open'),
            vvh: root.style.getPropertyValue('--ra-vvh'),
            vvt: root.style.getPropertyValue('--ra-vvt'),
            safeBottom: getComputedStyle(root).getPropertyValue('--ra-safe-bottom').trim(),
            vvHeight: round(vvHeight),
            vvOffsetTop: round(vvOffsetTop),
            headerLayoutTop: hRect ? round(hRect.top) : null,
            composerLayoutBottom: cRect ? round(cRect.bottom) : null,
            headerVisualTop: hRect ? round(hRect.top - vvOffsetTop) : null,
            composerVisualBottom: cRect ? round(cRect.bottom - vvOffsetTop) : null,
            appHeight: aRect ? round(aRect.height) : null,
          };
          function round(n) { return Math.round(n * 100) / 100; }
        }"""

        baseline = page.evaluate(probe_js)
        _record_step(obs, "baseline", baseline)
        page.locator("textarea[data-chat-input]").focus()
        on_focus_before_resize = page.evaluate(probe_js)
        _record_step(obs, "onFocusBeforeResize", on_focus_before_resize)

        # Keyboard open at offsetTop = 0.
        page.evaluate("window.__mockVV.set(510, 0, ['resize', 'scroll'])")
        page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        on_open_offset0 = page.evaluate(probe_js)
        on_open_offset0["headerDeltaPx"] = round(
            abs(on_open_offset0["headerVisualTop"] - baseline["headerVisualTop"]), 2
        )
        on_open_offset0["bottomGapPx"] = round(510 - on_open_offset0["composerVisualBottom"], 2)
        _record_step(obs, "onOpenOffset0", on_open_offset0)
        page.screenshot(path=str(shots / "keyboard-open-offset0.png"))

        # iOS-style page shift with offsetTop = 334 and vv.height = 510.
        page.evaluate("window.__mockVV.set(510, 334, ['resize', 'scroll'])")
        page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        on_open_offset334 = page.evaluate(probe_js)
        on_open_offset334["headerDeltaPx"] = round(
            abs(on_open_offset334["headerVisualTop"] - baseline["headerVisualTop"]), 2
        )
        on_open_offset334["bottomGapPx"] = round(510 - on_open_offset334["composerVisualBottom"], 2)
        _record_step(obs, "onOpenOffset334", on_open_offset334)
        page.screenshot(path=str(shots / "keyboard-open-offset334.png"))

        # Blur while vv returns to 844 with residual offsetTop first, then clears after 100ms delay.
        page.evaluate("document.querySelector('textarea[data-chat-input]').blur()")
        page.evaluate("window.__mockVV.set(844, 120, ['resize', 'scroll'])")
        page.wait_for_timeout(35)
        on_blur_residual_offset = page.evaluate(probe_js)
        on_blur_residual_offset["headerDeltaPx"] = round(
            abs(on_blur_residual_offset["headerVisualTop"] - baseline["headerVisualTop"]), 2
        )
        on_blur_residual_offset["composerVisibleBottomGapPx"] = round(
            844 - on_blur_residual_offset["composerVisualBottom"], 2
        )
        _record_step(obs, "onBlurResidualOffset", on_blur_residual_offset)

        page.evaluate("window.__mockVV.set(844, 0, ['resize', 'scroll'])")
        page.wait_for_timeout(120)
        on_blur_after_120ms = page.evaluate(probe_js)
        on_blur_after_120ms["headerDeltaPx"] = round(
            abs(on_blur_after_120ms["headerVisualTop"] - baseline["headerVisualTop"]), 2
        )
        on_blur_after_120ms["appGapPx"] = round(844 - on_blur_after_120ms["appHeight"], 2)
        _record_step(obs, "onBlurAfter120ms", on_blur_after_120ms)
    finally:
        if obs is not None:
            obs["pageerrors"] = list(errors)
        ctx.close()

    # Fallback check: missing window.visualViewport must not throw and retains 100svh.
    fb_errors = []
    ctx2, page2 = new_mobile_context(
        browser,
        port,
        on_ws,
        "Object.defineProperty(window, 'visualViewport', { configurable: true, value: undefined });",
    )
    page2.on("pageerror", lambda e: fb_errors.append(str(e)))
    try:
        page2.goto(origin, wait_until="domcontentloaded")
        open_session(page2, "會話甲-基準")
        page2.locator("textarea[data-chat-input]").focus()
        page2.wait_for_timeout(40)
        page2.locator("textarea[data-chat-input]").blur()
        page2.wait_for_timeout(120)
        fallback_height = page2.evaluate(
            "Math.round(document.querySelector('.h-app').getBoundingClientRect().height * 100) / 100"
        )
        _record_step(obs, "missingVisualViewport", {"pageErrors": fb_errors, "appHeightPx": fallback_height})
    finally:
        if obs is not None:
            obs["pageerrors"] = errors + fb_errors
        ctx2.close()

    failures = []
    for label, snap in (("offsetTop=0", on_open_offset0), ("offsetTop=334", on_open_offset334)):
        if snap["headerDeltaPx"] > 2:
            failures.append(f"header visual top drifted {snap['headerDeltaPx']}px (>2px) at {label}")
        if abs(snap["bottomGapPx"]) > 2:
            failures.append(f"composer visual bottom gap {snap['bottomGapPx']}px (>2px) at {label}")
    if on_blur_residual_offset["headerDeltaPx"] > 2 or abs(on_blur_residual_offset["composerVisibleBottomGapPx"]) > 2:
        failures.append(
            f"residual offsetTop blur geometry out of viewport: {on_blur_residual_offset}"
        )
    if on_blur_after_120ms["headerDeltaPx"] > 2 or abs(on_blur_after_120ms["appGapPx"]) > 2:
        failures.append(f"post-blur settled geometry failed: {on_blur_after_120ms}")
    if fb_errors or abs(fallback_height - 844) > 2:
        failures.append(f"missing visualViewport fallback failed: errors={fb_errors}, height={fallback_height}")
    if errors:
        failures.extend(errors)

    return {
        "case": "keyboard",
        "classification": "fail" if failures else "pass",
        "simulatedClassification": "visible_geometry_fail" if failures else "visible_geometry_pass",
        "simulated": True,
        "realDevice": "NOT_RUN",
        "realOSKeyboard": "NOT_RUN",
        "unmeasurable": [
            "real_ios_keyboard",
            "os_keyboard_dismiss_timing",
            "interactive_widget_resizes_content",
        ],
        "metrics": {
            "baseline": baseline,
            "onFocusBeforeResize": on_focus_before_resize,
            "onOpenOffset0": on_open_offset0,
            "onOpenOffset334": on_open_offset334,
            "onBlurResidualOffset": on_blur_residual_offset,
            "onBlurAfter120ms": on_blur_after_120ms,
            "missingVisualViewport": {"pageErrors": fb_errors, "appHeightPx": fallback_height},
        },
        "failures": failures,
        "pageerrors": errors + fb_errors,
    }


def _inspect_storages(page, needles: list[str]) -> dict:
    return page.evaluate(
        """async (needles) => {
          const ls = JSON.stringify(localStorage);
          const ss = JSON.stringify(sessionStorage);
          const lsHit = needles.some(n => ls.includes(n));
          const ssHit = needles.some(n => ss.includes(n));
          let idbNames = [];
          let idbHit = false;
          if (typeof indexedDB !== 'undefined' && indexedDB.databases) {
            try {
              const dbs = await indexedDB.databases();
              idbNames = dbs.map(d => d && d.name).filter(Boolean);
              for (const name of idbNames) {
                const hit = await new Promise((resolve) => {
                  const req = indexedDB.open(name);
                  req.onerror = () => resolve(false);
                  req.onsuccess = () => {
                    const db = req.result;
                    const stores = Array.from(db.objectStoreNames || []);
                    if (!stores.length) { db.close(); resolve(false); return; }
                    const tx = db.transaction(stores, 'readonly');
                    let found = false;
                    let pending = stores.length;
                    for (const s of stores) {
                      const r = tx.objectStore(s).getAll();
                      r.onsuccess = () => {
                        const raw = JSON.stringify(r.result || []);
                        if (needles.some(n => raw.includes(n))) found = true;
                        if (--pending === 0) { db.close(); resolve(found); }
                      };
                      r.onerror = () => {
                        if (--pending === 0) { db.close(); resolve(found); }
                      };
                    }
                  };
                });
                if (hit) idbHit = true;
              }
            } catch (_) {}
          }
          return {
            localStorageHit: lsHit,
            sessionStorageHit: ssHit,
            indexedDbDatabases: idbNames,
            indexedDbHit: idbHit,
            anyHit: lsHit || ssHit || idbHit,
          };
        }""",
        needles,
    )


def run_revisit_case(browser, origin: str, port: int, state: dict, shots: Path, obs: dict | None = None) -> dict:
    """Verify revisit preview RED and execute lifecycle/isolation/storage gate checks."""
    errors = []
    visits = {"s-1": 0, "s-2": 0}
    sockets_by_session = {}
    delayed_sync_ms = 450
    hold_delayed_sessions = set()

    msgs_a_initial = [
        {"id": 1, "role": "user", "content": "會話甲既有提問", "status": "done", "created_at": "2026-12-01T11:50:00Z"},
        {"id": 2, "role": "claude", "content": "會話甲既有回覆內容", "status": "done", "created_at": "2026-12-01T11:50:05Z"},
    ]
    msgs_a_revisit = msgs_a_initial + [
        {"id": 3, "role": "claude", "content": "會話甲背景同步新訊息", "status": "done", "created_at": "2026-12-01T12:01:00Z"},
    ]
    msgs_b = [
        {"id": 10, "role": "claude", "content": "會話乙回覆內容", "status": "done", "created_at": "2026-12-01T11:55:00Z"},
    ]

    def on_ws(ws):
        m = re.search(r"/sessions/([^/]+)/ws", ws.url)
        if not m:
            return
        sid = m.group(1)
        visits[sid] = visits.get(sid, 0) + 1
        sockets_by_session[sid] = ws
        if sid in hold_delayed_sessions:
            return
        if sid == "s-1" and visits[sid] == 1:
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": msgs_a_initial}))
        elif sid == "s-2" and not state.get("include_lru_sessions"):
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": msgs_b}))
        elif sid == "s-tg":
            ws.send(
                json.dumps(
                    {
                        "type": "sync",
                        "value": "IDLE",
                        "telegram_scope": {"account_id": 100, "peer_id": 200},
                        "messages": [
                            {
                                "id": 901,
                                "role": "claude",
                                "content": "TG舊帳號訊息",
                                "status": "done",
                                "created_at": "2026-12-01T11:00:00Z",
                                "telegram": {"account_id": 100, "peer_id": 200, "message_id": 1},
                            }
                        ],
                    }
                )
            )
        elif sid.startswith("s-"):
            ws.send(
                json.dumps(
                    {
                        "type": "sync",
                        "value": "IDLE",
                        "messages": [
                            {
                                "id": 800,
                                "role": "claude",
                                "content": f"LRU訊息-{sid}",
                                "status": "done",
                                "created_at": "2026-12-01T11:30:00Z",
                            }
                        ],
                    }
                )
            )

    def ensure_on_session_list(page) -> None:
        list_or_chat = page.locator(".ra-session-card, button[aria-label='回到會話列表']").first
        expect(list_or_chat).to_be_visible(timeout=10000)
        back_btn = page.get_by_role("button", name="回到會話列表")
        if back_btn.is_visible():
            back_btn.click()
        expect(page.locator(".ra-session-card", has_text="會話甲-基準")).to_be_visible(timeout=10000)

    def wait_for_session_socket(page, sid, previous):
        for _ in range(100):
            ws = sockets_by_session.get(sid)
            if ws and ws is not previous:
                return ws
            page.wait_for_timeout(20)
        raise AssertionError(f"{sid} new WS did not open")

    def reopen_s1_with_delayed_probe(page, forbidden_text: str, next_msgs: list[dict], delay_ms: int = 250) -> tuple[bool, bool]:
        previous_socket = sockets_by_session.get("s-1")
        hold_delayed_sessions.add("s-1")
        try:
            target = page.locator(".ra-session-card, textarea[data-chat-input]").first
            expect(target).to_be_visible(timeout=10000)
            card_a = page.locator(".ra-session-card", has_text="會話甲-基準")
            opened_from_card = card_a.is_visible()
            if opened_from_card:
                card_a.click()
                expect(page.locator("textarea[data-chat-input]")).to_be_visible(timeout=10000)
            page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
            stale_visible = page.get_by_text(forbidden_text).is_visible()
            page.wait_for_timeout(delay_ms)
            ws = wait_for_session_socket(page, "s-1", previous_socket if opened_from_card else None)
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": next_msgs}))
            if next_msgs:
                expect(page.get_by_text(next_msgs[-1]["content"])).to_be_visible(timeout=5000)
            return (not stale_visible), stale_visible
        finally:
            hold_delayed_sessions.discard("s-1")

    ctx, page = new_mobile_context(browser, port, on_ws)
    page.on("pageerror", lambda e: errors.append(str(e)))
    try:
        # 1. Core revisit probe (s-1 -> s-2 -> s-1 with 450ms delayed sync).
        page.goto(origin, wait_until="domcontentloaded")
        open_session(page, "會話甲-基準")
        expect(page.get_by_text("會話甲既有回覆內容")).to_be_visible(timeout=10000)

        page.get_by_role("button", name="回到會話列表").click()
        open_session(page, "會話乙-切換")
        expect(page.get_by_text("會話乙回覆內容")).to_be_visible(timeout=10000)

        page.get_by_role("button", name="回到會話列表").click()
        card_a = page.locator(".ra-session-card", has_text="會話甲-基準")
        expect(card_a).to_be_visible(timeout=10000)

        hold_delayed_sessions.add("s-1")
        visits_before_reopen = visits["s-1"]
        card_a.evaluate("""(card) => card.addEventListener('click', () => {
          const started = performance.now();
          function sample() {
            const pane = document.querySelector('[data-chat-pane="primary"]');
            const input = pane?.querySelector('textarea[data-chat-input]');
            if (!input?.getClientRects().length && performance.now() - started < 2000) {
              requestAnimationFrame(sample);
              return;
            }
            const row = pane?.querySelector('[data-mkey="m-2"]');
            window.__firstRevisitFrame = {
              ms: Math.round((performance.now() - started) * 100) / 100,
              previewVisible: !!row?.getClientRects().length && row.innerText.includes('會話甲既有回覆內容'),
              loadingVisible: !!pane?.innerText.includes('載入對話中…'),
            };
          }
          requestAnimationFrame(sample);
        }, { once: true })""")
        t0 = time.perf_counter()
        card_a.click()
        expect(page.locator("textarea[data-chat-input]")).to_be_visible(timeout=10000)
        page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        elapsed_early_ms = round((time.perf_counter() - t0) * 1000, 2)

        loading_visible_before_sync = page.get_by_text("載入對話中…").is_visible()
        preview_visible_before_sync = page.get_by_text("會話甲既有回覆內容").is_visible()
        first_revisit_frame = page.evaluate("window.__firstRevisitFrame")
        page.screenshot(path=str(shots / "revisit-before-sync.png"))

        remaining_ms = max(0, delayed_sync_ms - int(elapsed_early_ms))
        page.wait_for_timeout(remaining_ms)
        sockets_by_session["s-1"].send(json.dumps({"type": "sync", "value": "IDLE", "messages": msgs_a_revisit}))
        expect(page.get_by_text("會話甲既有回覆內容")).to_be_visible(timeout=5000)
        switch_to_first_msg_ms = (first_revisit_frame["ms"] if first_revisit_frame["previewVisible"]
                                  else round((time.perf_counter() - t0) * 1000, 2))
        expect(page.get_by_text("會話甲背景同步新訊息")).to_be_visible(timeout=5000)
        revisit_ws_count = visits["s-1"] - visits_before_reopen
        hold_delayed_sessions.discard("s-1")
        _record_step(
            obs,
            "coreRevisitProbe",
            {
                "earlyProbeElapsedMs": elapsed_early_ms,
                "loadingVisibleBeforeSync": loading_visible_before_sync,
                "previewVisibleBeforeSync": preview_visible_before_sync,
                "switchToFirstMessageMs": switch_to_first_msg_ms,
                "firstRevisitFrame": first_revisit_frame,
                "newWebSocketCount": revisit_ws_count,
            },
        )

        def probe_s1_preview(text: str, rows: list[dict]) -> bool:
            ensure_on_session_list(page)
            _, visible = reopen_s1_with_delayed_probe(page, text, rows, delay_ms=0)
            return visible

        # 2. Gate: verify a cache hit before resetting, then reopen with held sync.
        hot_before_reset = probe_s1_preview(msgs_a_revisit[-1]["content"], msgs_a_revisit)
        sockets_by_session["s-1"].send(json.dumps({"type": "reset"}))
        _wait_expect_ok(lambda: expect(page.get_by_text("會話甲既有回覆內容")).to_have_count(0, timeout=3000))
        reset_remaining_count = page.get_by_text("會話甲既有回覆內容").count()
        reset_cleared_timeline = reset_remaining_count == 0
        page.get_by_role("button", name="回到會話列表").click()
        open_session(page, "會話乙-切換")
        page.get_by_role("button", name="回到會話列表").click()
        before_expiry = [{"id": 201, "role": "claude", "content": "會話甲401前機密", "status": "done"}]
        before_logout = [{"id": 202, "role": "claude", "content": "會話甲登出前機密", "status": "done"}]
        owner_rows = [{"id": 203, "role": "claude", "content": "擁有者專屬機密訊息", "status": "done"}]
        reset_reopen_no_stale, _ = reopen_s1_with_delayed_probe(
            page,
            "會話甲既有回覆內容",
            before_expiry,
        )
        _record_step(
            obs,
            "resetGate",
            {
                "clearedActiveTimelineUi": reset_cleared_timeline,
                "remainingCount": reset_remaining_count,
                "reopenNoStale": reset_reopen_no_stale,
            },
        )

        # 3. Gate: 401 session expiry -> re-login -> re-open s-1 with delayed sync.
        hot_before_expiry = probe_s1_preview(before_expiry[0]["content"], before_expiry)
        state["force_401"] = True
        page.evaluate("apiFetch('/sessions').catch(() => {})")
        login_btn = page.get_by_role("button", name="進入")
        _wait_expect_ok(lambda: expect(login_btn).to_be_visible(timeout=3000))
        auth_expiry_triggered_login = login_btn.is_visible()
        state["force_401"] = False
        if auth_expiry_triggered_login:
            hold_delayed_sessions.add("s-1")
            page.get_by_label("登入密碼").fill("test-pass")
            login_btn.click()
            auth_relogin_no_stale, _ = reopen_s1_with_delayed_probe(
                page,
                "會話甲401前機密",
                before_logout,
            )
        else:
            auth_relogin_no_stale = None
        _record_step(
            obs,
            "authExpiryGate",
            {
                "triggeredLogin": auth_expiry_triggered_login,
                "reloginNoStale": auth_relogin_no_stale,
            },
        )

        # 4. Gate: explicit logout (PasswordSettings -> /auth/password -> clearWebSession -> /auth/logout) -> re-login -> re-open s-1.
        hot_before_logout = probe_s1_preview(before_logout[0]["content"], before_logout)
        ensure_on_session_list(page)
        page.get_by_role("button", name="設定").click()
        page.locator("button[data-settings-section='general']").click()
        page.locator("#password-change-current").fill("old-pass-123")
        page.locator("#password-change-new").fill("new-pass-123")
        with page.expect_response(lambda res: urlparse(res.url).path == "/auth/logout") as logged_out:
            page.get_by_role("button", name="修改密碼並登出所有網頁裝置").click()
        login_btn = page.get_by_role("button", name="進入")
        _wait_expect_ok(lambda: expect(login_btn).to_be_visible(timeout=3000))
        logout_called = logged_out.value.ok and bool(state.get("logout_called"))
        logout_login_visible = login_btn.is_visible()
        logout_triggered_login = logout_called and logout_login_visible
        if logout_login_visible:
            hold_delayed_sessions.add("s-1")
            page.get_by_label("登入密碼").fill("new-pass-123")
            login_btn.click()
            logout_reopen_no_stale, _ = reopen_s1_with_delayed_probe(
                page,
                "會話甲登出前機密",
                owner_rows,
            )
        else:
            logout_reopen_no_stale = None
        _record_step(
            obs,
            "logoutGate",
            {
                "logoutCalled": logout_called,
                "loginVisible": logout_login_visible,
                "triggeredLogin": logout_triggered_login,
                "reopenNoStale": logout_reopen_no_stale,
            },
        )

        # Mount the real ChatView in both guest modes in the owner's JS realm, then
        # revisit the same ID as owner. A full navigation would clear any Map.
        ensure_on_session_list(page)
        guest_rows = [{"id": 501, "role": "claude", "content": "訪客快照專屬訊息", "status": "done"}]
        guest_live = [{"id": 502, "role": "claude", "content": "即時訪客專屬訊息", "status": "done"}]
        hold_delayed_sessions.add("s-1")
        state["guest_messages"] = guest_rows
        state["guest_msg_delay_s"] = 0.45
        same_realm_guest = {}
        for mode, rows in [("live", guest_live), ("snapshot", guest_rows)]:
            previous_socket = sockets_by_session["s-1"]
            page.evaluate("""([session, mode]) => {
              const node = document.body.appendChild(document.createElement('div'));
              node.className = 'h-app';
              document.getElementById('root').style.display = 'none';
              window.__guestRoot = ReactDOM.createRoot(node);
              window.__guestRoot.render(React.createElement(ChatView, {
                session, guest: { mode, nickname: 'GuestUser', role: 'viewer' }
              }));
              window.__closeGuest = () => {
                window.__guestRoot.unmount();
                node.remove();
                document.getElementById('root').style.removeProperty('display');
              };
            }""", [BASE_SESSIONS[0], mode])
            expect(page.locator(".ra-chat-header")).to_be_visible(timeout=5000)
            private_visible = page.get_by_text(owner_rows[0]["content"]).is_visible()
            if mode == "live":
                ws = wait_for_session_socket(page, "s-1", previous_socket)
                ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": rows}))
            expect(page.get_by_text(rows[0]["content"])).to_be_visible(timeout=5000)
            same_realm_guest[mode] = not private_visible and not page.get_by_text(owner_rows[0]["content"]).is_visible()
            page.evaluate("window.__closeGuest()")
        _, owner_preserved = reopen_s1_with_delayed_probe(page, owner_rows[0]["content"], owner_rows)
        _record_step(obs, "guestSameRealm", {**same_realm_guest, "ownerPreviewPreserved": owner_preserved})

        # Preserve the actual share route integration check, including full reload.
        page.evaluate(
            """() => sessionStorage.setItem('cc_guest_v1:mock-snap-tok', JSON.stringify({
              guest_token: 'gt-1', nickname: 'GuestUser', role: 'viewer', mode: 'snapshot'
            }))"""
        )
        state["guest_msg_delay_s"] = 0.25
        state["guest_messages"] = [
            {"id": 501, "role": "claude", "content": "訪客快照專屬訊息", "status": "done", "created_at": "2026-12-01T12:00:00Z"}
        ]
        page.goto(f"{origin}/share/mock-snap-tok", wait_until="domcontentloaded")
        page.wait_for_timeout(80)
        owner_leaked_in_guest_early = page.get_by_text("擁有者專屬機密訊息").is_visible()
        expect(page.get_by_text("訪客快照專屬訊息")).to_be_visible(timeout=10000)
        owner_leaked_in_guest_after = page.get_by_text("擁有者專屬機密訊息").is_visible()
        guest_isolated_from_owner = (not owner_leaked_in_guest_early) and (not owner_leaked_in_guest_after)
        state["guest_msg_delay_s"] = 0

        # Navigate back to owner (full page reload) and confirm guestSnapshot did not leak into owner s-1 UI.
        hold_delayed_sessions.add("s-1")
        page.goto(origin, wait_until="domcontentloaded")
        owner_isolated_from_guest, _ = reopen_s1_with_delayed_probe(
            page,
            "訪客快照專屬訊息",
            [{"id": 204, "role": "claude", "content": "LRU訊息-s-1", "status": "done", "created_at": "2026-12-01T12:05:00Z"}],
        )
        _record_step(
            obs,
            "guestSnapshotFullReloadUiIsolation",
            {
                "guestIsolated": guest_isolated_from_owner,
                "ownerIsolated": owner_isolated_from_guest,
                "fullPageNavigation": True,
            },
        )

        # 6. Gate: the same runtime must preview the verified scope before a change.
        state["include_tg_session"] = True
        state["tg_http_payload"] = {
            "messages": [
                {
                    "id": 901,
                    "role": "claude",
                    "content": "TG舊帳號訊息",
                    "status": "done",
                    "created_at": "2026-12-01T11:00:00Z",
                    "telegram": {"account_id": 100, "peer_id": 200, "message_id": 1},
                }
            ],
            "next_cursor": None,
            "has_more": False,
            "sync_state": "live",
        }
        page.goto(origin, wait_until="domcontentloaded")
        ensure_on_session_list(page)
        open_session(page, "TG會話-範圍切換")
        expect(page.get_by_text("TG舊帳號訊息")).to_be_visible(timeout=10000)
        page.wait_for_function("performance.getEntriesByType('resource').some(e => e.name.includes('/sessions/s-tg/messages'))")
        page.wait_for_timeout(100)
        ensure_on_session_list(page)
        state["tg_http_delay_s"] = 0.6
        open_session(page, "TG會話-範圍切換")
        tg_hot_before_scope = page.get_by_text("TG舊帳號訊息").is_visible()
        page.wait_for_timeout(750)
        ensure_on_session_list(page)
        tg_old_rows = state["tg_http_payload"]["messages"]
        state["tg_http_payload"]["messages"] = []
        hold_delayed_sessions.add("s-tg")
        open_session(page, "TG會話-範圍切換")
        tg_hot_before_empty_http = page.get_by_text("TG舊帳號訊息").is_visible()
        expect(page.get_by_text("TG舊帳號訊息")).to_have_count(0, timeout=5000)
        expect(page.get_by_text("載入對話中…")).to_have_count(0, timeout=5000)
        tg_empty_http_replaced_preview = not page.get_by_text("TG舊帳號訊息").is_visible()
        ensure_on_session_list(page)
        hold_delayed_sessions.discard("s-tg")
        state["tg_http_payload"]["messages"] = tg_old_rows
        state["tg_http_delay_s"] = 0
        before_tg_reopen = sockets_by_session["s-tg"]
        open_session(page, "TG會話-範圍切換")
        expect(page.get_by_text("TG舊帳號訊息")).to_be_visible(timeout=5000)
        tg_socket = wait_for_session_socket(page, "s-tg", before_tg_reopen)
        tg_socket.send(
            json.dumps(
                {
                    "type": "telegram_scope",
                    "telegram_scope": {"account_id": 999, "peer_id": 888},
                    "messages": [
                        {
                            "id": 902,
                            "role": "claude",
                            "content": "TG新帳號訊息",
                            "status": "done",
                            "created_at": "2026-12-01T12:05:00Z",
                            "telegram": {"account_id": 999, "peer_id": 888, "message_id": 2},
                        }
                    ],
                }
            )
        )
        expect(page.get_by_text("TG新帳號訊息")).to_be_visible(timeout=5000)
        _wait_expect_ok(lambda: expect(page.get_by_text("TG舊帳號訊息")).to_have_count(0, timeout=3000))
        tg_old_remaining_count = page.get_by_text("TG舊帳號訊息").count()
        tg_scope_cleared_old = tg_old_remaining_count == 0
        # Real scope events carry no messages. An empty new scope must not revive
        # either older namespace when reopening before the latest HTTP page.
        tg_socket.send(json.dumps({
            "type": "telegram_scope", "telegram_scope": {"account_id": 555, "peer_id": 444},
        }))
        expect(page.get_by_text("TG新帳號訊息")).to_have_count(0, timeout=5000)
        ensure_on_session_list(page)
        state["tg_http_payload"]["messages"] = []
        state["tg_http_delay_s"] = 0.6
        hold_delayed_sessions.add("s-tg")
        open_session(page, "TG會話-範圍切換")
        tg_reopen_no_stale = not any(page.get_by_text(text).is_visible()
                                     for text in ("TG舊帳號訊息", "TG新帳號訊息"))
        expect(page.get_by_text("載入對話中…")).to_have_count(0, timeout=5000)
        hold_delayed_sessions.discard("s-tg")
        state["tg_http_delay_s"] = 0
        _record_step(
            obs,
            "telegramScopeInPlaceUi",
            {
                "inPlaceUiClearedOld": tg_scope_cleared_old,
                "remainingOldCount": tg_old_remaining_count,
                "hotBeforeScopeChange": tg_hot_before_scope,
                "hotBeforeEmptyHttp": tg_hot_before_empty_http,
                "emptyHttpReplacedPreview": tg_empty_http_replaced_preview,
                "revisitedAfterScopeChange": True,
                "reopenNoStaleUi": tg_reopen_no_stale,
            },
        )

        # 7. Gate: 9-session LRU eviction sequence (s-1 followed by s-2..s-9, then revisit s-1).
        state["include_lru_sessions"] = True
        page.goto(origin, wait_until="domcontentloaded")
        ensure_on_session_list(page)
        for sid, label in [("s-1", "會話甲-基準"), ("s-2", "會話乙-切換")] + [
            (f"s-{i}", f"會話LRU-{i}") for i in range(3, 10)
        ]:
            open_session(page, label)
            expect(page.get_by_text(f"LRU訊息-{sid}")).to_be_visible(timeout=10000)
            page.get_by_role("button", name="回到會話列表").click()
        hold_delayed_sessions.add("s-2")
        open_session(page, "會話乙-切換")
        lru_recent_hit = page.get_by_text("LRU訊息-s-2").is_visible()
        hold_delayed_sessions.discard("s-2")
        ensure_on_session_list(page)
        lru1_no_stale, _ = reopen_s1_with_delayed_probe(
            page,
            "LRU訊息-s-1",
            [{"id": 301, "role": "claude", "content": "LRU訊息-s-1-再訪", "status": "done", "created_at": "2026-12-01T12:06:00Z"}],
            delay_ms=delayed_sync_ms,
        )
        _record_step(obs, "lru9Gate", {"noStaleOnRevisit": lru1_no_stale, "recentHit": lru_recent_hit})

        # Populate the cache with the same known tail before each disputed latest page.
        authoritative_replaced = {}
        for kind, rows in [
            ("deletedTail", msgs_a_initial[:1]),
            ("nonOverlapping", before_logout),
            ("empty", []),
        ]:
            probe_s1_preview(msgs_a_revisit[-1]["content"], msgs_a_revisit)
            had_preview = probe_s1_preview(msgs_a_revisit[-1]["content"], rows)
            expect(page.get_by_text(msgs_a_revisit[-1]["content"])).to_have_count(0, timeout=5000)
            ensure_on_session_list(page)
            no_stale, _ = reopen_s1_with_delayed_probe(page, msgs_a_revisit[-1]["content"], rows)
            authoritative_replaced[kind] = had_preview and no_stale
        _record_step(obs, "authoritativeReplacement", authoritative_replaced)

        # 8. Zero chat persistence across localStorage, sessionStorage, IndexedDB.
        storage_audit = _inspect_storages(
            page,
            [
                "會話甲既有回覆內容",
                "會話甲401前機密",
                "會話甲登出前機密",
                "擁有者專屬機密訊息",
                "訪客快照專屬訊息",
                "即時訪客專屬訊息",
                "TG舊帳號訊息",
                "LRU訊息-s-1",
            ],
        )
        _record_step(obs, "storageAudit", storage_audit)
    finally:
        state["include_tg_session"] = False
        state["include_lru_sessions"] = False
        state["force_401"] = False
        state["guest_msg_delay_s"] = 0
        state["tg_http_delay_s"] = 0
        if obs is not None:
            obs["pageerrors"] = list(errors)
        ctx.close()

    cache_hit_exercised = bool(preview_visible_before_sync)
    gate_checks = {
        "zeroChatPersistence": {
            "status": "exercised_fail" if storage_audit["anyHit"] else "exercised_pass",
            "detail": storage_audit,
        },
        "resetClearedActiveTimelineUi": {
            "status": "exercised_pass" if (reset_cleared_timeline and reset_reopen_no_stale) else "exercised_fail",
            "clearedActiveView": reset_cleared_timeline,
            "remainingCount": reset_remaining_count,
            "reopenNoStaleUi": reset_reopen_no_stale,
        },
        "authExpiryTriggeredLoginUi": {
            "status": "exercised_pass" if (auth_expiry_triggered_login and auth_relogin_no_stale) else "exercised_fail",
            "loginVisible": auth_expiry_triggered_login,
            "reloginNoStaleUi": auth_relogin_no_stale,
        },
        "logoutTriggeredLoginUi": {
            "status": "exercised_pass" if (logout_triggered_login and logout_reopen_no_stale) else "exercised_fail",
            "logoutCalled": logout_called,
            "loginVisible": logout_login_visible,
            "reopenNoStaleUi": logout_reopen_no_stale,
        },
        "guestSnapshotFullReloadUiIsolation": {
            "status": "exercised_pass" if (guest_isolated_from_owner and owner_isolated_from_guest) else "exercised_fail",
            "guestIsolated": guest_isolated_from_owner,
            "ownerIsolated": owner_isolated_from_guest,
        },
        "telegramScopeInPlaceUiCleared": {
            "status": "exercised_pass" if tg_scope_cleared_old else "exercised_fail",
            "observed": tg_scope_cleared_old,
            "remainingOldCount": tg_old_remaining_count,
        },
    }

    # Cache-invalidation branches can only be proven once a revisit cache actually hits on revisit.
    def cache_branch_entry(flow_no_stale: bool | None) -> dict:
        if not cache_hit_exercised:
            return {
                "status": "planned",
                "exercised": False,
                "flowNoStaleLeak": flow_no_stale,
                "reason": "no_revisit_cache_implemented_yet_preview_hit_not_observed",
            }
        return {
            "status": "exercised_pass" if flow_no_stale else "exercised_fail",
            "exercised": True,
            "flowNoStaleLeak": flow_no_stale,
        }

    cache_branches = {
        "resetCacheInvalidation": cache_branch_entry(hot_before_reset and reset_reopen_no_stale),
        "authExpiryCacheInvalidation": cache_branch_entry(hot_before_expiry and auth_relogin_no_stale),
        "logoutCacheInvalidation": cache_branch_entry(hot_before_logout and logout_reopen_no_stale),
        "guestCacheBypass": cache_branch_entry(all(same_realm_guest.values()) and owner_preserved),
        "telegramScopeCacheInvalidation": cache_branch_entry(tg_hot_before_scope and tg_reopen_no_stale),
        "lru9Eviction": cache_branch_entry(lru_recent_hit and lru1_no_stale),
        "authoritativeReplacement": cache_branch_entry(all(authoritative_replaced.values())),
        "telegramEmptyHttpReplacement": cache_branch_entry(tg_hot_before_empty_http and tg_empty_http_replaced_preview),
    }

    failures = []
    if not preview_visible_before_sync:
        failures.append("revisit did not render prior preview before delayed sync arrived")
    elif loading_visible_before_sync or first_revisit_frame["loadingVisible"] or not first_revisit_frame["previewVisible"]:
        failures.append(f"first revisit frame did not show preview alone: {first_revisit_frame}")
    if revisit_ws_count != 1:
        failures.append(f"revisit opened {revisit_ws_count} WebSockets instead of 1")
    if storage_audit["anyHit"]:
        failures.append(f"timeline content persisted in browser storage: {storage_audit}")
    if not reset_cleared_timeline or not reset_reopen_no_stale:
        failures.append(
            f"reset lifecycle gate failed (cleared={reset_cleared_timeline}, remainingCount={reset_remaining_count}, reopenNoStale={reset_reopen_no_stale})"
        )
    if not auth_expiry_triggered_login:
        failures.append(f"401 expiry did not trigger login screen (loginVisible={auth_expiry_triggered_login})")
    elif not auth_relogin_no_stale:
        failures.append("401 expiry -> relogin leaked prior timeline")
    if not logout_triggered_login:
        failures.append(
            f"logout did not trigger login screen (logoutCalled={logout_called}, loginVisible={logout_login_visible})"
        )
    elif not logout_reopen_no_stale:
        failures.append("logout -> relogin leaked prior timeline")
    if not guest_isolated_from_owner or not owner_isolated_from_guest:
        failures.append("owner vs guestSnapshot isolation failed")
    if not tg_scope_cleared_old:
        failures.append(f"telegram_scope change did not clear previous scope messages (remaining={tg_old_remaining_count})")
    if not lru1_no_stale:
        failures.append("9-session LRU revisit leaked s-1 preview before sync")
    if errors:
        failures.extend(errors)

    failures.extend(f"{name}: cache branch failed" for name, check in cache_branches.items()
                    if check["status"] == "exercised_fail")
    unexercised = [k for k, v in cache_branches.items() if v["status"] == "planned"]

    return {
        "case": "revisit",
        "classification": "fail" if failures else "pass",
        "simulated": True,
        "metrics": {
            "mockDelayedSyncTargetMs": delayed_sync_ms,
            "earlyProbeElapsedMs": elapsed_early_ms,
            "loadingVisibleBeforeSync": loading_visible_before_sync,
            "previewVisibleBeforeSync": preview_visible_before_sync,
            "switchToFirstMessageMs": switch_to_first_msg_ms,
            "firstRevisitFrame": first_revisit_frame,
            "newWebSocketCount": revisit_ws_count,
            "storageAudit": storage_audit,
            "gateChecks": gate_checks,
            "cacheBranches": cache_branches,
            "authoritativeReplacement": authoritative_replaced,
        },
        "unexercisedBranches": unexercised,
        "failures": failures,
        "pageerrors": errors,
    }


def run_sheet_case(browser, origin: str, port: int, shots: Path, obs: dict | None = None) -> dict:
    """Verify native sheet exit RED, height continuity on vv restore, and non-overlay exit."""
    errors = []
    messages = make_messages(6, "抽屜")

    def on_ws(ws):
        if "/sessions/" in ws.url and "/ws" in ws.url:
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": messages}))

    # Part A: Native exit transition + keyboard blur & height continuity on Edge.
    ctx, page = new_mobile_context(browser, port, on_ws, MOCK_VV_INIT)
    page.on("pageerror", lambda e: errors.append(str(e)))
    try:
        page.goto(origin, wait_until="domcontentloaded")
        open_session(page, "會話甲-基準")
        page.emulate_media(reduced_motion="no-preference")

        plus = page.get_by_role("button", name="聊天工具", exact=True)
        plus.click()
        sheet = page.locator("dialog.ra-composer-sheet")
        expect(sheet).to_be_visible(timeout=5000)
        page.wait_for_timeout(320)

        native_after_close = page.evaluate("""() => {
          const d = document.querySelector('dialog.ra-composer-sheet');
          document.querySelector('[data-tools-close]').click();
          const cs = getComputedStyle(d);
          return {
            openAttr: d.open,
            display: cs.display,
            opacity: cs.opacity,
            animations: d.getAnimations({ subtree: true }).map(a => a.animationName || a.transitionProperty || 'anim'),
          };
        }""")
        _record_step(obs, "nativeExit", native_after_close)
        page.wait_for_timeout(20)
        page.screenshot(path=str(shots / "sheet-after-close.png"))
        page.wait_for_timeout(350)
        native_settled_closed = page.evaluate("() => !document.querySelector('dialog.ra-composer-sheet').open")
        _record_step(obs, "nativeSettledClosed", native_settled_closed)

        # Keyboard + Plus coordination: preserve draft, explicit textarea.blur() before showModal(), keep height continuous.
        textarea = page.locator("textarea[data-chat-input]")
        textarea.fill("保留草稿不被鍵盤吃掉")
        textarea.focus()
        page.evaluate("window.__mockVV.set(510, 0, ['resize'])")
        page.wait_for_timeout(40)

        page.evaluate("""() => {
          const d = document.querySelector('dialog.ra-composer-sheet');
          const ta = document.querySelector('textarea[data-chat-input]');
          window.__sheetCoordSamples = [];
          window.__sheetBlurOrder = [];
          let seq = 0;
          const origBlur = HTMLElement.prototype.blur;
          const origShowModal = HTMLDialogElement.prototype.showModal;
          window.__restoreSheetSpies = () => {
            HTMLElement.prototype.blur = origBlur;
            HTMLDialogElement.prototype.showModal = origShowModal;
          };
          HTMLElement.prototype.blur = function(...args) {
            if (this === ta) {
              window.__sheetBlurOrder.push({
                event: 'textarea.blur',
                seq: ++seq,
                t: Math.round(performance.now() * 100) / 100,
                wasFocused: document.activeElement === ta,
              });
            }
            return origBlur.apply(this, args);
          };
          HTMLDialogElement.prototype.showModal = function(...args) {
            if (this === d) {
              window.__sheetBlurOrder.push({
                event: 'dialog.showModal',
                seq: ++seq,
                t: Math.round(performance.now() * 100) / 100,
                activeWasTextarea: document.activeElement === ta,
                viewportHeight: window.visualViewport.height,
              });
            }
            return origShowModal.apply(this, args);
          };
          const record = () => {
            const r = d.getBoundingClientRect();
            window.__sheetCoordSamples.push({
              t: Math.round(performance.now() * 100) / 100,
              open: d.open,
              toolsHeight: d.style.getPropertyValue('--tools-height'),
              rectHeight: Math.round(r.height * 100) / 100,
              rectTop: Math.round(r.top * 100) / 100,
              rectBottom: Math.round(r.bottom * 100) / 100,
              taFocused: document.activeElement === ta,
            });
          };
          const mo = new MutationObserver(record);
          mo.observe(d, { attributes: true, attributeFilter: ['open', 'style'] });
          window.__sheetCoordActive = true;
          const step = () => {
            record();
            if (window.__sheetCoordActive) requestAnimationFrame(step);
            else mo.disconnect();
          };
          requestAnimationFrame(step);
          document.querySelector('.ra-composer-plus').click();
        }""")
        page.wait_for_timeout(40)
        page.evaluate("window.__mockVV.set(844, 0, ['resize'])")
        expect(page.locator("dialog[open]")).to_be_visible(timeout=1000)
        page.evaluate("window.__mockVV.set(800, 0, ['resize'])")
        page.wait_for_timeout(64)
        page.evaluate("window.__mockVV.set(844, 0, ['resize'])")
        page.wait_for_timeout(320)
        coord_summary = page.evaluate("""() => {
          window.__sheetCoordActive = false;
          if (window.__restoreSheetSpies) window.__restoreSheetSpies();
          const d = document.querySelector('dialog.ra-composer-sheet');
          const ta = document.querySelector('textarea[data-chat-input]');
          const r = d.getBoundingClientRect();
          const openSamples = window.__sheetCoordSamples.filter(s => s.open && s.rectHeight > 0);
          const heights = openSamples.map(s => s.rectHeight);
          const minH = heights.length ? Math.min(...heights) : null;
          const maxH = heights.length ? Math.max(...heights) : null;
          const events = window.__sheetBlurOrder || [];
          const blurCalls = events.filter(e => e.event === 'textarea.blur');
          const showModalCalls = events.filter(e => e.event === 'dialog.showModal');
          const firstBlurSeq = blurCalls.length ? blurCalls[0].seq : null;
          const firstShowModalSeq = showModalCalls.length ? showModalCalls[0].seq : null;
          return {
            opened: openSamples.length > 0,
            sampleCount: openSamples.length,
            minOpenHeightPx: minH,
            maxOpenHeightPx: maxH,
            heightJumpPx: (minH != null && maxH != null) ? Math.round((maxH - minH) * 100) / 100 : null,
            toolsHeightsSeen: Array.from(new Set(openSamples.map(s => s.toolsHeight).filter(Boolean))),
            textareaBlurredAfterOpen: document.activeElement !== ta,
            textareaBlurCallCount: blurCalls.length,
            showModalCallCount: showModalCalls.length,
            viewportHeightAtShowModal: showModalCalls[0]?.viewportHeight,
            firstBlurSeq,
            firstShowModalSeq,
            explicitBlurBeforeShowModal: firstBlurSeq !== null && firstShowModalSeq !== null && firstBlurSeq < firstShowModalSeq,
            blurCallOrder: events.map(e => e.event),
            finalOpen: d.open,
            finalBottomPx: Math.round(r.bottom * 100) / 100,
            finalToolsHeight: d.style.getPropertyValue('--tools-height'),
            draftValue: ta.value,
          };
        }""")
        _record_step(obs, "keyboardCoordination", coord_summary)
        page.screenshot(path=str(shots / "sheet-kbd-stabilized.png"))
        if coord_summary["finalOpen"]:
            page.set_viewport_size({"width": 844, "height": 390})
            page.evaluate("window.__mockVV.set(390, 0, ['resize'])")
            rotation_close_visible = _wait_expect_ok(
                lambda: expect(page.locator("[data-tools-close]")).to_be_in_viewport(ratio=1, timeout=1200)
            )
            _record_step(obs, "rotationCloseVisible", rotation_close_visible)
            page.set_viewport_size({"width": 390, "height": 844})
            page.evaluate("window.__mockVV.set(844, 0, ['resize'])")
            page.locator("[data-tools-close]").click()
            expect(page.locator("dialog.ra-composer-sheet[open]")).to_have_count(0, timeout=1000)
        else:
            rotation_close_visible = False
    finally:
        if obs is not None:
            obs["pageerrors"] = list(errors)
        ctx.close()

    # Part B: Simulated WebKit/Safari without CSS overlay or discrete display transition (CSS.supports + @supports).
    no_overlay_init = MOCK_VV_INIT + """
    (() => {
      const orig = CSS.supports.bind(CSS);
      window.__cssSupportsProbe = { queries: [], atSupportsDisabled: [] };
      CSS.supports = (...args) => {
        const expr = args.map(a => String(a ?? '')).join(' ');
        if (/overlay|transition-behavior|allow-discrete/i.test(expr)) {
          window.__cssSupportsProbe.queries.push(expr);
          return false;
        }
        return orig(...args);
      };
      const stripRules = (ruleList, parent) => {
        if (!ruleList) return;
        for (let i = ruleList.length - 1; i >= 0; i--) {
          const r = ruleList[i];
          if (typeof CSSSupportsRule !== 'undefined' && r instanceof CSSSupportsRule) {
            if (/overlay|transition-behavior|allow-discrete/i.test(r.conditionText || '')) {
              if (!window.__cssSupportsProbe.atSupportsDisabled.includes(r.conditionText)) {
                window.__cssSupportsProbe.atSupportsDisabled.push(r.conditionText);
              }
              parent.deleteRule(i);
              continue;
            }
          }
          if (r && r.cssRules) stripRules(r.cssRules, r);
        }
      };
      window.__disableOverlayAtSupports = () => {
        for (const sheet of Array.from(document.styleSheets || [])) {
          try {
            stripRules(sheet.cssRules, sheet);
          } catch (_) {}
        }
      };
      document.addEventListener('DOMContentLoaded', window.__disableOverlayAtSupports);
    })();
    """
    ctx2, page2 = new_mobile_context(browser, port, on_ws, no_overlay_init)
    page2.on("pageerror", lambda e: errors.append(str(e)))
    try:
        page2.goto(origin, wait_until="domcontentloaded")
        open_session(page2, "會話甲-基準")
        page2.evaluate("window.__disableOverlayAtSupports && window.__disableOverlayAtSupports()")
        page2.emulate_media(reduced_motion="no-preference")
        page2.get_by_role("button", name="聊天工具", exact=True).click()
        expect(page2.locator("dialog.ra-composer-sheet")).to_be_visible(timeout=5000)
        page2.wait_for_timeout(320)

        page2.evaluate("""() => {
          const d = document.querySelector('dialog.ra-composer-sheet');
          const cs0 = getComputedStyle(d);
          window.__exitProbe = {
            initialOpacity: parseFloat(cs0.opacity),
            initialTransform: cs0.transform,
            frames: [],
            active: true,
          };
          const close = d.close;
          d.close = (...args) => {
            window.__exitProbe.hadClosingAtNativeClose = d.hasAttribute('data-closing');
            d.close = close;
            return close.apply(d, args);
          };
          const tick = () => {
            const cs = getComputedStyle(d);
            const r = d.getBoundingClientRect();
            window.__exitProbe.frames.push({
              open: d.open,
              hasDataClosing: d.hasAttribute('data-closing'),
              display: cs.display,
              opacity: parseFloat(cs.opacity),
              transform: cs.transform,
              overlay: cs.overlay || '',
              transitionBehavior: cs.transitionBehavior || '',
              transitionProperty: cs.transitionProperty || '',
              height: Math.round(r.height * 100) / 100,
              animations: d.getAnimations({ subtree: true }).length,
            });
            if (window.__exitProbe.active) requestAnimationFrame(tick);
          };
          document.querySelector('[data-tools-close]').click();
          requestAnimationFrame(tick);
        }""")
        page2.wait_for_timeout(500)
        fallback_exit = page2.evaluate("""() => {
          window.__exitProbe.active = false;
          const d = document.querySelector('dialog.ra-composer-sheet');
          const plus = document.querySelector('.ra-composer-plus');
          const p = window.__exitProbe;
          const probe = window.__cssSupportsProbe || { queries: [], atSupportsDisabled: [] };
          const visibleFrames = p.frames.filter(f => f.open && f.display !== 'none' && f.height > 0);
          const visualChanged = visibleFrames.some(
            f => f.opacity < p.initialOpacity - 0.01 || f.transform !== p.initialTransform
          );
          const nativeOverlayActive = p.frames.some(f =>
            f.transitionBehavior.includes('allow-discrete') && f.transitionProperty.includes('overlay')
          );
          const dataClosingObserved = p.frames.some(f => f.hasDataClosing);
          const capabilityProbed = probe.queries.length > 0 || probe.atSupportsDisabled.length > 0;
          const fallbackPathTaken = (
            visibleFrames.length >= 2 &&
            visualChanged &&
            capabilityProbed && dataClosingObserved && !nativeOverlayActive
          );
          return {
            visibleFramesAfterClick: visibleFrames.length,
            visualChangeObserved: visualChanged,
            cssSupportsUnsupportedQueries: probe.queries,
            atSupportsRulesDisabled: probe.atSupportsDisabled,
            unsupportedCapabilityProbed: capabilityProbed,
            nativeOverlayActiveDuringClose: nativeOverlayActive,
            dataClosingObserved,
            fallbackPathTaken,
            finalOpen: d.open,
            finalHasDataClosing: d.hasAttribute('data-closing'),
            closingClearedBeforeNativeClose: p.hadClosingAtNativeClose === false,
            focusReturnedToPlus: document.activeElement === plus,
            firstFrame: p.frames[0] || null,
          };
        }""")
        _record_step(obs, "fallbackNoOverlayExit", fallback_exit)

        # Reduced motion must close cleanly without blocking, without lingering data-closing, and restore focus.
        page2.emulate_media(reduced_motion="reduce")
        page2.get_by_role("button", name="聊天工具", exact=True).click()
        expect(page2.locator("dialog.ra-composer-sheet")).to_be_visible(timeout=5000)
        reduced_motion_closed_in_click = page2.evaluate("""() => {
          const d = document.querySelector('dialog.ra-composer-sheet');
          window.__rmCloseMs = null;
          const t0 = performance.now();
          const mo = new MutationObserver(() => {
            if (!d.open && window.__rmCloseMs === null) {
              window.__rmCloseMs = Math.round((performance.now() - t0) * 100) / 100;
              mo.disconnect();
            }
          });
          mo.observe(d, { attributes: true, attributeFilter: ['open'] });
          d.querySelector('[data-tools-close]').click();
          return !d.open;
        }""")
        expect(page2.locator("dialog.ra-composer-sheet[open]")).to_have_count(0, timeout=1000)
        reduced_motion = page2.evaluate("""() => {
          const d = document.querySelector('dialog.ra-composer-sheet');
          const plus = document.querySelector('.ra-composer-plus');
          return {
            closed: !d.open,
            hasDataClosing: d.hasAttribute('data-closing'),
            focusReturnedToPlus: document.activeElement === plus,
            inPageCloseMs: window.__rmCloseMs,
          };
        }""")
        reduced_motion["closedInClick"] = reduced_motion_closed_in_click
        _record_step(obs, "reducedMotion", reduced_motion)

        page2.emulate_media(reduced_motion="no-preference")
        animation_failures = {}
        for method, replacement in [("unavailable", "undefined"), ("unsettled", "() => [{ finished: new Promise(() => {}) }]")]:
            page2.wait_for_function("!composerToolsBackPending")
            page2.get_by_role("button", name="聊天工具", exact=True).click()
            expect(page2.locator("dialog[open]")).to_be_visible(timeout=1000)
            page2.evaluate(f"document.querySelector('dialog').getAnimations = {replacement}")
            page2.locator("[data-tools-close]").click()
            expect(page2.locator("dialog[open]")).to_have_count(0, timeout=1000)
            animation_failures[method] = (page2.locator("dialog[data-closing]").count() == 0 and
                                          page2.locator(".ra-composer-plus:focus").count() == 1)
        _record_step(obs, "animationFailureRecovery", animation_failures)
    finally:
        if obs is not None:
            obs["pageerrors"] = list(errors)
        ctx2.close()

    fallback_branch_status = (
        "exercised_pass"
        if (
            fallback_exit["fallbackPathTaken"]
            and not fallback_exit["finalOpen"]
            and not fallback_exit["finalHasDataClosing"]
            and fallback_exit["closingClearedBeforeNativeClose"]
            and fallback_exit["focusReturnedToPlus"]
        )
        else (
            "not-exercised"
            if (not fallback_exit["unsupportedCapabilityProbed"] and fallback_exit["visibleFramesAfterClick"] == 0)
            else "fail"
        )
    )
    fallback_exit["fallbackBranchStatus"] = fallback_branch_status

    failures = []
    if (native_after_close["openAttr"] or native_after_close["display"] == "none" or
        "transform" not in native_after_close["animations"]):
        failures.append(f"native sheet exit did not animate visibly after close: {native_after_close}")
    if not native_settled_closed:
        failures.append("native sheet failed to finish closing")
    if not coord_summary["opened"] or not coord_summary["finalOpen"]:
        failures.append("sheet failed to open/stay open during keyboard blur + viewport restore")
    if not rotation_close_visible:
        failures.append("rotating the open sheet clipped its close control")
    if not coord_summary["explicitBlurBeforeShowModal"]:
        failures.append(
            f"tapping Plus did not explicitly call textarea.blur() before dialog.showModal() "
            f"(order={coord_summary['blurCallOrder']}, activeAfterOpenBlurred={coord_summary['textareaBlurredAfterOpen']})"
        )
    if coord_summary["viewportHeightAtShowModal"] != 844:
        failures.append(f"sheet opened before restored viewport: {coord_summary['viewportHeightAtShowModal']}")
    if coord_summary["heightJumpPx"] is None or coord_summary["heightJumpPx"] > 1.0:
        failures.append(
            f"sheet rect.height jumped {coord_summary['heightJumpPx']}px (>1px) during open/vv restore "
            f"(min={coord_summary['minOpenHeightPx']}, max={coord_summary['maxOpenHeightPx']}, vars={coord_summary['toolsHeightsSeen']})"
        )
    if coord_summary["finalBottomPx"] > 846:
        failures.append(f"sheet finalBottomPx={coord_summary['finalBottomPx']} overflowed viewport")
    if coord_summary["draftValue"] != "保留草稿不被鍵盤吃掉":
        failures.append("draft text lost during keyboard+sheet coordination")
    if fallback_exit["visibleFramesAfterClick"] < 2 or not fallback_exit["visualChangeObserved"]:
        failures.append(
            "non-overlay fallback failed visible exit check "
            f"(visibleFrames={fallback_exit['visibleFramesAfterClick']}, visualChanged={fallback_exit['visualChangeObserved']}, "
            f"fallbackStatus={fallback_branch_status})"
        )
    elif not fallback_exit["fallbackPathTaken"]:
        failures.append("sheet close animated without proving unsupported fallback path was taken")
    if (fallback_exit["finalOpen"] or fallback_exit["finalHasDataClosing"] or
        not fallback_exit["closingClearedBeforeNativeClose"] or not fallback_exit["focusReturnedToPlus"]):
        failures.append(f"non-overlay fallback post-close cleanup failed: {fallback_exit}")
    if not reduced_motion["closedInClick"] or not reduced_motion["closed"] or reduced_motion["hasDataClosing"] or not reduced_motion["focusReturnedToPlus"]:
        failures.append(f"reduced-motion sheet close failed: {reduced_motion}")
    if not all(animation_failures.values()):
        failures.append(f"unavailable or unsettled animations blocked cleanup: {animation_failures}")
    if errors:
        failures.extend(errors)

    unexercised = []
    if fallback_branch_status == "not-exercised":
        unexercised.append("fallbackNoOverlayBranch")

    res = {
        "case": "sheet",
        "classification": "fail" if failures else "pass",
        "simulated": True,
        "unmeasurable": ["real_ios_keyboard_dismiss_timing", "real_safari_top_layer_render"],
        "metrics": {
            "nativeExit": native_after_close,
            "nativeSettledClosed": native_settled_closed,
            "keyboardCoordination": coord_summary,
            "rotationCloseVisible": rotation_close_visible,
            "fallbackNoOverlayExit": fallback_exit,
            "reducedMotion": reduced_motion,
            "animationFailureRecovery": animation_failures,
        },
        "failures": failures,
        "pageerrors": errors,
    }
    if unexercised:
        res["unexercisedBranches"] = unexercised
    return res


def run_streaming_case(browser, origin: str, port: int, shots: Path, obs: dict | None = None) -> dict:
    """Measure auto-follow bottomGap, scrollTop monotonicity, actual send Hz, and disengage."""
    errors = []
    initial_messages = make_messages(24, "串流前文")
    sockets = []

    def on_ws(ws):
        if "/sessions/" in ws.url and "/ws" in ws.url:
            sockets.append(ws)
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": initial_messages}))

    ctx, page = new_mobile_context(browser, port, on_ws)
    page.on("pageerror", lambda e: errors.append(str(e)))
    try:
        page.goto(origin, wait_until="domcontentloaded")
        open_session(page, "會話甲-基準")
        scroller = page.locator("div.app-scroll")
        expect(scroller.get_by_role("list")).to_be_visible()
        box = scroller.bounding_box()
        page.mouse.move(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
        # Establish the scenario's pinned starting state through the scroll handler.
        scroller.evaluate("el => { el.scrollTop = 0; }")
        page.wait_for_function("document.querySelector('div.app-scroll').scrollTop === 0")
        page.mouse.wheel(0, 10000)
        page.wait_for_function("""() => {
          const s = document.querySelector('div.app-scroll');
          return s.scrollHeight > s.clientHeight && s.scrollHeight - s.scrollTop - s.clientHeight <= 2;
        }""")
        page.evaluate("() => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")

        page.evaluate("""() => {
          window.__streamPerf = {
            smoothScrollCalls: 0,
            autoScrollCalls: 0,
            domMutations: 0,
            longTasks: [],
            frames: [],
            scrollSamples: [],
            rafActive: true,
            recording: false,
          };
          const origScrollIntoView = Element.prototype.scrollIntoView;
          Element.prototype.scrollIntoView = function(arg) {
            const behavior = arg && typeof arg === 'object' ? arg.behavior : undefined;
            if (behavior === 'smooth') window.__streamPerf.smoothScrollCalls += 1;
            else window.__streamPerf.autoScrollCalls += 1;
            return origScrollIntoView.apply(this, arguments);
          };
          try {
            const po = new PerformanceObserver((list) => {
              for (const entry of list.getEntries()) {
                window.__streamPerf.longTasks.push(Math.round(entry.duration * 100) / 100);
              }
            });
            po.observe({ entryTypes: ['longtask'] });
          } catch (_) {}
          const listEl = document.querySelector('[role="list"]');
          if (listEl) {
            new MutationObserver(() => { window.__streamPerf.domMutations += 1; }).observe(
              listEl, { childList: true, subtree: true, characterData: true }
            );
          }
          let prev = performance.now();
          function tick(now) {
            if (window.__streamPerf.recording) {
              window.__streamPerf.frames.push(now - prev);
              const s = document.querySelector('div.app-scroll');
              if (s) {
                window.__streamPerf.scrollSamples.push({
                  scrollTop: Math.round(s.scrollTop * 100) / 100,
                  scrollHeight: Math.round(s.scrollHeight * 100) / 100,
                  clientHeight: Math.round(s.clientHeight * 100) / 100,
                  gap: Math.round((s.scrollHeight - s.scrollTop - s.clientHeight) * 100) / 100,
                });
              }
            }
            prev = now;
            if (window.__streamPerf.rafActive) requestAnimationFrame(tick);
          }
          requestAnimationFrame(tick);
        }""")

        ws = sockets[-1]

        def drive_stream(chunks: int, nominal_interval_ms: int, tag: str) -> dict:
            start_snap = page.evaluate("""() => {
              const s = document.querySelector('div.app-scroll');
              window.__streamPerf.smoothScrollCalls = 0;
              window.__streamPerf.autoScrollCalls = 0;
              window.__streamPerf.domMutations = 0;
              window.__streamPerf.longTasks = [];
              window.__streamPerf.frames = [];
              window.__streamPerf.scrollSamples = [];
              window.__streamPerf.recording = true;
              return s ? {
                scrollTop: Math.round(s.scrollTop * 100) / 100,
                scrollHeight: Math.round(s.scrollHeight * 100) / 100,
                clientHeight: Math.round(s.clientHeight * 100) / 100,
              } : null;
            }""")
            ws.send(json.dumps({"type": "status", "value": "THINKING"}))
            ws.send(json.dumps({"type": "status", "value": "STREAMING"}))
            t_send_start = time.perf_counter()
            for i in range(chunks):
                chunk = f"\n- **{tag} 段落 {i + 1}**：`code_{i}` 與測試說明文字。"
                if i % 8 == 0:
                    chunk += "\n```js\nconst x = " + str(i) + ";\n```\n"
                ws.send(json.dumps({"type": "delta", "content": chunk}))
                page.wait_for_timeout(nominal_interval_ms)
            send_elapsed_s = max(time.perf_counter() - t_send_start, 1e-6)
            ws.send(json.dumps({"type": "status", "value": "IDLE"}))
            page.wait_for_timeout(120)
            metrics = page.evaluate("""() => {
              window.__streamPerf.recording = false;
              const s = document.querySelector('div.app-scroll');
              const frames = window.__streamPerf.frames.slice(1);
              const sorted = [...frames].sort((a, b) => a - b);
              const p95 = sorted.length ? sorted[Math.floor(sorted.length * 0.95)] : 0;
              const maxF = sorted.length ? sorted[sorted.length - 1] : 0;
              const lt = window.__streamPerf.longTasks;
              const samples = window.__streamPerf.scrollSamples;
              const gaps = samples.map(x => x.gap).sort((a, b) => a - b);
              let monotonicViolations = 0;
              let heightShrinkAdjustments = 0;
              let minStep = 0;
              for (let i = 1; i < samples.length; i++) {
                const diff = samples[i].scrollTop - samples[i - 1].scrollTop;
                const maxCurr = samples[i].scrollHeight - samples[i].clientHeight;
                const maxPrev = samples[i - 1].scrollHeight - samples[i - 1].clientHeight;
                if (diff < minStep) minStep = diff;
                if (diff < -1.0) {
                  if (maxCurr >= maxPrev - 1.0) {
                    monotonicViolations += 1;
                  } else {
                    heightShrinkAdjustments += 1;
                  }
                }
              }
              return {
                smoothScrollCalls: window.__streamPerf.smoothScrollCalls,
                autoScrollCalls: window.__streamPerf.autoScrollCalls,
                domMutations: window.__streamPerf.domMutations,
                frameCount: frames.length,
                p95FrameMs: Math.round(p95 * 100) / 100,
                maxFrameMs: Math.round(maxF * 100) / 100,
                framesOver33ms: frames.filter(d => d > 33).length,
                longTaskCount: lt.length,
                longTaskTotalMs: Math.round(lt.reduce((a, b) => a + b, 0) * 100) / 100,
                scrollTopEnd: s ? Math.round(s.scrollTop * 100) / 100 : null,
                scrollHeightEnd: s ? Math.round(s.scrollHeight * 100) / 100 : null,
                clientHeight: s ? Math.round(s.clientHeight * 100) / 100 : null,
                finalBottomGapPx: s ? Math.round((s.scrollHeight - s.scrollTop - s.clientHeight) * 100) / 100 : null,
                maxFrameBottomGapPx: gaps.length ? gaps[gaps.length - 1] : null,
                p95FrameBottomGapPx: gaps.length ? gaps[Math.floor(gaps.length * 0.95)] : null,
                framesGapOver2Px: gaps.filter(g => g > 2).length,
                monotonicViolations,
                heightShrinkAdjustments,
                minScrollTopStepPx: Math.round(minStep * 100) / 100,
              };
            }""")
            metrics["nominalIntervalMs"] = nominal_interval_ms
            metrics["chunks"] = chunks
            metrics["actualSendHz"] = round(chunks / send_elapsed_s, 2)
            metrics["actualMeanIntervalMs"] = round((send_elapsed_s * 1000) / chunks, 2)
            metrics["scrollTopDelta"] = round(metrics["scrollTopEnd"] - start_snap["scrollTop"], 2)
            metrics["scrollHeightDelta"] = round(metrics["scrollHeightEnd"] - start_snap["scrollHeight"], 2)
            return metrics

        run_50ms = drive_stream(30, 50, "nominal50ms")
        _record_step(obs, "stream_nominal_50ms_30chunks", run_50ms)
        run_16ms = drive_stream(45, 16, "nominal16ms")
        _record_step(obs, "stream_nominal_16ms_45chunks", run_16ms)
        page.screenshot(path=str(shots / "streaming-end.png"))

        # Subcase: user scrolls up mid-stream -> auto-follow must disengage and stay disengaged.
        ws.send(json.dumps({"type": "status", "value": "THINKING"}))
        ws.send(json.dumps({"type": "status", "value": "STREAMING"}))
        for i in range(5):
            ws.send(json.dumps({"type": "delta", "content": f"前置內容 {i}\n"}))
            page.wait_for_timeout(50)
        pinned_before_scroll_up = scroller.evaluate("el => el.scrollTop")
        box = scroller.bounding_box()
        page.mouse.move(box["x"] + box["width"] / 2, box["y"] + box["height"] / 2)
        page.mouse.wheel(0, -400)
        page.wait_for_timeout(60)
        scroll_up_before = page.evaluate("""() => {
          const s = document.querySelector('div.app-scroll');
          return { scrollTop: s.scrollTop, gap: Math.round((s.scrollHeight - s.scrollTop - s.clientHeight) * 100) / 100 };
        }""")
        for i in range(10):
            ws.send(json.dumps({"type": "delta", "content": f"使用者上捲後新行 {i}\n"}))
            page.wait_for_timeout(50)
        ws.send(json.dumps({"type": "status", "value": "IDLE"}))
        page.wait_for_timeout(80)
        scroll_up_after = page.evaluate("""() => {
          window.__streamPerf.rafActive = false;
          const s = document.querySelector('div.app-scroll');
          return { scrollTop: s.scrollTop, gap: Math.round((s.scrollHeight - s.scrollTop - s.clientHeight) * 100) / 100 };
        }""")
        _record_step(obs, "scrollUpDisengage", {"before": scroll_up_before, "after": scroll_up_after})
    finally:
        if obs is not None:
            obs["pageerrors"] = list(errors)
        ctx.close()

    failures = []
    for label, run in (("nominal_50ms", run_50ms), ("nominal_16ms", run_16ms)):
        failures.extend(evaluate_stream_run_failures(label, run))
    if (scroll_up_before["scrollTop"] >= pinned_before_scroll_up - 5 or
        scroll_up_after["scrollTop"] > scroll_up_before["scrollTop"] + 5 or scroll_up_after["gap"] < 50):
        failures.append(f"user scroll-up did not stay disengaged: before={scroll_up_before}, after={scroll_up_after}")
    if errors:
        failures.extend(errors)

    return {
        "case": "streaming",
        "classification": "fail" if failures else "hypothesis",
        "hypothesisNote": (
            f"WS roundtrip mock delivered ~{run_50ms['actualSendHz']}Hz (nominal 50ms) and "
            f"~{run_16ms['actualSendHz']}Hz (nominal 16ms). Auto-follow settles <=2px with 0 frames >2px and "
            "no proven visible frame defect; in-page >=60Hz burst long-message parseMarkdown cost remains unmeasurable here."
        ),
        "simulated": True,
        "unmeasurable": [
            "in_page_60hz_burst_long_message_parseMarkdown_cost",
            "true_render_fps_and_inp",
        ],
        "metrics": {
            "stream_nominal_50ms_30chunks": run_50ms,
            "stream_nominal_16ms_45chunks": run_16ms,
            "parseMarkdownCost": {
                "status": "unmeasurable",
                "reason": "Mock WS roundtrip runs below 60Hz burst and uses short incremental chunks without parseMarkdown timer.",
            },
            "scrollUpDisengage": {"before": scroll_up_before, "after": scroll_up_after},
        },
        "failures": failures,
        "pageerrors": errors,
    }


def write_case_report(out_dir: Path, payload: dict) -> None:
    """Write human-readable report.md and machine-readable result.json."""
    lines = [
        "# Mobile UI Smoothness Baseline Report",
        "",
        f"- gitHead: `{payload['gitHead']}`",
        f"- staticDir: `{payload['staticDir']}`",
        f"- interrupted: `{payload.get('interrupted', False)}`",
        f"- errorCategory: `{payload.get('errorCategory')}`",
        f"- classification: `{json.dumps(payload['classification'], ensure_ascii=False)}`",
        f"- unexercisedBranches: `{json.dumps(payload['unexercisedBranches'], ensure_ascii=False)}`",
        f"- unmeasurable: `{json.dumps(payload['unmeasurable'], ensure_ascii=False)}`",
        "",
        "## Failures",
    ]
    if payload["failures"]:
        lines.extend(f"- {item}" for item in payload["failures"])
    else:
        lines.append("- (none)")
    if payload["errors"]:
        lines.extend(["", "## Errors"] + [f"- {item}" for item in payload["errors"]])
    (out_dir / "report.md").write_text("\n".join(lines) + "\n", encoding="utf-8")

    exit_code = payload.get("exitCode")
    if exit_code is None:
        exit_code = 130 if payload.get("interrupted") else (1 if (payload["failures"] or payload["errors"]) else 0)
    result_payload = {
        "complete": False,
        "product_enabled": False,
        "harness_complete": (not payload.get("interrupted", False)) and len(payload["errors"]) == 0,
        "interrupted": bool(payload.get("interrupted", False)),
        "errorCategory": payload.get("errorCategory"),
        "gitHead": payload["gitHead"],
        "staticDir": payload["staticDir"],
        "sourceHashes": payload["sourceHashes"],
        "classification": payload["classification"],
        "unexercisedBranches": payload["unexercisedBranches"],
        "unmeasurable": payload["unmeasurable"],
        "failures": payload["failures"],
        "errors": payload["errors"],
        "exitCode": exit_code,
    }
    (out_dir / "result.json").write_text(json.dumps(result_payload, ensure_ascii=False, indent=2), encoding="utf-8")


def _write_case_file(out_dir: Path, name: str, git_head: str, static_dir: Path, source_hashes: dict, res: dict) -> None:
    (out_dir / f"baseline-{name}.json").write_text(
        json.dumps(
            {
                "gitHead": git_head,
                "staticDir": str(static_dir),
                "sourceHashes": source_hashes,
                "case": res,
            },
            ensure_ascii=False,
            indent=2,
        ),
        encoding="utf-8",
    )


def main() -> int:
    parser = argparse.ArgumentParser(description="Mobile UI smoothness baseline & contract runner")
    parser.add_argument("--case", choices=["all", "keyboard", "revisit", "sheet", "streaming"], default="all")
    parser.add_argument("--out", default=None, help="Output directory (defaults to a fresh run-owned temp dir)")
    parser.add_argument("--static-dir", default=None, help="Override static dir (for runtime mutant verification)")
    args = parser.parse_args()

    if args.out:
        out_dir = Path(args.out)
        if out_dir.exists():
            if not out_dir.is_dir():
                print(
                    json.dumps({"error": "out_path_is_not_directory", "outDir": str(out_dir)}, ensure_ascii=False),
                    file=sys.stderr,
                )
                return 2
            if any(out_dir.iterdir()):
                print(
                    json.dumps(
                        {"error": "out_dir_not_empty_refusing_overwrite", "outDir": str(out_dir)},
                        ensure_ascii=False,
                    ),
                    file=sys.stderr,
                )
                return 2
    else:
        out_dir = Path(tempfile.mkdtemp(prefix="mobile-smoothness-out-"))

    out_dir.mkdir(parents=True, exist_ok=True)
    shots = out_dir / "shots"
    shots.mkdir(parents=True, exist_ok=True)
    static_dir = Path(args.static_dir).resolve() if args.static_dir else DEFAULT_STATIC
    selected = ["keyboard", "revisit", "sheet", "streaming"] if args.case == "all" else [args.case]

    git_head = "unknown"
    results = {}
    harness_errors = []
    source_hashes = {}
    interrupted = False
    error_category = None
    case_obs_map = {}
    port = None
    browser_version = None
    browser_closed = False
    server_closed = False

    # Initialize minimal result and summary up front so premature failure/interrupt still leaves valid artifacts.
    initial_payload = {
        "gitHead": git_head,
        "staticDir": str(static_dir),
        "interrupted": False,
        "errorCategory": "in_progress",
        "sourceHashes": source_hashes,
        "classification": {name: "not_run" for name in selected},
        "unexercisedBranches": {},
        "unmeasurable": {},
        "failures": [],
        "errors": [],
        "exitCode": 1,
    }
    write_case_report(out_dir, initial_payload)

    try:
        git_head = subprocess.run(
            ["git", "rev-parse", "HEAD"], cwd=REPO, capture_output=True, text=True, check=True
        ).stdout.strip()

        with tempfile.TemporaryDirectory(prefix="mobile-smoothness-build-") as tmp_str:
            tmp_dir = Path(tmp_str)
            page_html, source_hashes = build_fixture_assets(tmp_dir, static_dir)
            state = {"force_401": False}
            server = QuietThreadingHTTPServer(
                ("127.0.0.1", 0), make_handler(page_html, tmp_dir / "app.bundle.js", static_dir, state)
            )
            thread = threading.Thread(target=server.serve_forever, daemon=True)
            thread.start()
            port = server.server_port
            origin = f"http://127.0.0.1:{port}"
            try:
                with sync_playwright() as p:
                    browser = p.chromium.launch(channel="msedge", headless=True)
                    browser_version = browser.version
                    try:
                        runners = {
                            "keyboard": lambda obs: run_keyboard_case(browser, origin, port, shots, obs),
                            "revisit": lambda obs: run_revisit_case(browser, origin, port, state, shots, obs),
                            "sheet": lambda obs: run_sheet_case(browser, origin, port, shots, obs),
                            "streaming": lambda obs: run_streaming_case(browser, origin, port, shots, obs),
                        }
                        for name in selected:
                            obs = {"stepsCompleted": [], "metrics": {}, "pageerrors": []}
                            case_obs_map[name] = obs
                            res = None
                            try:
                                res = runners[name](obs)
                            except KeyboardInterrupt:
                                interrupted = True
                                error_category = "interrupted"
                                err_msg = "KeyboardInterrupt"
                                harness_errors.append(f"{name}: {err_msg}")
                                res = {
                                    "case": name,
                                    "classification": "interrupted",
                                    "interrupted": True,
                                    "simulated": True,
                                    "stepsCompleted": list(obs["stepsCompleted"]),
                                    "metrics": dict(obs["metrics"]),
                                    "failures": [f"{name}: interrupted by KeyboardInterrupt"],
                                    "error": err_msg,
                                    "pageerrors": list(obs["pageerrors"]),
                                }
                                break
                            except Exception as exc:
                                err_msg = f"{type(exc).__name__}: {exc}"
                                error_category = error_category or "case_harness_error"
                                harness_errors.append(f"{name}: {err_msg}")
                                res = {
                                    "case": name,
                                    "classification": "error",
                                    "simulated": True,
                                    "stepsCompleted": list(obs["stepsCompleted"]),
                                    "metrics": dict(obs["metrics"]),
                                    "failures": [err_msg],
                                    "error": err_msg,
                                    "pageerrors": list(obs["pageerrors"]),
                                }
                            finally:
                                if res is not None:
                                    results[name] = res
                                    _write_case_file(out_dir, name, git_head, static_dir, source_hashes, res)
                    finally:
                        browser.close()
                        browser_closed = True
            finally:
                server.shutdown()
                server.server_close()
                thread.join()
                server_closed = not thread.is_alive()
    except KeyboardInterrupt:
        interrupted = True
        error_category = "interrupted"
        harness_errors.append("KeyboardInterrupt")
    except Exception as exc:
        err_msg = f"fixture_build_error: {type(exc).__name__}: {exc}"
        error_category = error_category or "fixture_build_error"
        harness_errors.append(err_msg)
    finally:
        for name, obs in case_obs_map.items():
            if name not in results:
                res = {
                    "case": name,
                    "classification": "interrupted" if interrupted else "error",
                    "interrupted": interrupted,
                    "simulated": True,
                    "stepsCompleted": list(obs["stepsCompleted"]),
                    "metrics": dict(obs["metrics"]),
                    "failures": ["interrupted by KeyboardInterrupt" if interrupted else "aborted before completion"],
                    "pageerrors": list(obs["pageerrors"]),
                }
                results[name] = res
                _write_case_file(out_dir, name, git_head, static_dir, source_hashes, res)

        all_failures = [f"{name}: {msg}" for name, res in results.items() for msg in res.get("failures", [])]
        unexercised = {
            name: res.get("unexercisedBranches", [])
            for name, res in results.items()
            if res.get("unexercisedBranches")
        }
        unmeasurable = {
            name: res.get("unmeasurable", [])
            for name, res in results.items()
            if res.get("unmeasurable")
        }
        classification = {
            name: (results[name]["classification"] if name in results else "not_run")
            for name in selected
        }
        exit_code = 130 if interrupted else (1 if (all_failures or harness_errors) else 0)
        payload = {
            "gitHead": git_head,
            "staticDir": str(static_dir),
            "interrupted": interrupted,
            "errorCategory": error_category,
            "environment": {
                "viewport": "390x844",
                "hasTouch": True,
                "pointer": "coarse",
                "browser": "msedge-headless",
                "browserVersion": browser_version,
                "pythonVersion": sys.version.split()[0],
                "ownerPid": os.getpid(),
                "loopbackPort": port,
                "browserClosed": browser_closed,
                "serverClosed": server_closed,
                "serviceWorkers": "block",
                "simulated": True,
                "realDevice": "NOT_RUN",
                "realOSKeyboard": "NOT_RUN",
            },
            "sourceHashes": source_hashes,
            "classification": classification,
            "unexercisedBranches": unexercised,
            "unmeasurable": unmeasurable,
            "cases": results,
            "failures": all_failures,
            "errors": harness_errors,
            "exitCode": exit_code,
        }
        out_file = out_dir / ("baseline.json" if args.case == "all" else f"baseline-{args.case}.json")
        if args.case == "all" or interrupted or harness_errors:
            (out_dir / "baseline.json").write_text(json.dumps(payload, ensure_ascii=False, indent=2), encoding="utf-8")
        write_case_report(out_dir, payload)

    print(
        json.dumps(
            {
                "outDir": str(out_dir),
                "outFile": str(out_file),
                "classification": payload["classification"],
                "unexercisedBranches": unexercised,
                "interrupted": interrupted,
                "errorCategory": error_category,
                "failureCount": len(all_failures),
                "errorCount": len(harness_errors),
                "failures": all_failures,
                "errors": harness_errors,
            },
            ensure_ascii=False,
        )
    )
    return exit_code


if __name__ == "__main__":
    sys.exit(main())
