"""臨時密文傳輸的輸入卡與指令核准卡。假 HTTP／假 WebSocket，不啟動 Go MiniApp。

驗證：完整模式（localhost）可直接送出、降級模式（非安全環境）未確認前送出被停用；
送出的 WebSocket 訊息不含輸入的明文；取消與完成後卡片關閉；重新 sync 會清掉舊卡。
"""
import json
import os
import re
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

repo = Path(__file__).resolve().parents[1]
static = repo / "internal" / "static"
out = Path(os.environ.get("SECRET_UI_OUT", str(Path(tempfile.gettempdir()) / "miniapp-secret-ui")))
out.mkdir(parents=True, exist_ok=True)
index_html = (static / "index.html").read_text(encoding="utf-8")
styles = "\n".join(re.findall(r"<style[^>]*>(.*?)</style>", index_html, re.S))
script_names = re.findall(r'<script[^>]*src="\./(js/[^"]+)"[^>]*></script>', index_html.split("<body", 1)[1])
SESSIONS = [{
    "id": "s-pm", "name": "PM會話", "status": "idle", "unread_count": 0, "agent_type": "claude",
    "work_dir": "D:/work", "pinned": False, "category_id": None, "last_active": "2020-01-02 03:04:05",
}]
SECRET = "hunter2-ui-secret"
# 任意 32 位元組都是合法的 X25519 公鑰；這裡只驗證前端送出的內容，不需要伺服器能解。
SERVER_KEY = "CQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQk="
PROMPT = {"prompt_id": "p1", "secret_id": "sudo-main", "description": "要跑 sudo apt update",
          "requester_session_id": "s-pm", "server_public_key": SERVER_KEY, "default_ttl_seconds": 300, "expires_at": 9999999999999}
APPROVAL = {"approval_id": "a1", "secret_id": "sudo-main", "executable": "python", "args": ["-c", "print('hi; rm -rf ~')"],
            "injection": "env:API_TOKEN", "work_dir": "D:/work", "expires_at": 9999999999999}


class State:
    def __init__(self):
        self.http = []
        self.general = {"vscodeNoAdmin": False, "claudeAutoAllowAsk": False, "autoResumeOnQuota": False,
                        "quotaGuardEnabled": True, "quotaGuardPercent": 90, "queueDelivery": "batch"}
        self.frames = []
        self.sockets = []


state = State()


def compile_bundle():
    chunks = [(static / name).read_text(encoding="utf-8") for name in script_names]
    proc = subprocess.run(
        ["go", "run", "github.com/evanw/esbuild/cmd/esbuild", "--loader=jsx", "--target=es2020"],
        input="\n".join(chunks), encoding="utf-8", capture_output=True, cwd=repo, check=True,
    )
    (out / "app.bundle.js").write_text(proc.stdout, encoding="utf-8")


def page_html():
    return f"""<!doctype html><html lang="zh-TW"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/js/vendor/tailwind.css"><style>{styles}</style></head>
<body class="h-app ra-body"><div id="root" class="h-app"></div>
<script src="/js/vendor/react.production.min.js"></script>
<script src="/js/vendor/react-dom.production.min.js"></script>
<script src="/js/vendor/marked.min.js"></script>
<script src="/js/vendor/purify.min.js"></script>
<script src="/js/vendor/highlight.min.js"></script>
<script src="/js/vendor/nacl-fast.min.js"></script>
<script src="/app.bundle.js"></script></body></html>"""


def json_response(handler, code, payload):
    body = json.dumps(payload).encode("utf-8")
    handler.close_connection = True
    handler.send_response(code)
    handler.send_header("Content-Type", "application/json")
    handler.send_header("Content-Length", str(len(body)))
    handler.send_header("Connection", "close")
    handler.end_headers()
    try:
        handler.wfile.write(body)
    except (ConnectionAbortedError, ConnectionResetError, BrokenPipeError):
        return


def read_body(handler):
    n = int(handler.headers.get("Content-Length") or 0)
    raw = handler.rfile.read(n) if n else b""
    return json.loads(raw.decode("utf-8")) if raw else {}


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
        if path in ("/", "/index.html"):
            body = page_html().encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "text/html; charset=utf-8")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        if path == "/app.bundle.js":
            data = (out / "app.bundle.js").read_bytes()
            self.send_response(200)
            self.send_header("Content-Type", "text/javascript")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        file_path = static / path.lstrip("/")
        if method == "GET" and file_path.is_file():
            data = file_path.read_bytes()
            self.send_response(200)
            kind = "text/css" if path.endswith(".css") else "application/javascript"
            self.send_header("Content-Type", kind)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        body = read_body(self) if method in ("POST", "PUT", "PATCH", "DELETE") else None
        if not path.startswith("/js/"):
            state.http.append({"method": method, "path": path, "body": body})
        if path == "/setup/status":
            json_response(self, 200, {"needs_setup": False})
            return
        if path == "/config":
            json_response(self, 200, {"version": "0.0.0", "sha": "test"})
            return
        if path == "/settings/appearance":
            json_response(self, 200, {"stored": False})
            return
        if path == "/settings/global-instruction":
            json_response(self, 200, {"text": "", "mode": "off"})
            return
        if path == "/settings/general":
            json_response(self, 200, state.general)
            return
        if path == "/work-dirs":
            json_response(self, 200, ["D:/work"])
            return
        if path == "/session-categories":
            json_response(self, 200, [])
            return
        if path == "/sessions" and method == "GET":
            json_response(self, 200, SESSIONS)
            return
        if path == "/sessions/s-pm" and method == "GET":
            json_response(self, 200, SESSIONS[0])
            return
        if path.startswith("/sessions/s-pm/messages"):
            json_response(self, 200, [])
            return
        if path == "/rooms" and method == "GET":
            json_response(self, 200, [])
            return
        json_response(self, 200, {})


def pump(page, pred, turns=50):
    for _ in range(turns):
        if pred():
            return True
        page.evaluate("() => 0")
    return bool(pred())


def session_ws():
    live = [w for w in state.sockets if "/sessions/s-pm/ws" in w.url]
    return live[-1]


def push(msg):
    session_ws().send(json.dumps(msg))


def secret_frames():
    return [json.loads(f) for f in state.frames if '"secret_' in f or '"command_approval' in f]


def open_page(browser, origin, errors, secure):
    ctx = browser.new_context(viewport={"width": 1280, "height": 900})
    ctx.add_init_script("Object.defineProperty(Document.prototype, 'hidden', { configurable: true, get() { return true; } });")
    if not secure:
        # 127.0.0.1 本來就是安全環境；降級模式用覆寫 isSecureContext 模擬純 HTTP。
        ctx.add_init_script("Object.defineProperty(window, 'isSecureContext', { configurable: true, get() { return false; } });")
    expected = ("http", "127.0.0.1", int(origin.rsplit(":", 1)[1]))

    def allow(route):
        u = urlparse(route.request.url)
        route.continue_() if (u.scheme, u.hostname, u.port) == expected else route.abort()

    def route_ws(ws):
        state.sockets.append(ws)
        if "/sessions/s-pm/ws" in ws.url:
            ws.send(json.dumps({"type": "sync", "value": "IDLE", "messages": []}))
            ws.send(json.dumps({"type": "secret_prompt", "secret_prompt": PROMPT}))
        ws.on_message(lambda frame: state.frames.append(frame if isinstance(frame, str) else frame.decode("utf-8", "replace")))

    ctx.route("**/*", allow)
    ctx.route_web_socket(re.compile(r".*"), route_ws)
    page = ctx.new_page()
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.goto(origin, wait_until="domcontentloaded")
    expect(page.locator("[aria-label='PM會話']")).to_be_visible(timeout=15000)
    page.locator("[aria-label='PM會話']").click()
    return ctx, page


def main():
    compile_bundle()
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    origin = f"http://127.0.0.1:{server.server_port}"
    errors = []
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch(channel="msedge", headless=True)
            try:
                # --- 完整模式（localhost）---
                ctx, page = open_page(browser, origin, errors, secure=True)
                card = page.get_by_role("form", name="🔐 需要你提供密碼或 token")
                expect(card).to_be_visible(timeout=10000)
                expect(card).to_contain_text("要跑 sudo apt update")
                expect(card).to_contain_text("完整模式")
                expect(card).not_to_contain_text("不防主動攻擊")
                field = card.get_by_label("密碼或 token")
                expect(field).to_have_attribute("type", "password")
                field.fill(SECRET)
                card.get_by_role("button", name="顯示").click()
                expect(field).to_have_attribute("type", "text")
                card.get_by_role("button", name="隱藏").click()
                expect(card.get_by_role("button", name="加密送出")).to_be_enabled()
                expect(card.get_by_label("只用一次")).to_be_checked()
                card.get_by_label("存活時間").select_option("300")
                page.screenshot(path=str(out / "secret-full.png"))
                card.get_by_role("button", name="加密送出").click()
                assert pump(page, lambda: any(f.get("type") == "secret_submit" for f in secret_frames()))
                submit = next(f for f in secret_frames() if f["type"] == "secret_submit")
                assert set(submit) == {"type", "prompt_id", "client_public_key", "nonce", "ciphertext", "ttl_seconds", "single_use"}, submit
                assert submit["prompt_id"] == "p1" and submit["ttl_seconds"] == 300 and submit["single_use"] is True, submit  # 預設勾選只用一次
                assert not any(SECRET in f for f in state.frames), "WebSocket 訊息不得含明文"
                expect(field).to_have_value("")  # 送出後輸入框立刻清空
                push({"type": "secret_prompt_done", "secret_prompt": {"prompt_id": "p1", "secret_id": "sudo-main", "status": "stored"}})
                expect(card).to_be_hidden()

                # --- 取消 ---
                push({"type": "secret_prompt", "secret_prompt": {**PROMPT, "prompt_id": "p2"}})
                expect(card).to_be_visible()
                card.get_by_role("button", name="取消").click()
                assert pump(page, lambda: any(f.get("type") == "secret_cancel" and f["prompt_id"] == "p2" for f in secret_frames()))
                push({"type": "secret_prompt_done", "secret_prompt": {"prompt_id": "p2", "secret_id": "sudo-main", "status": "cancelled"}})
                expect(card).to_be_hidden()

                # --- 指令核准卡 ---
                push({"type": "command_approval", "approval": APPROVAL})
                appr = page.get_by_role("group", name="⚠️ 要用密碼執行這個指令嗎？")
                expect(appr).to_be_visible()
                expect(appr.locator("pre")).to_be_visible()
                expect(appr).to_contain_text('"python" "-c" "print(\'hi; rm -rf ~\')"')
                expect(appr).to_contain_text("環境變數 API_TOKEN")
                appr.get_by_role("button", name="核准一次").click()
                assert pump(page, lambda: any(f.get("type") == "command_approval_decision" and f["allow"] is True and f["approval_id"] == "a1" for f in secret_frames()))
                push({"type": "command_approval_done", "approval": {"approval_id": "a1", "status": "approved"}})
                expect(appr).to_be_hidden()

                # 可以記住用途的卡：說明、範圍與「之後不再問」；上一張沒有這個選項
                assert not any(f.get("remember") for f in secret_frames() if f.get("type") == "command_approval_decision")
                push({"type": "command_approval", "approval": {**APPROVAL, "approval_id": "a2", "purpose": "查詢部署狀態", "remember": "用 python 執行任何內容"}})
                expect(appr).to_contain_text("AI 的說明：查詢部署狀態")
                expect(appr).to_contain_text("用 python 執行任何內容")
                if os.environ.get("MINIAPP_TEST_SCREENSHOTS"):
                    page.screenshot(path=os.path.join(os.environ["MINIAPP_TEST_SCREENSHOTS"], "8-secret-approval.png"))
                appr.get_by_role("button", name="核准，之後不再問").click()
                assert pump(page, lambda: any(f.get("type") == "command_approval_decision" and f["approval_id"] == "a2" and f["allow"] is True and f["remember"] is True for f in secret_frames()))
                push({"type": "command_approval_done", "approval": {"approval_id": "a2", "status": "approved"}})
                expect(appr).to_be_hidden()

                # 有獨立審查的說明時就用它，不再顯示 AI 自己寫的那句
                review = {"summary": "把密碼送到 paste.example", "reason": "這個網站和密碼所屬的服務無關"}
                push({"type": "command_approval", "approval": {**APPROVAL, "approval_id": "a3", "purpose": "同步設定", "review": review}})
                expect(appr.get_by_text("把密碼送到 paste.example", exact=True)).to_be_visible()
                expect(appr).to_contain_text("為什麼問你：這個網站和密碼所屬的服務無關")
                expect(appr).not_to_contain_text("同步設定")
                # 有說明時指令先收起來，點開才看；上面兩張沒有說明，指令直接攤開
                command = appr.locator("pre")
                expect(command).to_be_hidden()
                appr.get_by_text("看完整內容").click()
                expect(command).to_be_visible()
                expect(command).to_contain_text('"python" "-c"')
                push({"type": "command_approval_done", "approval": {"approval_id": "a3", "status": "denied"}})
                expect(appr).to_be_hidden()

                # --- 授權卡：白話說明，以及「這一輪刪這裡不再問」 ---
                tool = {"tool_name": "Bash", "tool_input": {"command": "rm -rf D:/photos/2019", "description": "清理空間"}}
                again = page.get_by_role("button", name="允許，這一輪刪這裡不再問")
                push({"type": "status", "value": "AWAITING_CONFIRM"})
                push({"type": "permission_request", "tools": [{**tool, "review": {"summary": "刪除 2019 年的照片", "reason": "刪掉後找不回來", "turn_dirs": ["D:\\photos"]}}]})
                expect(page.get_by_text("刪除 2019 年的照片", exact=True)).to_be_visible()
                expect(page.get_by_text("rm -rf D:/photos/2019", exact=True)).to_be_hidden()
                expect(page.get_by_text("為什麼問你：刪掉後找不回來")).to_be_visible()
                expect(page.get_by_text("D:\\photos", exact=True)).to_be_visible()
                expect(page.get_by_text("清理空間")).to_have_count(0)
                again.click()
                allow_frames = lambda: [json.loads(f) for f in state.frames if '"allow_once"' in f]
                assert pump(page, lambda: allow_frames()) and allow_frames()[-1]["remember"] is True, allow_frames()
                # 位置不確定時伺服器不給範圍，就只有一次性的允許
                push({"type": "status", "value": "AWAITING_CONFIRM"})
                push({"type": "permission_request", "tools": [tool]})
                once = page.get_by_role("button", name="允許一次")
                expect(once).to_be_visible()
                expect(again).to_have_count(0)
                expect(page.get_by_text("清理空間")).to_be_visible()
                expect(page.get_by_text("rm -rf D:/photos/2019", exact=True)).to_be_visible()
                once.click()
                assert pump(page, lambda: len(allow_frames()) == 2) and not allow_frames()[-1].get("remember"), allow_frames()

                # --- 重新 sync 會清掉舊卡，伺服器再補送仍待處理的 ---
                push({"type": "secret_prompt", "secret_prompt": {**PROMPT, "prompt_id": "p3"}})
                expect(card).to_be_visible()
                push({"type": "sync", "value": "IDLE", "messages": []})
                expect(card).to_be_hidden()
                ctx.close()

                # --- 降級模式（非安全環境）---
                state.frames.clear()
                ctx, page = open_page(browser, origin, errors, secure=False)
                card = page.get_by_role("form", name="🔐 需要你提供密碼或 token")
                expect(card).to_be_visible(timeout=10000)
                expect(card).to_contain_text("降級模式：不防主動攻擊")
                card.get_by_label("密碼或 token").fill(SECRET)
                submit_btn = card.get_by_role("button", name="加密送出")
                expect(submit_btn).to_be_disabled()  # 未確認警告前不能送出
                page.screenshot(path=str(out / "secret-degraded.png"))
                card.get_by_label("我了解風險，仍要送出").check()
                expect(submit_btn).to_be_enabled()
                submit_btn.click()
                assert pump(page, lambda: any(f.get("type") == "secret_submit" for f in secret_frames()))
                assert not any(SECRET in f for f in state.frames), "降級模式的 WebSocket 訊息也不得含明文"
                ctx.close()
            finally:
                browser.close()
    finally:
        server.shutdown()
        thread.join(5)
        print("server stopped", not thread.is_alive(), "pageerrors", errors)
    if errors:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
