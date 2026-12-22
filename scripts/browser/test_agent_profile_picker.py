"""#67：只加一個 Agent 帳號時，新建會話要有帳號選單，並列出伺服器預設登入。
既有會話不能換帳號或工作目錄，標題列沒有「切換啟動設定」，但會唯讀顯示用哪個帳號。
不論有幾個帳號，讀得到 email 或登入資訊就在設定頁與新建會話顯示。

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


def write_claude_login(folder, email, plan):
    """假的 Claude 登入檔：CLAUDE_CONFIG_DIR 底下的 .claude.json（email）與 .credentials.json（方案）。"""
    folder.mkdir(parents=True, exist_ok=True)
    (folder / ".claude.json").write_text(json.dumps({"oauthAccount": {"emailAddress": email}}), encoding="utf-8")
    (folder / ".credentials.json").write_text(
        json.dumps({"claudeAiOauth": {"accessToken": "fake-token", "subscriptionType": plan}}), encoding="utf-8")


def prepare(page, login, width, height, theme):
    """先設好畫面大小與主題再登入。主題存在 localStorage，載入前寫入。"""
    page.add_init_script(f"try {{ localStorage.setItem('cc_theme_v1', '{theme}'); }} catch (_) {{}}")
    page.set_viewport_size({"width": width, "height": height})
    login()
    expect(page.locator("html")).to_have_attribute("data-theme", theme)


@pytest.fixture
def one_account(page, login, app):
    """伺服器只有預設登入，再加一個沒勾預設的 Claude 帳號。回傳的函式先設好畫面大小再登入。"""
    def setup(width, height, theme="dark"):
        prepare(page, login, width, height, theme)
        work = Path(app["root"]) / "claude-work"
        write_claude_login(work, "work@example.com", "pro")
        res = api(page, "PUT", "/agent-profiles/claude/work",
                  {"label": "公司", "config_dir": str(work).replace("\\", "/"), "default": False})
        assert res["status"] == 200, res
        # 不重新整理頁面：讓前端重讀帳號清單，跟設定頁存檔後一樣
        page.evaluate("notifyAgentProfilesChanged()")
        page.wait_for_function("() => (agentProfilesCache?.profiles || []).some((p) => p.name === 'work')")
    yield setup
    api(page, "DELETE", "/agent-profiles/claude/work")


def assert_no_launch_settings(page):
    """既有會話的「切換啟動設定」拿掉了：桌面標題列和手機的會話資訊裡都沒有。"""
    summary = page.locator("summary[title='會話資訊與操作']")
    if summary.is_visible() and summary.evaluate("el => !el.parentElement.open"):
        summary.click()
    expect(page.get_by_role("button", name=re.compile("切換啟動設定"))).to_have_count(0)
    expect(page.locator("[data-launch-account]")).to_have_count(0)


def assert_session_account(page, text):
    """既有會話唯讀顯示用哪個帳號：桌面在會話名稱下面，手機在「會話資訊與操作」裡（先展開）。
    桌面和手機的標題列都在 DOM 裡（另一個用 CSS 藏起來），只看看得到的那個。"""
    summary = page.locator("summary[title='會話資訊與操作']")
    if summary.is_visible() and summary.evaluate("el => !el.parentElement.open"):
        summary.click()
    account = page.locator("[data-session-account]:visible")
    expect(account).to_have_count(1)
    expect(account).to_contain_text(text)
    # 只顯示、不能點
    expect(account.locator("button, a, select, input")).to_have_count(0)


def assert_no_overflow(page):
    """畫面不能左右捲；失敗時列出超出右邊的元素，方便找是哪一塊。
    手機開新建會話有滑入動畫（位移中會多算寬度），先等動畫跑完再量。"""
    page.wait_for_function(
        "() => document.getAnimations().every((a) => a.playState !== 'running'"
        " || a.effect?.getTiming().iterations === Infinity)"
    )
    result = page.evaluate(
        """() => {
          const w = innerWidth;
          if (document.documentElement.scrollWidth <= w) return [];
          return [...document.querySelectorAll('body *')]
            .filter((el) => { const r = el.getBoundingClientRect(); return r.width && r.right > w + 1; })
            .slice(0, 8)
            .map((el) => `${el.tagName.toLowerCase()}.${String(el.className).slice(0, 60)} right=${Math.round(el.getBoundingClientRect().right)} ${(el.textContent || '').trim().slice(0, 30)}`);
        }""")
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), result


def picker(page):
    return page.get_by_role("radiogroup", name="帳號")


@pytest.mark.parametrize("width,height,theme", [
    (1280, 800, "dark"), (1280, 800, "light"), (390, 844, "dark"), (390, 844, "light"),
])
def test_single_account_picker(page, one_account, width, height, theme):
    one_account(width, height, theme)
    tag = f"{width}-{theme}"

    # 新建會話：只有一個帳號也有選單，伺服器預設登入排第一、是預設，而且預設選它
    page.get_by_role("button", name="建立新會話", exact=True).click()
    expect(page.get_by_text("新建會話", exact=True)).to_be_visible()
    shot(page, f"{tag}-new-session-open")
    group = picker(page)
    expect(group).to_be_visible()
    radios = group.get_by_role("radio")
    expect(radios).to_have_count(2)
    expect(radios.nth(0)).to_have_text(f"{SERVER}（預設）")
    # 讀得到 email 就顯示在帳號名稱下面
    expect(radios.nth(1)).to_have_text("公司work@example.com · Pro")
    expect(radios.nth(0)).to_have_attribute("aria-checked", "true")
    assert_no_overflow(page)
    shot(page, f"{tag}-new-session")

    # 沒動選單就建立：用伺服器預設登入，不是那個帳號
    name = f"picker-{tag}"
    page.get_by_placeholder("會話名稱（選填，留空自動產生）").fill(name)
    page.get_by_role("button", name="建立", exact=True).click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    sessions = api(page, "GET", "/sessions")["data"]
    session = next(s for s in sessions if s["name"] == name)
    assert session["agent_profile"] == "", session

    # 既有會話不能換帳號或工作目錄，標題列沒有切換啟動設定
    assert_no_launch_settings(page)
    assert_session_account(page, SERVER)
    assert_no_overflow(page)
    shot(page, f"{tag}-session")

    # 建立時選「公司」：會話用那個帳號
    back = page.get_by_role("button", name="回到會話列表")
    if back.is_visible():
        back.click()
    page.get_by_role("button", name="建立新會話", exact=True).click()
    picker(page).get_by_role("radio").nth(1).click()
    name = f"picker-work-{tag}"
    page.get_by_placeholder("會話名稱（選填，留空自動產生）").fill(name)
    page.get_by_role("button", name="建立", exact=True).click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    session = next(s for s in api(page, "GET", "/sessions")["data"] if s["name"] == name)
    assert session["agent_profile"] == "work", json.dumps(session, ensure_ascii=False)
    assert_no_launch_settings(page)
    assert_session_account(page, "公司 · work@example.com · Pro")
    assert_no_overflow(page)
    shot(page, f"{tag}-session-work")
    # 還有會話在用的帳號不能刪：fixture 收尾前先刪掉這個會話
    api(page, "DELETE", f"/sessions/{session['id']}")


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
    expect(claude.locator(".ra-set-row", has_text="公司").first).to_contain_text("登入的帳號：work@example.com · Pro")
    shot(page, "settings-agent-profiles")


@pytest.fixture
def server_login(page, login, app):
    """沒有加任何帳號，但伺服器預設登入的位置讀得到 email（指到一個假的設定資料夾）。"""
    def setup(width, height, theme):
        prepare(page, login, width, height, theme)
        folder = Path(app["root"]) / "claude-default"
        write_claude_login(folder, "server@example.com", "max")
        res = api(page, "PUT", "/agent-config-dirs/claude", {"dir": str(folder).replace("\\", "/")})
        assert res["status"] == 200, res
        page.evaluate("notifyAgentProfilesChanged()")
        page.wait_for_function(
            "() => (agentProfilesCache?.agents || []).some((a) => a.default_identity?.email === 'server@example.com')")
    yield setup
    api(page, "PUT", "/agent-config-dirs/claude", {"dir": ""})


@pytest.mark.parametrize("width,height,theme", [
    (1280, 800, "dark"), (1280, 800, "light"), (390, 844, "dark"), (390, 844, "light"),
])
def test_identity_without_accounts(page, server_login, width, height, theme):
    """沒加帳號時，新建會話與設定頁也顯示伺服器預設登入的 email 與方案。"""
    server_login(width, height, theme)
    page.get_by_role("button", name="建立新會話", exact=True).click()
    expect(page.get_by_text("新建會話", exact=True)).to_be_visible()
    radios = picker(page).get_by_role("radio")
    expect(radios).to_have_count(1)
    expect(radios.nth(0)).to_have_text(f"{SERVER}server@example.com · Max")
    expect(radios.nth(0)).to_have_attribute("aria-checked", "true")
    assert_no_overflow(page)
    shot(page, f"identity/{width}-{theme}-new-session")

    # Codex 沒加帳號、也讀不到登入時不顯示選單
    composer = page.locator(".ra-new-session")
    composer.get_by_role("button", name=re.compile(r"Codex$")).click()
    expect(picker(page)).to_have_count(0)
    composer.get_by_role("button", name=re.compile(r"Claude$")).click()
    expect(picker(page)).to_be_visible()
    composer.get_by_role("button", name="取消", exact=True).first.click()

    page.get_by_role("button", name="設定", exact=True).click()
    dialog = page.locator("dialog.ra-dialog-settings")
    expect(dialog).to_be_visible()
    dialog.get_by_role("navigation", name="設定分類").get_by_role("button", name=re.compile("^Agent 帳號")).click()
    claude = dialog.locator(".ra-set-group").filter(
        has=page.locator(".ra-set-group-title", has_text=re.compile("^Claude$")))
    row = claude.locator(".ra-set-row", has_text=SERVER).first
    expect(row).to_contain_text("登入的帳號：server@example.com · Max")
    row.scroll_into_view_if_needed()
    shot(page, f"identity/{width}-{theme}-settings")
