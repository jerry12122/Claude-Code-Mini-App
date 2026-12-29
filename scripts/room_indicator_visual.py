"""視覺與真 DOM 驗證：Desktop (1280px)、Narrow (390px) 與 Reduced Motion 下的 RoomMessageBubble 輸出指示器截圖與幾何檢查。
"""
import json
import os
import subprocess
import threading
import time
from http.server import HTTPServer, SimpleHTTPRequestHandler
from pathlib import Path
from playwright.sync_api import sync_playwright

REPO = Path(__file__).resolve().parent.parent
STATIC_ROOT = REPO / "internal" / "static" / "js"
OUT_DIR = Path("D:/Temp/miniapp-output-indicator-20261125/implementation/ui")
EVIDENCE_DIR = Path("D:/Temp/miniapp-output-indicator-20261125/implementation/evidence")
OUT_DIR.mkdir(parents=True, exist_ok=True)
EVIDENCE_DIR.mkdir(parents=True, exist_ok=True)

CHROME_PATH = r"C:\Program Files\Google\Chrome\Application\chrome.exe"

FILES = [
    "hooks/messageRows.js",
    "hooks/rooms.js",
    "core/skin.js", "hooks/useSkin.js", "ui/icons.js", "ui/uiAtoms.js",
    "chat/AttachmentCards.js",
    "session/RoomMessageBubble.js",
]

# 1. 用 esbuild 編譯 bundle
source_code = "\n".join((STATIC_ROOT / f).read_text(encoding="utf-8") for f in FILES)
proc = subprocess.run(
    ["go", "run", "github.com/evanw/esbuild/cmd/esbuild", "--loader=jsx", "--target=es2020"],
    input=source_code,
    capture_output=True,
    text=True,
    cwd=str(REPO),
)
if proc.returncode != 0:
    raise RuntimeError(f"esbuild failed: {proc.stderr}")
bundle_js = proc.stdout

STUBS_JS = """
const {useState, useRef, useCallback, useMemo, useEffect, useLayoutEffect, useId, useReducer} = React;
var isTelegram=false, isGuestMode=false, SHARE_TOKEN_FROM_URL='';
var AGENT_LABEL = window.AGENT_LABEL || { claude: 'Claude', codex: 'Codex', cursor: 'Cursor' };
function showToast(message, opts) {}
function copyText(text) { return Promise.resolve(true); }
function parseMarkdown(text, opts) {
  if (!text) return '';
  return '<p>' + String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;') + '</p>';
}
function apiFetch(url, opts) { return fetch(url, opts); }
function useMediaQuery() { return false; }
function useLongPress() { return () => ({}); }
"""

HTML_TEMPLATE = f"""<!doctype html>
<html lang="zh-TW">
<head>
  <meta charset="utf-8">
  <link rel="stylesheet" href="/vendor/tailwind.css">
  <style>
    @keyframes streaming-dots {{ 0%, 100% {{ opacity: 0.35; }} 50% {{ opacity: 1; }} }}
    .streaming-tail {{
      display: inline-block;
      margin-left: 0.1em;
      letter-spacing: 0.02em;
      color: oklch(0.75 0.14 275);
    }}
    @media (prefers-reduced-motion: no-preference) {{ .streaming-tail {{ animation: streaming-dots 1s ease-in-out infinite; }} }}
    @keyframes pulse-dot {{ 0%, 80%, 100% {{ opacity: 0.2; }} 40% {{ opacity: 1; }} }}
    .dot {{ display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: oklch(0.62 0.19 275); margin: 0 2px; }}
    @media (prefers-reduced-motion: no-preference) {{ .dot {{ animation: pulse-dot 1.2s infinite; }} }}
    .dot:nth-child(2) {{ animation-delay: 0.2s; }}
    .dot:nth-child(3) {{ animation-delay: 0.4s; }}

    body {{ margin: 0; padding: 20px; background: #0c0a09; color: #f5f5f5; font-family: ui-sans-serif, system-ui, -apple-system, sans-serif; }}
    .card-wrap {{ margin-bottom: 20px; padding: 14px; border: 1px solid #292524; border-radius: 10px; background: #141210; }}
  </style>
</head>
<body>
  <div id="mount"></div>
  <script src="/vendor/react.production.min.js"></script>
  <script src="/vendor/react-dom.production.min.js"></script>
  <script>{STUBS_JS}</script>
  <script src="/bundle.js"></script>
  <script>
    window.testCases = [
      {{ id: 'case1_pending_empty', name: '1. 正常 pending 空內容（文字三點 streaming-tail）', message: {{ id: 1, role: 'claude', agent_type: 'claude', text: '', status: 'pending', created_at: '2026-11-25 15:00:00' }} }},
      {{ id: 'case2_pending_with_text', name: '2. 正常 pending 串流中正文（文字三點 streaming-tail）', message: {{ id: 2, role: 'claude', agent_type: 'claude', text: '正在處理中，請稍候...', status: 'pending', created_at: '2026-11-25 15:00:01' }} }},
      {{ id: 'case3_done_with_text', name: '3. 完成訊息正文（無 tail，無 dot）', message: {{ id: 3, role: 'claude', agent_type: 'claude', text: '分析完成，以下是完整規劃方案。', status: 'done', created_at: '2026-11-25 15:00:02' }} }},
      {{ id: 'case4_pure_attachment', name: '4. 純附件訊息（非異常，無 tail，無 dot）', message: {{ id: 4, role: 'claude', agent_type: 'claude', text: '', status: 'done', attachments: [{{ name: 'architecture-diagram.png', type: 'image/png' }}], created_at: '2026-11-25 15:00:03' }} }},
      {{ id: 'case5_interrupted', name: '5. 中斷訊息（標示已中斷，不永轉，無 tail，無 dot）', message: {{ id: 5, role: 'claude', agent_type: 'claude', text: '回覆生成中途發生服務重啟...', status: 'interrupted', created_at: '2026-11-25 15:00:04' }} }},
      {{ id: 'case6_abnormal_fallback', name: '6. 既有非正常 fallback（無內容、無附件、非 pending、非中斷 -> 3 顆 dot）', message: {{ id: 6, role: 'claude', agent_type: 'claude', text: '', status: '', created_at: '2026-11-25 15:00:05' }} }}
    ];

    function VisualHarness() {{
      return React.createElement('div', {{ className: 'max-w-4xl mx-auto' }},
        React.createElement('h1', {{ className: 'text-xl font-bold mb-4 text-violet-300' }}, 'RoomMessageBubble 輸出指示器 6 大情境真機驗證'),
        window.testCases.map(tc => React.createElement('div', {{ key: tc.id, id: tc.id, className: 'card-wrap' }},
          React.createElement('div', {{ className: 'text-xs font-semibold text-stone-400 mb-2' }}, tc.name),
          React.createElement(RoomMessageBubble, {{ m: tc.message, expanded: false, onPreview: () => {{}} }})
        ))
      );
    }}

    const root = ReactDOM.createRoot(document.getElementById('mount'));
    root.render(React.createElement(VisualHarness));
    window.__READY__ = true;
  </script>
</body>
</html>
"""

class CustomHandler(SimpleHTTPRequestHandler):
    def log_message(self, format, *args):
        pass  # 靜音 HTTP 日誌

    def do_GET(self):
        if self.path == "/":
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.end_headers()
            self.wfile.write(HTML_TEMPLATE.encode("utf-8"))
            return
        if self.path == "/bundle.js":
            self.send_response(200)
            self.send_header("Content-Type", "application/javascript; charset=utf-8")
            self.end_headers()
            self.wfile.write(bundle_js.encode("utf-8"))
            return
        if self.path.startswith("/vendor/"):
            rel = self.path[len("/vendor/"):]
            file_path = STATIC_ROOT / "vendor" / rel
            if file_path.exists():
                self.send_response(200)
                content_type = "text/css" if rel.endswith(".css") else "application/javascript"
                self.send_header("Content-Type", content_type)
                self.end_headers()
                self.wfile.write(file_path.read_bytes())
                return
        self.send_response(404)
        self.end_headers()

def run():
    server = HTTPServer(("127.0.0.1", 0), CustomHandler)
    port = server.server_address[1]
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    url = f"http://127.0.0.1:{port}/"

    with sync_playwright() as p:
        browser = p.chromium.launch(executable_path=CHROME_PATH, headless=True)

        # 1. 桌面版 1280x900
        context_desktop = browser.new_context(viewport={"width": 1280, "height": 900})
        page_desktop = context_desktop.new_page()
        page_desktop.goto(url)
        page_desktop.wait_for_function("window.__READY__ === true")
        time.sleep(0.2)
        desktop_png = OUT_DIR / "desktop-indicators.png"
        page_desktop.screenshot(path=str(desktop_png), full_page=True)

        # 收集指標
        metrics = page_desktop.evaluate("""() => {
          const res = {};
          for (const tc of window.testCases) {
            const el = document.getElementById(tc.id);
            const rect = el.getBoundingClientRect();
            const tails = el.querySelectorAll('.streaming-tail');
            const dots = el.querySelectorAll('.dot');
            const interrupted = el.textContent.includes('已中斷');
            res[tc.id] = {
              tailCount: tails.length,
              dotCount: dots.length,
              hasInterruptedText: interrupted,
              rect: { width: Math.round(rect.width), height: Math.round(rect.height) },
              scrollWidth: el.scrollWidth,
              clientWidth: el.clientWidth,
              isClipped: el.scrollWidth > el.clientWidth + 2
            };
          }
          return res;
        }""")

        # 2. 窄螢幕 390x844 (Mobile)
        context_narrow = browser.new_context(viewport={"width": 390, "height": 844})
        page_narrow = context_narrow.new_page()
        page_narrow.goto(url)
        page_narrow.wait_for_function("window.__READY__ === true")
        time.sleep(0.2)
        narrow_png = OUT_DIR / "narrow-indicators.png"
        page_narrow.screenshot(path=str(narrow_png), full_page=True)

        narrow_metrics = page_narrow.evaluate("""() => {
          const res = {};
          for (const tc of window.testCases) {
            const el = document.getElementById(tc.id);
            const rect = el.getBoundingClientRect();
            res[tc.id] = {
              rect: { width: Math.round(rect.width), height: Math.round(rect.height) },
              scrollWidth: el.scrollWidth,
              clientWidth: el.clientWidth,
              isClipped: el.scrollWidth > el.clientWidth + 2
            };
          }
          return res;
        }""")

        # 3. Reduced Motion
        context_reduced = browser.new_context(
            viewport={"width": 1280, "height": 900},
            reduced_motion="reduce"
        )
        page_reduced = context_reduced.new_page()
        page_reduced.goto(url)
        page_reduced.wait_for_function("window.__READY__ === true")
        time.sleep(0.2)
        reduced_png = OUT_DIR / "reduced-motion.png"
        page_reduced.screenshot(path=str(reduced_png), full_page=True)

        reduced_styles = page_reduced.evaluate("""() => {
          const tail = document.querySelector('.streaming-tail');
          const dot = document.querySelector('.dot');
          return {
            tailAnimation: tail ? getComputedStyle(tail).animationName : 'none',
            dotAnimation: dot ? getComputedStyle(dot).animationName : 'none'
          };
        }""")

        browser.close()

    result = {
        "success": True,
        "desktop_metrics": metrics,
        "narrow_metrics": narrow_metrics,
        "reduced_motion": reduced_styles,
        "screenshots": {
            "desktop": str(desktop_png),
            "narrow": str(narrow_png),
            "reduced_motion": str(reduced_png),
        }
    }

    # 驗證斷言
    assert metrics["case1_pending_empty"]["tailCount"] == 1, "case1 must have 1 streaming-tail"
    assert metrics["case1_pending_empty"]["dotCount"] == 0, "case1 must have 0 dot"
    assert metrics["case2_pending_with_text"]["tailCount"] == 1, "case2 must have 1 streaming-tail"
    assert metrics["case2_pending_with_text"]["dotCount"] == 0, "case2 must have 0 dot"
    assert metrics["case3_done_with_text"]["tailCount"] == 0, "case3 must have 0 tail"
    assert metrics["case3_done_with_text"]["dotCount"] == 0, "case3 must have 0 dot"
    assert metrics["case4_pure_attachment"]["tailCount"] == 0, "case4 must have 0 tail"
    assert metrics["case4_pure_attachment"]["dotCount"] == 0, "case4 must have 0 dot"
    assert metrics["case5_interrupted"]["hasInterruptedText"] is True, "case5 must show interrupted"
    assert metrics["case5_interrupted"]["tailCount"] == 0, "case5 must have 0 tail"
    assert metrics["case5_interrupted"]["dotCount"] == 0, "case5 must have 0 dot"
    assert metrics["case6_abnormal_fallback"]["tailCount"] == 0, "case6 must have 0 tail"
    assert metrics["case6_abnormal_fallback"]["dotCount"] == 3, "case6 must have 3 dots"

    # 驗證無裁切
    for cid, m in narrow_metrics.items():
        assert not m["isClipped"], f"{cid} must not be clipped on narrow screen"

    # 驗證 reduced motion
    assert reduced_styles["tailAnimation"] == "none", "streaming-tail animation must be none under reduced motion"
    assert reduced_styles["dotAnimation"] == "none", "dot animation must be none under reduced motion"

    evidence_file = EVIDENCE_DIR / "visual-verification.json"
    evidence_file.write_text(json.dumps(result, indent=2, ensure_ascii=False), encoding="utf-8")
    print(f"VISUAL VERIFICATION PASSED! Evidence saved to {evidence_file}")

if __name__ == "__main__":
    run()
