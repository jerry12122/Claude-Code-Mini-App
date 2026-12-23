"""Shell「允許一次」連點：同一筆待確認只執行一次。"""
import uuid
from pathlib import Path

from playwright.sync_api import expect


def _create_shell_chat(page, login, work_dir):
    login()
    page.get_by_role("button", name="建立新會話", exact=True).click()
    page.get_by_placeholder("會話名稱（選填，留空自動產生）").fill("shell-" + uuid.uuid4().hex[:8])
    work = page.get_by_label("工作目錄")
    if work.evaluate("el => el.tagName") == "SELECT":
        page.get_by_role("button", name="自訂目錄…", exact=True).click()
        work = page.get_by_label("工作目錄")
    work.fill(str(work_dir))
    page.get_by_role("button", name="建立", exact=True).click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()


def _switch_to_shell(page):
    toggle = page.get_by_role("button", name="AI 代理模式，點擊切換至 Shell")
    if toggle.count() == 0:
        page.get_by_role("button", name="聊天工具", exact=True).click()
        toggle = page.get_by_role("button", name="AI 代理模式，點擊切換至 Shell")
    toggle.click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()


def _run_pending_echo(page, command):
    page.locator("textarea[data-chat-input]").fill(command)
    page.get_by_role("button", name="送出", exact=True).click()
    expect(page.get_by_text("允許執行 Shell 指令？", exact=True)).to_be_visible()
    expect(page.get_by_role("button", name="允許一次", exact=True)).to_be_visible()


def _sync_double_click(page, name):
    page.evaluate(
        """(label) => {
          const btn = [...document.querySelectorAll('button')].find((el) => el.textContent.trim() === label);
          if (!btn) throw new Error('找不到按鈕：' + label);
          btn.click();
          btn.click();
        }""",
        name,
    )


def test_shell_allow_once_double_click_runs_once(page, login, app):
    work_dir = Path(app["root"]) / "work" / ("once-" + uuid.uuid4().hex[:8])
    work_dir.mkdir()
    marker = "allow-once-" + uuid.uuid4().hex[:8]
    command = "echo " + marker
    _create_shell_chat(page, login, work_dir)
    _switch_to_shell(page)
    _run_pending_echo(page, command)
    _sync_double_click(page, "允許一次")
    expect(page.get_by_text("允許執行 Shell 指令？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(1, timeout=15000)
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    expect(page.get_by_text("（已中止）")).to_have_count(0)
    page.reload()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    expect(page.locator(".bubble-shell")).to_have_count(1)
    expect(page.locator(".bubble-shell").get_by_text(marker)).to_be_visible()
    expect(page.locator(".bubble-shell").get_by_text("exit 0")).to_be_visible()
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    expect(page.get_by_text("（已中止）")).to_have_count(0)


def test_shell_allow_remember_workdir_double_click_runs_once(page, login, app):
    work_dir = Path(app["root"]) / "work" / ("remember-" + uuid.uuid4().hex[:8])
    work_dir.mkdir()
    marker = "allow-remember-" + uuid.uuid4().hex[:8]
    command = "echo " + marker
    _create_shell_chat(page, login, work_dir)
    _switch_to_shell(page)
    _run_pending_echo(page, command)
    _sync_double_click(page, "允許並記住此目錄")
    expect(page.get_by_text("允許執行 Shell 指令？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(1, timeout=15000)
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    page.reload()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    expect(page.locator(".bubble-shell")).to_have_count(1)
    expect(page.locator(".bubble-shell").get_by_text(marker)).to_be_visible()
    expect(page.locator(".bubble-shell").get_by_text("exit 0")).to_be_visible()

    again = "echo " + marker + "-again"
    page.locator("textarea[data-chat-input]").fill(again)
    page.get_by_role("button", name="送出", exact=True).click()
    expect(page.get_by_text("允許執行 Shell 指令？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(2, timeout=15000)
    page.reload()
    expect(page.locator(".bubble-shell")).to_have_count(2)
    expect(page.locator(".bubble-shell").nth(1).get_by_text(marker + "-again")).to_be_visible()
    expect(page.locator(".bubble-shell").nth(1).get_by_text("exit 0")).to_be_visible()
