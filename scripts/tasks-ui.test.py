"""任務模式畫面：假回應、四種寬度、觸控目標，以及沒有任務模式時畫面不變。

執行：python scripts/tasks-ui.test.py
需要 Playwright 與 Chrome／Chromium。不啟動 Go 伺服器。
"""
import json
import os
import re
import subprocess
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

repo = Path(__file__).resolve().parents[1]
static = repo / "internal" / "static"
index_html = (static / "index.html").read_text(encoding="utf-8")
styles = "\n".join(re.findall(r"<style[^>]*>(.*?)</style>", index_html, re.S))
script_names = re.findall(r'<script[^>]*src="\./(js/[^"]+)"[^>]*></script>', index_html.split("<body", 1)[1])
bundle_js = ""
TASKS_MODE = False
TASKS_LIVE = None

SESSION = {
    "id": "s1", "name": "任務會話", "status": "idle", "unread_count": 0,
    "agent_type": "claude", "work_dir": "/tmp/app", "git_branch": "",
    "permission_mode": "default", "model": "", "effort": "",
    "pinned": False, "category_id": None, "last_active": "2026-12-22 08:00:00",
}
MANAGER = {
    "id": "s-pm", "name": "總管", "status": "idle", "unread_count": 0,
    "agent_type": "claude", "work_dir": "/tmp/app", "git_branch": "",
    "permission_mode": "default", "model": "opus", "effort": "",
    "pinned": False, "category_id": None, "last_active": "2026-12-22 08:00:00",
}
WORKROOM = {
    "id": "rw", "name": "舊工作室", "created_at": "2026-12-22T08:00:00Z",
    "member_count": 1, "status": "idle", "member_ids": ["s-room"],
}
TASK_ROOM = {
    "id": "r1", "name": "任務空間", "created_at": "2026-12-22T08:00:00Z",
    "member_count": 1, "status": "awaiting_confirm", "member_ids": ["s-pm"], "mode": "tasks",
    "needs_you": 1, "unread": 1, "pm_id": "s-pm",
}
TASKS = [
    {
        "id": "t-run", "room_id": "r1", "parent_id": "", "title": "執行中的長標題不能撐破側欄或任務列",
        "goal": "保持一行", "phase": "active", "state": "running", "stop_reason": "",
        "session_id": "s1", "agent_type": "claude", "agent_profile": "", "model": "", "effort": "",
        "permission_mode": "default", "work_dir": "/tmp/app", "parallel_ok": False,
        "unread_count": 0, "revision": 2, "created_at": "2026-12-22T08:00:00Z",
        "started_at": "", "ended_at": "", "result_text": "",
        "agents": [{"session_id": "s1", "agent_type": "claude", "model": "sonnet", "joined_at": "2026-12-22T08:00:00Z", "status": "running"}],
    },
    {
        "id": "t-need", "room_id": "r1", "parent_id": "", "title": "等你批准",
        "goal": "回答問題", "phase": "active", "state": "needs_you", "stop_reason": "",
        "session_id": "s1", "agent_type": "claude", "agent_profile": "", "model": "opus", "effort": "",
        "permission_mode": "default", "work_dir": "/tmp/app", "parallel_ok": False,
        "unread_count": 1, "revision": 3, "created_at": "2026-12-22T08:01:00Z",
        "started_at": "", "ended_at": "", "result_text": "",
        "agents": [{"session_id": "s1", "agent_type": "claude", "model": "opus", "joined_at": "2026-12-22T08:01:00Z", "status": "awaiting_confirm"}],
    },
    {
        "id": "t-done", "room_id": "r1", "parent_id": "", "title": "已完成的任務",
        "goal": "", "phase": "done", "state": "done", "stop_reason": "",
        "session_id": "s1", "agent_type": "codex", "agent_profile": "", "model": "", "effort": "",
        "permission_mode": "default", "work_dir": "/tmp/app", "parallel_ok": False,
        "unread_count": 0, "revision": 4, "created_at": "2026-12-22T07:00:00Z",
        "started_at": "", "ended_at": "", "result_text": "好了",
        "agents": [{"session_id": "s0", "agent_type": "codex", "model": "", "joined_at": "2026-12-22T07:00:00Z", "left_at": "2026-12-22T08:00:00Z"}],
    },
]
SYNC = {"type": "sync", "value": "IDLE", "messages": [], "model": {"display_text": "預設"}, "quota": {"display_text": ""}}


def compile_bundle():
    chunks = [(static / name).read_text(encoding="utf-8") for name in script_names]
    proc = subprocess.run(
        ["go", "run", "github.com/evanw/esbuild/cmd/esbuild", "--loader=jsx", "--target=es2020"],
        input="\n".join(chunks), encoding="utf-8", capture_output=True, cwd=repo, check=True,
    )
    return proc.stdout


def page_html():
    return f"""<!doctype html><html lang="zh-TW" data-theme="dark"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<link rel="stylesheet" href="/js/vendor/fonts.css">
<link rel="stylesheet" href="/js/vendor/tailwind.css">
<style>{styles}</style></head>
<body class="h-app ra-body">
<div id="root" class="h-app"></div>
<script src="/js/vendor/react.production.min.js"></script>
<script src="/js/vendor/react-dom.production.min.js"></script>
<script src="/js/vendor/marked.min.js"></script>
<script src="/js/vendor/purify.min.js"></script>
<script src="/js/vendor/highlight.min.js"></script>
<script src="/app.bundle.js"></script>
</body></html>"""


def json_response(handler, code, payload):
    body = json.dumps(payload).encode("utf-8")
    handler.send_response(code)
    handler.send_header("Content-Type", "application/json")
    handler.send_header("Content-Length", str(len(body)))
    handler.end_headers()
    handler.wfile.write(body)


def live_tasks():
    return TASKS_LIVE if TASKS_LIVE is not None else TASKS


def task_detail(task_id):
    task = next((item for item in live_tasks() if item["id"] == task_id), None)
    if task is None:
        return None
    agents = [
        {"session_id": "s1", "agent_type": task["agent_type"], "model": task["model"], "reason": "start",
         "joined_at": "2026-12-22T08:00:00Z", "left_at": ""},
        {"session_id": "s0", "agent_type": "codex", "model": "", "reason": "switch",
         "joined_at": "2026-12-22T07:00:00Z", "left_at": "2026-12-22T08:00:00Z"},
    ]
    return {**task, "agents": agents, "session": SESSION, "result_text": task.get("result_text", "")}


class Handler(BaseHTTPRequestHandler):
    def log_message(self, fmt, *args):
        return

    def do_GET(self):
        self.serve()

    def do_POST(self):
        self.serve()

    def do_PATCH(self):
        self.serve()

    def do_DELETE(self):
        self.serve()

    def serve(self):
        global TASKS_LIVE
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
            data = bundle_js.encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "text/javascript")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        file_path = static / path.lstrip("/")
        if method == "GET" and file_path.is_file():
            data = file_path.read_bytes()
            kind = "text/css" if path.endswith(".css") else "application/javascript"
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
            json_response(self, 200, {"version": "0.0.0", "sha": "test"})
            return
        if path == "/settings/appearance":
            json_response(self, 200, {"stored": False})
            return
        if path == "/desktop-update/status":
            json_response(self, 200, {"enabled": False})
            return
        if path == "/rooms" and method == "GET":
            json_response(self, 200, [TASK_ROOM, WORKROOM] if TASKS_MODE else [WORKROOM])
            return
        if path == "/rooms/rw" and method == "GET":
            json_response(self, 200, {
                "id": "rw", "name": "舊工作室", "created_at": WORKROOM["created_at"],
                "members": [{"session_id": "s-room", "role": "pm", "position": 0, "session_name": "PM",
                             "agent_type": "claude", "status": "idle", "queue_length": 0, "queue_paused": False}],
                "pm_id": "s-room",
            })
            return
        if path == "/rooms/rw/timeline":
            json_response(self, 200, {"messages": [], "has_more": False, "next_cursor": ""})
            return
        if path == "/rooms/r1" and method == "GET":
            json_response(self, 200, {
                **TASK_ROOM,
                "members": [{"session_id": "s-pm", "role": "pm", "position": 0, "session_name": "總管",
                             "agent_type": "claude", "status": "idle", "queue_length": 0, "queue_paused": False}],
                "task_defaults": {"work_dir": "/tmp/app"},
                "manager_session": MANAGER,
            })
            return
        if path == "/rooms/r1/tasks" and method == "GET":
            tasks = live_tasks()
            needs_you = sum(1 for item in tasks if item.get("state") == "needs_you")
            json_response(self, 200, {"tasks": tasks, "needs_you": needs_you, "unread": needs_you})
            return
        if path == "/rooms/r1/tasks" and method == "POST":
            json_response(self, 201, task_detail("t-need"))
            return
        if re.fullmatch(r"/tasks/[^/]+", path) and method == "GET":
            detail = task_detail(path.rsplit("/", 1)[1])
            if detail is None:
                json_response(self, 404, {"error": "找不到任務"})
                return
            json_response(self, 200, detail)
            return
        if re.fullmatch(r"/tasks/[^/]+/(cancel|done|reopen)", path) and method == "POST":
            task_id, action = path.split("/")[2], path.rsplit("/", 1)[1]
            updated = []
            current = None
            for item in live_tasks():
                row = dict(item)
                if row["id"] == task_id:
                    if action == "done":
                        row["phase"], row["state"] = "done", "done"
                    elif action == "cancel":
                        row["phase"], row["state"] = "stopped", "stopped"
                    elif action == "reopen":
                        row["phase"], row["state"] = "queued", "queued"
                    row["revision"] = int(row.get("revision") or 0) + 1
                    current = row
                updated.append(row)
            TASKS_LIVE = updated
            json_response(self, 200, task_detail(task_id) if current is None else {**task_detail(task_id), **current})
            return
        if re.fullmatch(r"/tasks/[^/]+", path) and method == "DELETE":
            task_id = path.rsplit("/", 1)[1]
            TASKS_LIVE = [item for item in live_tasks() if item["id"] != task_id]
            self.send_response(204)
            self.end_headers()
            return
        if path == "/work-dirs":
            json_response(self, 200, ["/tmp/app"])
            return
        if path.startswith("/model-options/"):
            json_response(self, 200, [])
            return
        if path == "/sessions" and method == "GET":
            json_response(self, 200, [])
            return
        if path == "/session-categories":
            json_response(self, 200, [])
            return
        if path.endswith("/messages") and method == "GET":
            json_response(self, 200, [])
            return
        if re.fullmatch(r"/sessions/[^/]+/git/status", path):
            json_response(self, 200, {"is_repo": False})
            return
        json_response(self, 404, {"error": "missing"})


MEASURE = """() => {
  const overflow = document.documentElement.scrollWidth - document.documentElement.clientWidth;
  const buttons = [...document.querySelectorAll('.task-header button, .task-list button, [data-task-list] button, .task-members button, .task-side-pane button, dialog.ra-dialog-room button')]
    .filter((el) => {
      const r = el.getBoundingClientRect();
      const cs = getComputedStyle(el);
      return r.width >= 1 && r.height >= 1 && cs.visibility !== 'hidden' && cs.display !== 'none';
    })
    .map((el) => {
      const r = el.getBoundingClientRect();
      return { name: el.getAttribute('aria-label') || el.textContent.trim(), width: r.width, height: r.height };
    });
  return { overflow, buttons, width: innerWidth };
}"""


def launch_browser(playwright):
    for kwargs in ({"channel": "chrome"}, {"channel": "msedge"}, {}):
        try:
            return playwright.chromium.launch(headless=True, **kwargs)
        except Exception:
            continue
    raise RuntimeError("找不到可用的 Chrome／Chromium")


def open_app(page, origin):
    page.goto(origin, wait_until="domcontentloaded")
    expect(page.get_by_role("heading", name="工作室")).to_be_visible(timeout=15000)


def attach_sockets(ctx, events):
    def on_ws(ws):
        if "/events" in ws.url:
            events.append(ws)
            ws.on_close(lambda: events.remove(ws) if ws in events else None)
        elif "/sessions/" in ws.url:
            ws.send(json.dumps(SYNC))
    ctx.route_web_socket(re.compile(r".*"), on_ws)


def wait_events(page, events):
    for _ in range(50):
        if events:
            # 窄螢幕進出任務空間時 SessionView 會重掛。部分 Playwright／瀏覽器組合不會把舊連線的 close 送到測試。
            return events[-1]
        page.wait_for_timeout(100)
    raise AssertionError("/events 尚未連上")


def assert_task_layout(page, width):
    screen_width = page.locator("[data-task-screen='r1']").evaluate("el => el.clientWidth")
    expect(page.locator(".task-drawer")).to_have_count(0)
    expect(page.locator("section[aria-label='工作室'] [data-task-list]")).to_have_count(0)
    if screen_width < 960:
        expect(page.get_by_role("button", name="開啟主題與成員")).to_be_visible()
        expect(page.locator(".task-members")).to_be_hidden()
        page.get_by_role("button", name="開啟主題與成員").click()
        expect(page.locator(".task-members-pane.is-open")).to_be_visible()
        expect(page.locator("[data-task-list='r1']")).to_be_visible()
        expect(page.locator(".task-members")).to_contain_text("總管")
        # 窄螢幕成員預設收合，把高度留給任務清單。
        expect(page.get_by_role("button", name="先前的成員 1")).to_be_hidden()
        page.locator(".task-members button[aria-expanded]").first.click()
        expect(page.get_by_role("button", name="先前的成員 1")).to_be_visible()
        page.get_by_role("button", name="關閉主題與成員").first.click()
    else:
        expect(page.locator(".task-members")).to_be_visible()
        expect(page.locator("[data-task-list='r1']")).to_be_visible()
        expect(page.get_by_role("button", name="先前的成員 1")).to_be_visible()
        expect(page.get_by_role("button", name="開啟主題與成員")).to_have_count(0)
        expect(page.locator(".task-members")).to_contain_text("總管")
    main_width = page.locator(".task-main").evaluate("el => el.clientWidth")
    assert main_width >= 280, f"width {width}: 聊天區太窄 {main_width}（主區 {screen_width}）"
    return screen_width


def assert_no_overflow(page, label, require_touch=False):
    measured = page.evaluate(MEASURE)
    assert measured["overflow"] <= 1, f"{label}: 水平溢出 {measured['overflow']}"
    if not require_touch:
        return
    small = [b for b in measured["buttons"] if b["width"] + 0.5 < 44 or b["height"] + 0.5 < 44]
    assert not small, f"{label}: 觸控目標小於 44px: {small}"


def main():
    global bundle_js, TASKS_MODE, TASKS_LIVE

    bundle_js = compile_bundle()
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    origin = f"http://127.0.0.1:{server.server_port}"
    errors = []
    try:
        with sync_playwright() as p:
            browser = launch_browser(p)
            try:
                TASKS_MODE = False
                for width, height in ((390, 844), (1280, 800)):
                    ctx = browser.new_context(viewport={"width": width, "height": height})
                    events = []
                    attach_sockets(ctx, events)
                    page = ctx.new_page()
                    page.on("pageerror", lambda err, w=width: errors.append(f"{w}: {err}"))
                    open_app(page, origin)
                    expect(page.get_by_text("舊工作室")).to_be_visible()
                    expect(page.locator("[data-task-list]")).to_have_count(0)
                    expect(page.locator("[data-task-screen]")).to_have_count(0)
                    page.locator("button.room-list-open", has_text="舊工作室").click()
                    expect(page.locator(".room-screen")).to_be_visible(timeout=10000)
                    expect(page.locator(".room-screen h1")).to_contain_text("舊工作室")
                    expect(page.locator("[data-task-screen]")).to_have_count(0)
                    expect(page.locator(".task-screen")).to_have_count(0)
                    if width < 1024:
                        expect(page.locator("section[aria-label='工作室']")).to_have_count(0)
                    ctx.close()

                TASKS_MODE = True
                widths = (
                    (320, 640, True), (390, 844, True), (960, 800, False),
                    (1024, 800, False), (1100, 800, False), (1240, 800, False), (1280, 800, False),
                )
                for width, height, touch in widths:
                    TASKS_LIVE = [dict(item) for item in TASKS]
                    ctx = browser.new_context(
                        viewport={"width": width, "height": height},
                        has_touch=touch, is_mobile=touch,
                    )
                    events = []
                    attach_sockets(ctx, events)
                    page = ctx.new_page()
                    page.on("pageerror", lambda err, w=width: errors.append(f"{w}: {err}"))
                    if touch:
                        page.context.new_cdp_session(page).send("Emulation.setEmulatedMedia", {
                            "media": "screen",
                            "features": [
                                {"name": "pointer", "value": "coarse"},
                                {"name": "hover", "value": "none"},
                                {"name": "any-pointer", "value": "coarse"},
                            ],
                        })
                    open_app(page, origin)
                    expect(page.locator("section[aria-label='工作室'] [data-task-list]")).to_have_count(0)
                    expect(page.get_by_text("總管", exact=True)).to_have_count(0)
                    expect(page.locator("button.room-list-open", has_text="任務空間")).to_contain_text("等你")
                    page.locator("button.room-list-open", has_text="任務空間").click()
                    expect(page.locator("[data-task-screen='r1']")).to_be_visible(timeout=10000)
                    expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                    title_box = page.locator(".task-screen h1").bounding_box()
                    assert title_box and title_box["width"] >= 72, f"width {width}: 任務標題被擠得太窄 {title_box}"
                    wait_events(page, events)
                    screen_width = assert_task_layout(page, width)
                    if screen_width >= 960:
                        expect(page.get_by_text("已完成的任務")).to_have_count(0)
                        page.locator("[data-task-list='r1'] .task-list-item", has_text="執行中的長標題").click()
                        current = page.locator("[data-task-list='r1'] .task-list-item[aria-current='true']")
                        expect(current).to_contain_text("執行中的長標題")
                    else:
                        page.get_by_role("button", name="開啟主題與成員").click()
                        page.locator(".task-members-pane .task-list-item", has_text="執行中的長標題").click()
                        expect(page.locator(".task-members-pane.is-open")).to_have_count(0)
                    expect(page.locator(".task-screen h1")).to_contain_text("執行中的長標題")
                    if screen_width >= 960:
                        page.locator(".task-members button", has_text="執行中的長標題").click()
                        expect(page.locator(".task-screen h1")).to_contain_text("執行中的長標題")
                    expect(page.get_by_role("button", name="停止", exact=True)).to_be_visible()
                    expect(page.get_by_role("button", name="完成", exact=True)).to_be_visible()
                    if width >= 1024:
                        page.locator("button.room-list-open", has_text="任務空間").click()
                    else:
                        page.locator("[data-task-screen='r1']").get_by_role("button", name="任務空間", exact=True).click()
                    expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                    if screen_width >= 960:
                        page.locator("[data-task-list='r1'] .task-list-item", has_text="執行中的長標題").click()
                    else:
                        page.get_by_role("button", name="開啟主題與成員").click()
                        page.locator(".task-members-pane .task-list-item", has_text="執行中的長標題").click()
                    expect(page.locator(".task-screen h1")).to_contain_text("執行中的長標題")
                    page.locator("[data-task-screen='r1']").get_by_role("button", name="新增主題", exact=True).click()
                    dialog = page.locator("dialog.ra-dialog-room")
                    expect(dialog).to_be_visible()
                    expect(dialog.get_by_label("標題")).to_be_visible()
                    expect(dialog.get_by_label("目標")).to_be_visible()
                    page.keyboard.press("Escape")
                    expect(dialog).to_have_count(0)
                    # 窄螢幕頂列只留主要動作，接續收在「⋯」裡。
                    screen = page.locator("[data-task-screen='r1']")
                    direct = screen.get_by_role("button", name="另開相關主題")
                    if direct.count():
                        direct.click()
                    else:
                        screen.locator("button[aria-haspopup='menu'][aria-label^='更多操作']").first.click()
                        page.get_by_role("menuitem", name="另開相關主題").click()
                    expect(dialog).to_be_visible()
                    expect(dialog.get_by_role("heading", name="另開相關主題")).to_be_visible()
                    expect(dialog.get_by_text("不複製對話")).to_be_visible()
                    expect(dialog.get_by_label("標題")).to_have_value("")
                    page.keyboard.press("Escape")
                    expect(dialog).to_have_count(0)
                    if width in (390, 1280):
                        if screen_width < 960:
                            page.get_by_role("button", name="開啟主題與成員").click()
                        page.get_by_role("button", name="同時執行上限").click()
                        settings = page.locator("dialog.ra-dialog-settings")
                        expect(settings).to_be_visible()
                        expect(settings.locator("#task-mode-settings")).to_be_visible()
                        expect(settings.locator("#task-global-limit")).to_be_visible()
                        expect(settings.locator("#task-per-agent-limit")).to_be_visible()
                        closer = settings.get_by_role("button", name="關閉設定")
                        if closer.count() == 0:
                            closer = settings.get_by_role("button", name="關閉", exact=True)
                        closer.click()
                        expect(settings).to_have_count(0)
                    assert_no_overflow(page, f"width {width}", require_touch=touch)
                    ctx.close()

                TASKS_LIVE = [dict(item) for item in TASKS]
                ctx = browser.new_context(viewport={"width": 390, "height": 844}, has_touch=True, is_mobile=True)
                events = []
                attach_sockets(ctx, events)
                page = ctx.new_page()
                page.on("pageerror", lambda err: errors.append(f"tasks_changed: {err}"))
                page.context.new_cdp_session(page).send("Emulation.setEmulatedMedia", {
                    "media": "screen",
                    "features": [
                        {"name": "pointer", "value": "coarse"},
                        {"name": "hover", "value": "none"},
                        {"name": "any-pointer", "value": "coarse"},
                    ],
                })
                open_app(page, origin)
                page.locator("button.room-list-open", has_text="任務空間").click()
                expect(page.locator("[data-task-screen='r1']")).to_be_visible(timeout=10000)
                expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                page.get_by_role("button", name="開啟主題與成員").click()
                page.locator(".task-members-pane .task-list-item", has_text="等你批准").click()
                expect(page.locator(".task-screen h1")).to_contain_text("等你批准")
                ws = wait_events(page, events)
                TASKS_LIVE[1]["title"] = "已更新的任務"
                TASKS_LIVE[1]["state"] = "running"
                ws.send(json.dumps({"type": "tasks_changed", "room_id": "r1", "task_id": "t-need"}))
                expect(page.locator(".task-screen h1")).to_contain_text("已更新的任務")
                expect(page.locator(".task-screen")).to_contain_text("執行中")
                page.locator("[data-task-screen='r1']").get_by_role("button", name="任務空間", exact=True).click()
                expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                ctx.close()

                TASKS_LIVE = [dict(item) for item in TASKS] + [{
                    "id": "t-result", "room_id": "r1", "parent_id": "", "title": "有結果的任務",
                    "goal": "", "phase": "active", "state": "result", "stop_reason": "",
                    "session_id": "s1", "agent_type": "claude", "agent_profile": "", "model": "", "effort": "",
                    "permission_mode": "default", "work_dir": "/tmp/app", "parallel_ok": False,
                    "unread_count": 0, "revision": 5, "created_at": "2026-12-22T08:02:00Z",
                    "started_at": "", "ended_at": "", "result_text": "做完了",
                    "agents": [{"session_id": "s1", "agent_type": "claude", "model": "", "joined_at": "2026-12-22T08:02:00Z", "status": "idle"}],
                }]
                ctx = browser.new_context(viewport={"width": 1280, "height": 800})
                events = []
                attach_sockets(ctx, events)
                page = ctx.new_page()
                page.on("pageerror", lambda err: errors.append(f"done-delete: {err}"))
                open_app(page, origin)
                page.locator("button.room-list-open", has_text="任務空間").click()
                expect(page.locator("[data-task-screen='r1']")).to_be_visible(timeout=10000)
                expect(page.get_by_role("button", name="標記完成：有結果的任務")).to_be_visible()
                page.get_by_role("button", name="標記完成：有結果的任務").click()
                expect(page.get_by_role("button", name="已結束 2")).to_be_visible()
                page.get_by_role("status").get_by_role("button", name="復原").click()
                expect(page.get_by_role("button", name="已結束 1")).to_be_visible()
                page.get_by_role("button", name="更多操作：執行中的長標題不能撐破側欄或任務列").click()
                menu = page.get_by_role("menu", name="主題操作")
                expect(menu.get_by_role("menuitem", name="完成")).to_be_visible()
                expect(menu.get_by_role("menuitem", name="停止")).to_be_visible()
                expect(menu.get_by_role("menuitem", name="刪除")).to_be_visible()
                expect(menu.get_by_role("menuitem", name="重新打開")).to_have_count(0)
                menu.get_by_role("menuitem", name="刪除").click()
                confirm = page.locator("dialog.ra-dialog-confirm")
                expect(confirm).to_be_visible()
                expect(confirm).to_contain_text("主題和對話會刪除")
                expect(confirm).to_contain_text("5 秒內可以復原")
                expect(confirm).to_contain_text("資料夾裡的檔案不會動")
                expect(confirm).to_contain_text("會先停止再刪除")
                confirm.get_by_role("button", name="取消").click()
                expect(confirm).to_have_count(0)
                page.locator("[data-task-list='r1'] .task-list-item", has_text="執行中的長標題").click()
                expect(page.locator(".task-screen h1")).to_contain_text("執行中的長標題")
                page.locator("[data-task-screen='r1'] header").get_by_role("button", name="更多操作：執行中的長標題不能撐破側欄或任務列").click()
                page.get_by_role("menu", name="主題操作").get_by_role("menuitem", name="刪除").click()
                confirm = page.locator("dialog.ra-dialog-confirm")
                expect(confirm).to_be_visible()
                confirm.get_by_role("button", name="確認刪除").click()
                expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                expect(page.locator("[data-task-list='r1']")).not_to_contain_text("執行中的長標題")
                page.locator("[data-task-list='r1'] .task-list-item", has_text="等你批准").click()
                expect(page.locator(".task-screen h1")).to_contain_text("等你批准")
                TASKS_LIVE = [item for item in TASKS_LIVE if item["id"] != "t-need"]
                wait_events(page, events).send(json.dumps({"type": "tasks_changed", "room_id": "r1", "task_id": "t-need"}))
                expect(page.locator(".task-screen h1")).to_contain_text("任務空間")
                expect(page.locator(".task-screen")).not_to_contain_text("找不到主題")
                ctx.close()
            finally:
                browser.close()
    finally:
        server.shutdown()
        TASKS_LIVE = None
    if errors:
        raise SystemExit("page errors: " + "; ".join(errors))
    print("tasks-ui layout checks passed")


if __name__ == "__main__":
    main()
