"""#67：只加一個 Agent 帳號時，新建會話與切換啟動設定都要有帳號選單，並列出伺服器預設登入。

沿用 conftest 的隔離正式版 server 與假 CLI。截圖在 test-results/agent-profile-picker/。

    python -m pytest scripts/browser/test_agent_profile_picker.py -q --browser-channel msedge
"""
import json
import re
from pathlib import Path

import pytest
from playwright.sync_api import expect

OUT = Path("test-results/agent-profile-picker")
SERVER = "伺服器預設登入"


def shot(page, name):
    path = OUT / f"{name}.png"
    path.parent.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(path), animations="disabled")


def api(page, method, path, body=None):
    """用頁面自己的 apiFetch 呼叫 API（帶登入狀態）。"""
    return page.evaluate(
        """async ([method, path, body]) => {
          const res = await apiFetch(path, { method, headers: { 'Content-Type': 'application/json' },
            body: body == null ? undefined : JSON.stringify(body) });
          return { status: res.status, data: await res.json().catch(() => null) };
        }""",
        [method, path, body],
    )


@pytest.fixture
def one_account(page, login, app):
    """伺服器只有預設登入，再加一個沒勾預設的 Claude 帳號。回傳的函式先設好畫面大小再登入。"""
    def setup(width, height):
        page.set_viewport_size({"width": width, "height": height})
        login()
        work = Path(app["root"]) / "claude-work"
        work.mkdir(exist_ok=True)
        res = api(page, "PUT", "/agent-profiles/claude/work",
                  {"label": "公司", "config_dir": str(work).replace("\\", "/"), "default": False})
        assert res["status"] == 200, res
        # 不重新整理頁面：讓前端重讀帳號清單，跟設定頁存檔後一樣
        page.evaluate("notifyAgentProfilesChanged()")
        page.wait_for_function("() => (agentProfilesCache?.profiles || []).some((p) => p.name === 'work')")
    yield setup
    api(page, "DELETE", "/agent-profiles/claude/work")


def launch_button(page, label):
    """標題列的啟動設定按鈕；手機收在「會話資訊與操作」裡，先展開。"""
    button = page.get_by_role("button", name=re.compile(f"^切換啟動設定：{label}"))
    summary = page.locator("summary[title='會話資訊與操作']")
    for _ in range(3):
        try:
            expect(button).to_be_visible(timeout=2000)
            return button
        except AssertionError:
            # 切換後標題列會重畫，手機的會話資訊會收起來
            if summary.is_visible() and summary.evaluate("el => !el.parentElement.open"):
                summary.click()
    expect(button).to_be_visible()
    return button


def picker(page):
    return page.get_by_role("radiogroup", name="帳號")


@pytest.mark.parametrize("width,height", [(1280, 800), (390, 844)])
def test_single_account_picker(page, one_account, width, height):
    one_account(width, height)

    # 新建會話：只有一個帳號也有選單，伺服器預設登入排第一、是預設，而且預設選它
    page.get_by_role("button", name="建立新會話", exact=True).click()
    expect(page.get_by_text("新建會話", exact=True)).to_be_visible()
    shot(page, f"{width}-new-session-open")
    group = picker(page)
    expect(group).to_be_visible()
    radios = group.get_by_role("radio")
    expect(radios).to_have_count(2)
    expect(radios.nth(0)).to_have_text(f"{SERVER}（預設）")
    expect(radios.nth(1)).to_have_text("公司")
    expect(radios.nth(0)).to_have_attribute("aria-checked", "true")
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    shot(page, f"{width}-new-session")

    # 沒動選單就建立：用伺服器預設登入，不是那個帳號
    name = f"picker-{width}"
    page.get_by_placeholder("會話名稱（選填，留空自動產生）").fill(name)
    page.get_by_role("button", name="建立", exact=True).click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    sessions = api(page, "GET", "/sessions")["data"]
    session = next(s for s in sessions if s["name"] == name)
    assert session["agent_profile"] == "", session

    # 切換啟動設定：同一個選單，目前是伺服器預設登入，可以切到帳號再切回來
    launch_button(page, SERVER).click()
    dialog = page.get_by_role("dialog", name="切換啟動設定")
    expect(dialog).to_be_visible()
    radios = picker(dialog).get_by_role("radio")
    expect(radios).to_have_count(2)
    expect(radios.nth(0)).to_have_attribute("aria-checked", "true")
    shot(page, f"{width}-launch")
    radios.nth(1).click()
    expect(radios.nth(1)).to_have_attribute("aria-checked", "true")
    dialog.get_by_role("button", name="切換", exact=True).click()
    expect(dialog).to_have_count(0)
    launch_button(page, "公司")
    assert next(s for s in api(page, "GET", "/sessions")["data"] if s["id"] == session["id"])["agent_profile"] == "work"

    launch_button(page, "公司").click()
    dialog = page.get_by_role("dialog", name="切換啟動設定")
    picker(dialog).get_by_role("radio").nth(0).click()
    dialog.get_by_role("button", name="切換", exact=True).click()
    expect(dialog).to_have_count(0)
    launch_button(page, SERVER)
    got = next(s for s in api(page, "GET", "/sessions")["data"] if s["id"] == session["id"])
    assert got["agent_profile"] == "", json.dumps(got, ensure_ascii=False)


def test_settings_marks_server_login_default(page, one_account):
    """設定頁：沒有帳號勾預設時，伺服器預設登入那一列標「預設」。"""
    one_account(1280, 800)
    page.get_by_role("button", name="設定", exact=True).click()
    dialog = page.locator("dialog.ra-dialog-settings")
    expect(dialog).to_be_visible()
    dialog.get_by_role("navigation", name="設定分類").get_by_role("button", name=re.compile("^Agent 帳號")).click()
    claude = dialog.locator(".ra-set-group").filter(
        has=page.locator(".ra-set-group-title", has_text=re.compile("^Claude$")))
    row = claude.locator(".ra-set-row", has_text=SERVER).first
    expect(row).to_contain_text("預設")
    shot(page, "settings-agent-profiles")
