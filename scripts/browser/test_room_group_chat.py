"""以合成 SQLite 訊息走真實時間軸投影、瀏覽器與已驗證的房間入口。"""
import base64
import json
import os
from pathlib import Path
import sqlite3
from uuid import uuid4

import pytest
from playwright.sync_api import expect

from test_room_member_filter import _make_room, _send_input
from test_room_queue_edit import PNG_B64, _upload
from test_workroom_polish import _open

OUT = Path(os.environ.get("ROOM_GROUP_CHAT_OUT", "test-results/room-group-chat"))
REPORT = (
    "Running tests\n\n" + "檢查完整清單與操作紀錄。\n\n" * 44
    + "\x60\x60\x60js\n// ## 交付摘要\nconst verified = 2;\n\x60\x60\x60\n\n"
    + "## 最後交付摘要\n\n桌面與手機驗證通過，交付操作紀錄與測試附件。"
)
END = "桌面與手機驗證通過，交付操作紀錄與測試附件。"


@pytest.fixture
def group_chat(page, login, app):
    page.set_viewport_size({"width": 1280, "height": 900})
    page.emulate_media(reduced_motion="reduce")
    name = "介面驗證工作室 " + uuid4().hex[:4]
    ids, card = _make_room(page, login, name)
    attachment = _upload(page, {"pm": ids["a"]})
    database = Path(app["root"]) / "app.db"
    with sqlite3.connect(database) as db:
        db.executemany("UPDATE sessions SET name = ?, agent_type = ? WHERE id = ?", [
            ("小安", "codex", ids["pm"]), ("小林", "kiro", ids["a"]), ("小葉", "codex", ids["b"]),
        ])
        def msg(session, role, text, author="", source="", attachments=()):
            return db.execute(
                "INSERT INTO messages(session_id, role, content, status, author, source_session_id, attachment_ids) "
                "VALUES (?,?,?,'done',?,?,?)",
                (ids[session], role, text, author, source, json.dumps(attachments)),
            ).lastrowid

        own = "room-user:" + ids["room"]
        report = "room-report:" + ids["room"]
        first = msg("pm", "user", "這輪先驗證桌面與手機的操作。", own)
        second = msg("pm", "user", "請也確認附件可以開啟。", own)
        pm = msg("pm", "claude", "收到，我會分開安排兩項驗證。")
        job = db.execute(
            "INSERT INTO room_jobs(room_id,pm_id,worker_id,title,task_text,worker_name_snapshot,outcome,reported) "
            "VALUES (?,?,?,?,?,?,'done',1)",
            (ids["room"], ids["pm"], ids["a"], "版面與附件", "逐項確認版面與附件。", "小林"),
        ).lastrowid
        start = msg("a", "user", "逐項確認版面與附件。", f"room-job:{job}")
        worker = msg("a", "claude", "我先檢查窄版。")
        worker_again = msg("a", "claude", "附件打開正常。")
        long = msg("a", "claude", REPORT, attachments=[attachment])
        done = msg("pm", "user", f"派工 #{job}｜版面與附件｜已完成｜執行者：小林\n\n{REPORT}", report, ids["a"])
        fail = msg("pm", "user", "派工 #402｜失敗節點驗證｜執行失敗｜執行者：小葉\n\n回歸失敗詳情，請查看錯誤紀錄。", report, ids["b"])
        other = msg("b", "claude", "我會查失敗的節點。\n錯誤已留存。\n稍後補原因。\n你可以先看附件。")
        unknown = msg("pm", "user", "派工 #403｜摘要缺漏對照｜已完成｜執行者：小葉\n\nRunning tests\n\n" + "原始進度保留。\n" * 80 + "\n\x60\x60\x60text\n## 交付摘要\n範例程式碼內文。\n\x60\x60\x60", report, ids["b"])
        legacy = msg("pm", "user", "派工 #404｜舊回報｜已完成\n\n舊結果仍可查。", report)

    screen = _open(page, card, name)
    timeline = screen.locator(".room-timeline")
    rows = {key: timeline.locator(f'[data-room-msg-id="{value}"]') for key, value in
            dict(first=first, second=second, pm=pm, start=start, worker=worker,
                 worker_again=worker_again, long=long, done=done, fail=fail, other=other,
                 unknown=unknown, legacy=legacy).items()}
    expect(rows["legacy"]).to_be_visible()
    return database, ids, screen, timeline, rows


def test_room_group_chat_presentation(page, group_chat):
    _, _, screen, timeline, rows = group_chat
    expect(rows["first"].get_by_text("你", exact=True)).to_be_visible()
    expect(rows["second"].get_by_text("你", exact=True)).to_be_hidden()
    for key, name in (("pm", "小安"), ("worker", "小林"), ("other", "小葉")):
        expect(rows[key].get_by_text(name, exact=True)).to_be_visible()
        expect(rows[key]).to_have_attribute("data-align", "left")
    expect(rows["worker_again"].get_by_text("小林", exact=True)).to_be_hidden()
    expect(rows["pm"].get_by_text("PM", exact=True)).to_be_visible()
    expect(rows["first"]).to_have_attribute("data-align", "right")
    expect(rows["other"].get_by_text("你可以先看附件。", exact=False)).to_be_visible()
    expect(rows["other"].locator("summary")).to_have_count(0)
    expected_ids = [row.get_attribute("data-room-msg-id") for row in rows.values()]
    assert timeline.locator("[data-room-msg-id]").evaluate_all("(nodes) => nodes.map(n => n.dataset.roomMsgId)") == expected_ids
    for key in ("first", "second", "pm", "worker", "worker_again", "long", "other"):
        expect(rows[key].locator("time")).to_be_visible()
    for key, status in (("start", "派工"), ("fail", "執行失敗")):
        expect(rows[key].locator("summary")).to_contain_text(status)
    expect(rows["done"].get_by_text("已完成", exact=True)).to_be_visible()
    expect(rows["start"].get_by_text("逐項確認版面與附件。", exact=True)).to_be_hidden()
    expect(rows["done"].get_by_text(END, exact=True).filter(visible=True)).to_be_visible()
    expect(rows["long"].get_by_text(END, exact=True).filter(visible=True)).to_be_visible()
    expect(rows["long"].get_by_text("Running tests", exact=True)).to_be_hidden()
    expect(rows["unknown"].get_by_text("Running tests", exact=True)).to_be_hidden()
    expect(rows["unknown"].get_by_text("範例程式碼內文。", exact=True)).to_be_hidden()
    expect(rows["legacy"].get_by_text("舊結果仍可查。", exact=True)).to_be_hidden()

    OUT.mkdir(parents=True, exist_ok=True)
    for width, height in ((1280, 900), (390, 844)):
        page.set_viewport_size({"width": width, "height": height})
        for theme in ("dark", "light"):
            page.evaluate("(theme) => setThemePref(theme)", theme)
            expect(screen).to_be_visible()
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
            assert timeline.evaluate("el => el.scrollWidth <= el.clientWidth")
            timeline.evaluate("el => { el.scrollTop = 0; }")
            page.screenshot(path=str(OUT / f"room-{width}-{theme}.png"), animations="disabled")
            timeline.evaluate("el => { el.scrollTop = el.scrollHeight; }")
            page.screenshot(path=str(OUT / f"room-{width}-{theme}-reports.png"), animations="disabled")

    for system_theme in ("dark", "light"):
        page.emulate_media(color_scheme=system_theme)
        page.wait_for_function(
            "theme => matchMedia('(prefers-color-scheme: dark)').matches === (theme === 'dark')",
            arg=system_theme,
        )
        page.evaluate("setThemePref('system')")
        expect(page.locator("html")).to_have_attribute("data-theme", system_theme)

    # 觀察實際複製參數，避免改動使用者剪貼簿。
    page.evaluate("""() => {
      Object.defineProperty(navigator, 'clipboard', { configurable: true, value: {
        writeText: async text => { window.fixtureCopied = text; }
      }});
    }""")
    long = rows["long"]
    disclosure = long.get_by_text("展開全文", exact=True)
    disclosure.scroll_into_view_if_needed()
    summary = long.locator("summary")
    assert long.get_by_text(END, exact=True).filter(visible=True).evaluate(
        "el => Boolean(el.compareDocumentPosition(el.closest('article').querySelector('summary')) & Node.DOCUMENT_POSITION_FOLLOWING)"
    )
    summary.focus()
    reading_top = timeline.evaluate("el => el.scrollTop")
    summary.press("Enter")
    expect(summary).to_be_focused()
    expect(long.get_by_text("收合全文", exact=True)).to_be_visible()
    expect(long.get_by_text("Running tests", exact=True)).to_be_visible()
    assert abs(timeline.evaluate("el => el.scrollTop") - reading_top) <= 1
    long.get_by_role("button", name="複製全文", exact=True).click()
    expect(page.get_by_text("已複製全文", exact=True)).to_be_visible()
    assert page.evaluate("window.fixtureCopied") == REPORT
    code_copy = long.get_by_role("button", name="複製程式碼", exact=True)
    code_copy.focus()
    expect(code_copy).to_be_focused()
    expect(code_copy).to_have_css("opacity", "1")
    code_copy.press("Enter")
    expect(page.get_by_text("已複製程式碼", exact=True)).to_be_visible()
    assert "const verified = 2;" in page.evaluate("window.fixtureCopied")
    expect(long.get_by_text("keep.png", exact=True)).to_be_visible()
    with page.expect_download() as download:
        long.get_by_role("button", name="下載", exact=True).click()
    assert download.value.suggested_filename == "keep.png"
    assert download.value.path().read_bytes() == base64.b64decode(PNG_B64)
    page.screenshot(path=str(OUT / "room-390-light-expanded.png"))
    summary.press("Enter")
    expect(summary).to_be_focused()
    expect(long.get_by_text("Running tests", exact=True)).to_be_hidden()
    expect(long.get_by_text(END, exact=True).filter(visible=True)).to_be_visible()
    rows["done"].locator("summary").click()
    expect(rows["done"].get_by_text("Running tests", exact=True)).to_be_visible()
    rows["fail"].locator("summary").click()
    expect(rows["fail"].get_by_text("回歸失敗詳情，請查看錯誤紀錄。", exact=True)).to_be_visible()
    rows["legacy"].locator("summary").click()
    expect(rows["legacy"].get_by_text("舊結果仍可查。", exact=True)).to_be_visible()


def test_room_group_chat_scroll_and_filter(page, group_chat):
    database, ids, screen, timeline, rows = group_chat
    # 讓可捲距離確定大於黏底閾值，再把新訊息追加至真實 DB。
    with sqlite3.connect(database) as db:
        db.executemany("INSERT INTO messages(session_id, role, content, status) VALUES (?,'claude',?,'done')",
                       [(ids["b"], f"補充驗證紀錄 {i}") for i in range(20)])
    page.evaluate("window.dispatchEvent(new Event('miniapp:rooms-changed'))")
    expect(timeline.get_by_text("補充驗證紀錄 19", exact=True)).to_be_visible()
    timeline.evaluate("el => { el.scrollTop = 120; }")
    page.wait_for_function("document.querySelector('.room-timeline').scrollTop === 120")
    with sqlite3.connect(database) as db:
        db.execute("INSERT INTO messages(session_id, role, content, status) VALUES (?,'claude',?,'done')",
                   (ids["b"], "新進工作紀錄"))
    page.evaluate("window.dispatchEvent(new Event('miniapp:rooms-changed'))")
    expect(timeline.get_by_text("新進工作紀錄", exact=True)).to_be_visible()
    expect(screen.get_by_role("button", name="有新訊息 ↓")).to_be_visible()
    assert timeline.evaluate("el => el.scrollTop") == 120
    jump = screen.get_by_role("button", name="有新訊息 ↓")
    jump.click()
    expect(jump).to_be_hidden()
    expect(timeline.get_by_text("新進工作紀錄", exact=True)).to_be_in_viewport()
    page.wait_for_function("""() => {
      const el = document.querySelector('.room-timeline');
      return el.scrollHeight - el.scrollTop - el.clientHeight <= 2;
    }""")
    members = screen.locator(".room-members-compact")
    members.get_by_role("button", name="小葉", exact=False).click()
    expect(rows["first"]).to_have_count(0)
    expect(rows["other"].get_by_text("小葉", exact=True)).to_be_visible()
    members.get_by_role("button", name="總覽", exact=False).click()
    expect(rows["first"]).to_be_visible()



def test_shell_confirmation_stays_actionable(page, group_chat):
    database, ids, screen, _, _ = group_chat
    command = "echo presentation-fixture"
    with sqlite3.connect(database) as db:
        db.execute("UPDATE sessions SET work_dir=?, shell_pending=?, status='awaiting_shell_confirm' WHERE id=?",
                   (str(database.parent / "work"), json.dumps({"cmd": "echo", "line": command}), ids["b"]))
    page.evaluate("window.dispatchEvent(new Event('miniapp:rooms-changed'))")
    action = screen.get_by_role("region", name="小葉 的授權與回答", exact=True)
    expect(action.get_by_text(command, exact=True)).to_be_visible()
    expect(action.get_by_role("button", name="允許一次", exact=True)).to_be_enabled()
    expect(action.locator("details")).to_have_count(0)
    action.get_by_role("button", name="拒絕", exact=True).press("Enter")
    expect(action).to_have_count(0)
    with sqlite3.connect(database) as db:
        assert db.execute("SELECT shell_pending FROM sessions WHERE id=?", (ids["b"],)).fetchone() == ("",)
        assert db.execute("SELECT COUNT(*) FROM messages WHERE content=?", (command,)).fetchone() == (0,)


def test_room_permission_and_question_stay_actionable(page, login):
    page.set_viewport_size({"width": 390, "height": 844})
    name = "待回應的工作室 " + uuid4().hex[:4]
    ids, card = _make_room(page, login, name)
    screen = _open(page, card, name)
    timeline = screen.get_by_role("log")
    screen.locator('textarea[name="text"]').fill("PERM")
    screen.get_by_role("button", name="傳給 PM", exact=True).click()
    permission = timeline.get_by_role("region", name=name + " PM 的授權與回答", exact=True)
    expect(permission.get_by_role("region", name="需要授權", exact=True)).to_be_visible(timeout=30000)
    expect(permission.get_by_text("ls -la", exact=False)).to_be_visible()

    _send_input(page, ids["b"], "ROOM_QUESTION")
    question = timeline.get_by_role("region", name=name + " 同名 的授權與回答", exact=True).filter(has_text="下一步要怎麼做？")
    choice = question.get_by_role("radio", name="繼續", exact=False)
    expect(choice).to_be_visible(timeout=30000)
    expect(permission.locator("details").filter(has_text="需要授權")).to_have_count(0)
    expect(question.locator("details").filter(has_text="下一步要怎麼做？")).to_have_count(0)
    OUT.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(OUT / "room-390-question.png"), animations="disabled")
    choice.check()
    question.get_by_role("button", name="送出回答", exact=True).click()
    expect(timeline.get_by_text("選擇結果：繼續", exact=True)).to_be_visible(timeout=30000)
    permission.get_by_role("button", name="拒絕", exact=True).press("Enter")
    expect(permission).to_have_count(0)


def test_room_sender_identity(page, login, app):
    page.set_viewport_size({"width": 1280, "height": 900})
    name = "發話身分 " + uuid4().hex[:4]
    ids, card = _make_room(page, login, name)
    envelope = "來自 Mini-App session「對方」（claude）\nfrom_session_id: fixture\nhop: 1\n\n來源待確認\n\n--\n收件者"
    with sqlite3.connect(Path(app["root"]) / "app.db") as db:
        records = [
            (ids["pm"], "user", "本人先發言", "room-user:" + ids["room"]),
            (ids["pm"], "user", "訪客隨後發言", "你"),
            (ids["pm"], "user", "本人再次發言", ""),
            (ids["a"], "claude", "第一位執行者", ""),
            (ids["b"], "claude", "第二位執行者", ""),
            (ids["pm"], "user", envelope, ""),
        ]
        row_ids = [
            db.execute("INSERT INTO messages(session_id, role, content, author, status) VALUES (?,?,?,?,'done')",
                       record).lastrowid
            for record in records
        ]

    messages = page.evaluate("""async room => {
      const response = await apiFetch('/rooms/' + room + '/timeline?limit=50');
      if (!response.ok) throw new Error(await response.text());
      return (await response.json()).messages;
    }""", ids["room"])
    rows = {m["id"]: m for m in messages}
    owner, guest, owner_again, worker_a, worker_b, unknown = (rows[i] for i in row_ids)
    assert owner["mine"] is owner_again["mine"] is True
    assert owner["sender"] == guest["sender"] == owner_again["sender"] == "你"
    assert guest["source_kind"] == "user" and guest["author"] == "你" and "mine" not in guest
    assert worker_a["sender"] == worker_b["sender"] and worker_a["session_id"] != worker_b["session_id"]
    assert unknown["source_kind"] == "unknown" and "mine" not in unknown

    screen = _open(page, card, name)
    timeline = screen.get_by_role("log")
    for message, align, body in (
        (guest, "left", "訪客隨後發言"),
        (owner, "right", "本人先發言"),
        (owner_again, "right", "本人再次發言"),
        (worker_a, "left", "第一位執行者"),
        (worker_b, "left", "第二位執行者"),
        (unknown, "left", "來源待確認"),
    ):
        row = timeline.locator(f'[data-room-msg-id="{message["id"]}"]')
        expect(row).to_have_attribute("data-align", align)
        expect(row.get_by_text(message["sender"], exact=True)).to_be_visible()
        expect(row.get_by_text(body, exact=True)).to_be_visible()
        expect(row.locator("time")).to_be_visible()
    assert timeline.locator("[data-room-msg-id]").evaluate_all(
        "elements => elements.map(el => Number(el.dataset.roomMsgId))"
    ) == row_ids

    OUT.mkdir(parents=True, exist_ok=True)
    for width, height in ((1280, 900), (390, 844)):
        page.set_viewport_size({"width": width, "height": height})
        assert timeline.evaluate("el => el.scrollWidth <= el.clientWidth")
        page.screenshot(path=str(OUT / f"sender-identity-{width}.png"), animations="disabled")
