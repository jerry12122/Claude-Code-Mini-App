"""Shell「允許一次」連點：同一筆待確認只執行一次。"""
import os
import secrets
import socket
import subprocess
import time
import urllib.request
import uuid
from pathlib import Path

import pytest
from playwright.sync_api import expect


def _shell_path(fake_bin):
    # 共用測試會把 PATH 收成 os.defpath，Windows 上找不到 powershell.exe。
    # powershell.exe 在 System32\WindowsPowerShell\v1.0，不在 System32 本身。
    # 這裡只補系統 Shell 所在目錄，不把使用者自己的 CLI 加回來。
    if os.name == "nt":
        system32 = Path(os.environ.get("SystemRoot", r"C:\Windows")) / "System32"
        powershell = system32 / "WindowsPowerShell" / "v1.0"
        return os.pathsep.join([str(fake_bin), str(powershell), str(system32)])
    return os.pathsep.join([str(fake_bin), "/bin", "/usr/bin"])


@pytest.fixture(scope="session")
def shell_app(app):
    """沿用已建好的正式版二進位，另起一個打開直連 Shell 的實例。"""
    root = Path(app["root"])
    shell_root = root / "shell-instance"
    (shell_root / "work").mkdir(parents=True)
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    password = secrets.token_urlsafe(24)
    (shell_root / "config.yaml").write_text(
        f'web:\n  password: "{password}"\nserver:\n  port: {port}\ndb:\n  path: "./app.db"\n'
        "shell:\n  enabled: true\n",
        encoding="utf-8",
    )
    binary = root / ("server.exe" if os.name == "nt" else "server")
    env = {**os.environ, "PATH": _shell_path(root / "bin"), "MINIAPP_TEST_LOOPBACK": "1"}
    base = f"http://127.0.0.1:{port}"
    with (shell_root / "server.log").open("w", encoding="utf-8") as log:
        process = subprocess.Popen([str(binary)], cwd=shell_root, env=env, stdout=log, stderr=log)
        try:
            deadline = time.monotonic() + 30
            while True:
                if process.poll() is not None:
                    pytest.fail(f"Shell 測試 server 提前結束：{shell_root / 'server.log'}")
                try:
                    with urllib.request.urlopen(base + "/", timeout=1) as response:
                        assert response.status == 200
                    break
                except OSError:
                    if time.monotonic() >= deadline:
                        pytest.fail(f"Shell 測試 server 啟動逾時：{shell_root / 'server.log'}")
                    time.sleep(0.1)
            yield {"url": base, "password": password, "root": str(shell_root)}
        finally:
            process.terminate()
            try:
                process.wait(timeout=10)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=10)


def _login(page, shell_app):
    page.goto(shell_app["url"])
    page.get_by_role("textbox", name="密碼").fill(shell_app["password"])
    page.get_by_role("button", name="進入", exact=True).click()
    page.get_by_role("button", name="建立新會話", exact=True).wait_for(state="visible")


def _create_shell_chat(page, shell_app, work_dir):
    _login(page, shell_app)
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
    expect(page.get_by_text("要允許這個 Shell 指令嗎？", exact=True)).to_be_visible()
    expect(page.get_by_role("button", name="允許一次", exact=True)).to_be_visible()


def _wait_shell_idle(page):
    expect(page.locator(".ra-state-chip[title='SHELL_IDLE']:visible").first).to_be_visible(timeout=60000)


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


def test_shell_allow_once_double_click_runs_once(page, shell_app):
    work_dir = Path(shell_app["root"]) / "work" / ("once-" + uuid.uuid4().hex[:8])
    work_dir.mkdir()
    marker = "allow-once-" + uuid.uuid4().hex[:8]
    command = "echo " + marker
    _create_shell_chat(page, shell_app, work_dir)
    _switch_to_shell(page)
    _run_pending_echo(page, command)
    _sync_double_click(page, "允許一次")
    expect(page.get_by_text("要允許這個 Shell 指令嗎？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(1, timeout=15000)
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    expect(page.get_by_text("（已中止）")).to_have_count(0)
    # 即時畫面不一定畫出 shell 輸出；等指令結束後重載，用歷史紀錄驗結果。
    # GitHub Windows runner 冷啟動 powershell.exe 可能超過 10 秒。
    _wait_shell_idle(page)
    page.reload()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    expect(page.locator(".bubble-shell")).to_have_count(1)
    shell = page.locator(".bubble-shell")
    expect(shell.get_by_text(marker)).to_be_visible(timeout=60000)
    expect(shell.get_by_text("exit 0")).to_be_visible()
    expect(shell.get_by_text("exit -1")).to_have_count(0)
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    expect(page.get_by_text("（已中止）")).to_have_count(0)


def test_shell_allow_remember_workdir_double_click_runs_once(page, shell_app):
    work_dir = Path(shell_app["root"]) / "work" / ("remember-" + uuid.uuid4().hex[:8])
    work_dir.mkdir()
    marker = "allow-remember-" + uuid.uuid4().hex[:8]
    command = "echo " + marker
    _create_shell_chat(page, shell_app, work_dir)
    _switch_to_shell(page)
    _run_pending_echo(page, command)
    _sync_double_click(page, "允許並記住此目錄")
    expect(page.get_by_text("要允許這個 Shell 指令嗎？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(1, timeout=15000)
    expect(page.get_by_text("[interrupted]")).to_have_count(0)
    _wait_shell_idle(page)
    page.reload()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    expect(page.locator(".bubble-shell")).to_have_count(1)
    shell = page.locator(".bubble-shell")
    expect(shell.get_by_text(marker)).to_be_visible(timeout=60000)
    expect(shell.get_by_text("exit 0")).to_be_visible()
    expect(shell.get_by_text("exit -1")).to_have_count(0)

    again = "echo " + marker + "-again"
    page.locator("textarea[data-chat-input]").fill(again)
    page.get_by_role("button", name="送出", exact=True).click()
    expect(page.get_by_text("要允許這個 Shell 指令嗎？", exact=True)).to_have_count(0)
    expect(page.locator(".bubble-shell")).to_have_count(2, timeout=15000)
    _wait_shell_idle(page)
    page.reload()
    expect(page.locator(".bubble-shell")).to_have_count(2)
    second = page.locator(".bubble-shell").nth(1)
    expect(second.get_by_text(marker + "-again")).to_be_visible(timeout=60000)
    expect(second.get_by_text("exit 0")).to_be_visible()
    expect(second.get_by_text("exit -1")).to_have_count(0)
