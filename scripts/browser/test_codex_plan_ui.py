"""隔離瀏覽器驗證真實 ChatView、composer 與 QuestionCard；WebSocket 使用合成資料。"""

import json
import os
import re
import subprocess
import sys
import threading
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[2]
STATIC = ROOT / "internal/static"
VENDOR = STATIC / "js/vendor"

STUBS = """
const {useState,useRef,useCallback,useMemo,useEffect,useLayoutEffect,useId,useReducer}=React;
const isTelegram=false,isGuestMode=false,SHARE_TOKEN_FROM_URL='',isTMA=false;
const AGENT_LABEL={claude:'Claude',codex:'Codex'},SESSION_STATE_LABEL={IDLE:'閒置',AWAITING_INPUT:'等待回答'};
function apiFetch(url,opts){return fetch(url,opts)}
function parseMarkdown(text){return text||''}
function wsURL(id){return 'ws://'+location.host+'/sessions/'+id+'/ws'}
function useMediaQuery(query){return matchMedia(query).matches}
function useShareRemaining(){return null}
function useLongPress(){return ()=>({})}
function readComposerFiles(){return Promise.resolve([])}
function writeComposerFiles(){return Promise.resolve()}
function restoreComposerFiles(a){return a}
function socketPayloadError(){return ''}
function expandMentionPrompt(text){return text}
function workDirGroupShortLabel(){return 'fixture'}
function filterMentionSessions(){return []}
function mentionQueryAtCursor(){return null}
function readGuestAuth(){return {token:'fixture'}}
function sessionStateChipClass(){return ''}
function sessionStateIsRunning(){return false}
function ensureTelegramSession(){return Promise.resolve('')}
"""
BOOT = """
const root=ReactDOM.createRoot(document.getElementById('host'));
window.mount=(agentType='codex',guest=false)=>{
 const session={id:agentType+(guest?'_guest':''),name:'規劃測試',agent_type:agentType,permission_mode:'default',input_mode:'agent',codex_mode:'exec',work_dir:'fixture'};
 root.render(<ChatView key={session.id} session={session} guest={guest?{role:'editor',mode:'live',nickname:'訪客'}:null} onBack={()=>{}}/>);
};
window.mount();
"""

QUESTION = {
    "native": True, "request_id": "fixture-q",
    "questions": [
        {"question_id": "pick", "question": "選一個方案", "options": [{"label": "先讀規格"}]},
        {"question_id": "other", "question": "選定驗證方式", "isOther": True,
         "options": [{"label": "使用預設"}]},
        {"question_id": "secret", "question": "輸入機密測試值", "isSecret": True, "options": None},
    ],
}


def check(out):
    out.mkdir(parents=True, exist_ok=True)
    index = (STATIC / "index.html").read_text(encoding="utf-8")
    files = re.findall(r'data-presets="react-classic" src="\./js/(.*?)"', index)
    files = [f for f in files if not f.startswith(("setup/", "app.js", "core/core.js"))]
    source = "\n".join((STUBS, *((STATIC / "js" / f).read_text(encoding="utf-8") for f in files), BOOT))
    compiled = subprocess.run(
        ["go", "run", "github.com/evanw/esbuild/cmd/esbuild", "--loader=jsx", "--target=es2020"],
        input=source, encoding="utf-8", stdout=subprocess.PIPE, check=True, cwd=ROOT, timeout=60,
    ).stdout
    styles = "\n".join(re.findall(r"<style[^>]*>(.*?)</style>", index, re.S))
    page_html = f"""<!doctype html><html lang="zh-TW"><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="stylesheet" href="/tailwind.css"><style>{styles}
html,body,#host{{height:100%;margin:0}}</style><div id="host"></div>
<script src="/react.production.min.js"></script><script src="/react-dom.production.min.js"></script>
<script src="/fixture.js"></script></html>"""

    class Handler(SimpleHTTPRequestHandler):
        def do_GET(self):
            if self.path in ("/", "/fixture.js"):
                body = (page_html if self.path == "/" else compiled).encode()
                self.send_response(200)
                self.send_header("Content-Type", "text/html; charset=utf-8" if self.path == "/" else "text/javascript; charset=utf-8")
                self.end_headers()
                self.wfile.write(body)
                return
            if self.path.startswith(("/sessions", "/model-options")):
                body = b"[]"
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(body)
                return
            super().do_GET()

    with ThreadingHTTPServer(("127.0.0.1", 0), partial(Handler, directory=VENDOR)) as server:
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        base = f"http://127.0.0.1:{server.server_port}"
        try:
            with sync_playwright() as p, p.firefox.launch() as browser:
                for width in (1280, 390):
                    with browser.new_context(viewport={"width": width, "height": 900 if width == 1280 else 844},
                                             service_workers="block", reduced_motion="reduce") as context:
                        exercise(context, base, out, width)
        finally:
            server.shutdown()
            thread.join()
    print("PASS Firefox 1280/390，聊天控制、原生卡、鍵盤、錯誤解鎖與重連")


def exercise(context, base, out, width):
    page = context.new_page()
    page.set_default_timeout(7000)
    errors, sockets, sent = [], [], []
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.route("**/*", lambda route: route.continue_() if route.request.url.startswith(base + "/") else route.abort())
    page.route_web_socket("**/*", lambda ws: connect(ws) if ws.url.startswith(base.replace("http:", "ws:") + "/") else ws.close())
    state = {"mode": "exec", "status": "IDLE", "question": None}

    def connect(ws):
        sockets.append(ws)
        ws.on_message(lambda raw: sent.append(json.loads(raw)))
        ws.send(json.dumps({"type": "sync", "value": state["status"], "codex_mode": state["mode"], "input_mode": "agent", "queue": []}))
        if state["question"]:
            ws.send(json.dumps({"type": "question_request", "question": state["question"]}))

    def emit(**msg):
        sockets[-1].send(json.dumps(msg))

    def mode_button():
        return page.get_by_role("button", name="Codex 執行模式", exact=True)

    def choose(mode):
        if width == 1280:
            page.get_by_role("combobox", name="Codex 執行模式").select_option(mode)
        else:
            if not page.get_by_role("dialog", name="聊天工具").is_visible():
                page.get_by_role("button", name="聊天工具").click()
            mode_button().click()
            page.get_by_role("radio", name="Plan 問答" if mode == "questions" else "一般執行", exact=(mode == "exec")).click()

    page.goto(base)
    for _ in range(30):
        if sockets or errors:
            break
        page.wait_for_timeout(100)
    assert sockets, f"socket did not start: {errors}"
    preferred = os.environ.get("CODEX_PLAN_UI_PHASE", "all")
    if preferred != "card":
        choose("questions")
        ask = sent[-1]
        assert ask["type"] == "set_codex_mode" and ask["mode"] == "questions"
        target = page.get_by_role("combobox", name="Codex 執行模式") if width == 1280 else mode_button()
        expect(target).to_be_disabled()
        if width == 1280:
            expect(target).to_have_value("exec")
        else:
            expect(target).to_contain_text("一般執行")
        emit(type="error", request_id=ask["request_id"], code="busy", content="請先完成目前任務")
        expect(target).to_be_enabled()
        choose("questions")
        state["mode"] = "questions"
        emit(type="codex_mode_changed", request_id=sent[-1]["request_id"], value="questions", codex_mode="questions")
        expect(target).to_be_enabled()
        if width == 1280:
            expect(target).to_have_value("questions")
        else:
            expect(target).to_contain_text("Plan 問答")
        page.screenshot(path=out / f"mode-{width}.png")
        if width == 390:
            page.keyboard.press("Escape")
            expect(page.get_by_role("dialog", name="聊天工具")).to_have_count(0)
        emit(type="queue_update", queue=[{"id": 20, "content": "等待執行"}], queue_paused=False)
        if width == 390:
            page.get_by_role("button", name="聊天工具").click()
        expect(target).to_be_disabled()
        if width == 390:
            page.keyboard.press("Escape")
        emit(type="queue_update", queue=[], queue_paused=False)

    if preferred != "mode":
        state.update(status="AWAITING_INPUT", question=QUESTION)
        emit(type="status", value="AWAITING_INPUT")
        emit(type="question_request", question=QUESTION)
        card = page.get_by_role("form", name="需要你的回答")
        expect(card).to_be_visible()
        expect(page.get_by_role("button", name="中斷", exact=True)).to_be_visible()
        expect(card.get_by_label("其他回答")).to_have_count(1)
        card.get_by_role("radio", name="先讀規格").check()
        card.get_by_role("radio", name="使用預設").check()
        card.get_by_label("其他回答").fill("檢查差異")
        expect(card.get_by_role("radio", name="使用預設")).not_to_be_checked()
        secret = card.get_by_label("機密回答")
        expect(secret).to_have_attribute("type", "password")
        page.screenshot(path=out / f"question-{width}.png")
        secret.fill("SYNTHETIC_UI_SECRET")
        secret.press("Enter")
        button = card.get_by_role("button", name="送出中…")
        expect(button).to_be_disabled()
        assert sent[-1]["type"] == "question_answer" and sent[-1]["request_id"] == "fixture-q"
        assert sent[-1]["answers"] == [
            {"question_id": "pick", "selected": ["先讀規格"], "text": ""},
            {"question_id": "other", "selected": [], "text": "檢查差異"},
            {"question_id": "secret", "selected": [], "text": "SYNTHETIC_UI_SECRET"},
        ]
        emit(type="question_error", request_id="fixture-q", content="請確認後重試")
        expect(card.get_by_role("alert")).to_have_text("請確認後重試")
        expect(card.get_by_role("button", name="送出回答")).to_be_enabled()
        sockets[-1].close()
        expect(secret).to_have_value("")
        assert "SYNTHETIC_UI_SECRET" not in json.dumps(context.storage_state(indexed_db=True))
        assert "SYNTHETIC_UI_SECRET" not in page.evaluate("JSON.stringify(sessionStorage)")
        assert "SYNTHETIC_UI_SECRET" not in page.content()
        state["question"] = None
        state["status"] = "AWAITING_CONFIRM"
        emit(type="status", value="AWAITING_CONFIRM")
        emit(type="question_resolved", request_id="fixture-q")
        emit(type="permission_request", tools=[{"tool_name": "Read", "tool_input": {"file_path": "fixture.txt"}}])
        expect(page.get_by_role("region", name="需要授權", exact=True)).to_be_visible()
        expect(card).to_have_count(0)
        state["question"] = {**QUESTION, "native": False, "request_id": "claude-q", "questions": [
            {"question": "Claude 選擇", "options": [{"label": "Alpha"}, {"label": "Beta"}], "multiSelect": True}
        ]}
        page.evaluate("mount('claude')")
        expect(page.get_by_role("checkbox", name="Alpha")).to_be_visible()
        expect(page.get_by_label("其他回答（可補充）")).to_be_visible()
        expect(page.get_by_role("combobox", name="Codex 執行模式")).to_have_count(0)
        state["question"] = QUESTION
        page.evaluate("mount('codex', true)")
        expect(page.get_by_role("form", name="需要你的回答")).to_have_count(0)
        expect(page.get_by_role("combobox", name="Codex 執行模式")).to_have_count(0)
    assert not errors, errors
    print(f"PASS {width}px")


if __name__ == "__main__":
    check(Path(sys.argv[1]))
