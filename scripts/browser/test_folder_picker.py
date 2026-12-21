"""桌面版選目錄跳出系統的資料夾選擇視窗。

真的 bridge 由 Wails 在桌面視窗注入（internal/folderpick），瀏覽器裡沒有；
這裡用 init script 模擬一個晚到的 window.__desktopFolderPicker，確認：
- 有 bridge 時，新建會話的工作目錄、設定「Agent 帳號」的設定目錄旁邊有「瀏覽…」，選好後填進欄位；
  「指定其他位置」直接開視窗。
- 沒有 bridge（一般瀏覽器、Telegram）時沒有這顆按鈕。

截圖在 test-results/folder-picker/。

    python -m pytest scripts/browser/test_folder_picker.py -q --browser-channel msedge
"""
import json
import re
from pathlib import Path

import pytest
from playwright.sync_api import expect

OUT = Path("test-results/folder-picker")


def shot(page, name):
    path = OUT / f"{name}.png"
    path.parent.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(path), animations="disabled")


def fake_bridge(page, picked):
    """頁面載入後才出現的 bridge，跟桌面版「導航完成後注入」一樣；pick 一律回 picked。"""
    page.add_init_script(
        """(() => {
          const picked = %s;
          window.__pickedDirs = [];
          addEventListener('load', () => setTimeout(() => {
            Object.defineProperty(window, '__desktopFolderPicker', { value: Object.freeze({
              pick: (dir) => { window.__pickedDirs.push(dir); return Promise.resolve({ status: 'picked', path: picked }); },
            }) });
            dispatchEvent(new CustomEvent('desktop-folder-bridge'));
          }, 300));
        })();""" % json.dumps(picked)
    )


def no_overflow(page):
    """版面沒有被撐出橫向捲軸（開啟動畫結束後再量）。"""
    page.wait_for_function("document.documentElement.scrollWidth <= innerWidth", timeout=5000)


def set_theme(page, theme):
    page.add_init_script(f"try {{ localStorage.setItem('cc_theme_v1', {json.dumps(theme)}); }} catch (e) {{}}")


def open_agent_profiles(page):
    page.get_by_role("button", name="設定", exact=True).click()
    dialog = page.locator("dialog.ra-dialog-settings")
    expect(dialog).to_be_visible()
    dialog.get_by_role("navigation", name="設定分類").get_by_role("button", name=re.compile("^Agent 帳號")).click()
    return dialog


@pytest.mark.parametrize("width,height,theme", [
    (1280, 800, "dark"), (1280, 800, "light"), (390, 844, "dark"), (390, 844, "light"),
])
def test_desktop_folder_picker(page, login, app, width, height, theme):
    picked = str(Path(app["root"]) / "work")
    page.set_viewport_size({"width": width, "height": height})
    set_theme(page, theme)
    fake_bridge(page, picked)
    login()
    expect(page.locator("html")).to_have_attribute("data-theme", theme)
    tag = f"{width}-{theme}"

    # 新建會話：工作目錄旁的「瀏覽…」選好後填進欄位
    page.get_by_role("button", name="建立新會話", exact=True).click()
    browse = page.get_by_role("button", name="工作目錄：選擇資料夾")
    expect(browse).to_be_visible()
    no_overflow(page)
    shot(page, f"{tag}-new-session")
    browse.click()
    expect(page.get_by_label("工作目錄", exact=True)).to_have_value(picked)
    shot(page, f"{tag}-new-session-picked")
    page.reload()
    page.get_by_role("button", name="建立新會話", exact=True).wait_for(state="visible")

    # 設定 → Agent 帳號：「指定其他位置」在桌面版直接開視窗，欄位旁也有「瀏覽…」
    dialog = open_agent_profiles(page)
    claude = dialog.locator(".ra-set-group").filter(
        has=page.locator(".ra-set-group-title", has_text=re.compile("^Claude$")))
    expect(claude.locator(".ra-set-row", has_text="伺服器預設登入").first).to_be_visible()
    other = claude.get_by_role("button", name="指定其他位置", exact=True)
    field = claude.get_by_label("Claude 設定目錄", exact=True)
    if other.count():
        before = page.evaluate("window.__pickedDirs.length")
        other.click()
        expect(field).to_have_value(picked)
        assert page.evaluate("window.__pickedDirs.length") == before + 1
    else:  # 這台找不到 ~/.claude：表單一開始就展開
        claude.get_by_role("button", name="Claude 設定目錄：選擇資料夾").click()
        expect(field).to_have_value(picked)
    expect(claude.get_by_role("button", name="Claude 設定目錄：選擇資料夾")).to_be_visible()
    no_overflow(page)
    shot(page, f"{tag}-settings-default-dir")
    cancel = claude.get_by_role("button", name="取消", exact=True)
    if cancel.count():
        cancel.click()

    # 新增帳號表單的設定目錄
    claude.locator("[data-agent-profile-add='claude']").click()
    form = dialog.get_by_role("form", name="新增帳號")
    expect(form).to_be_visible()
    form.get_by_role("button", name="設定目錄：選擇資料夾").click()
    expect(form.locator("input[id$='-dir']")).to_have_value(picked)
    form.locator("input[id$='-dir']").scroll_into_view_if_needed()
    no_overflow(page)
    shot(page, f"{tag}-settings-new-account")
    form.get_by_role("button", name="取消", exact=True).click()


def test_web_has_no_folder_button(page, login):
    """沒有 bridge（一般瀏覽器、Telegram）時維持手動輸入，不出現「瀏覽…」。"""
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    page.get_by_role("button", name="建立新會話", exact=True).click()
    expect(page.get_by_label("工作目錄", exact=True)).to_be_visible()
    page.wait_for_timeout(600)
    expect(page.get_by_role("button", name=re.compile("選擇資料夾"))).to_have_count(0)
    shot(page, "1280-web-new-session")


@pytest.fixture
def setup_server(app, tmp_path):
    """沒有 config.yaml 的 server：進首次設定精靈。家目錄指到空資料夾，讓精靈找不到設定資料夾。"""
    import os
    import subprocess
    import time

    binary = Path(app["root"]) / ("server.exe" if os.name == "nt" else "server")
    home = tmp_path / "home"
    home.mkdir()
    env = {k: v for k, v in os.environ.items() if k not in ("CLAUDE_CONFIG_DIR", "CODEX_HOME")}
    env.update({"HOME": str(home), "USERPROFILE": str(home), "PATH": os.defpath})
    log_path = tmp_path / "setup.log"
    with log_path.open("w", encoding="utf-8") as log:
        proc = subprocess.Popen([str(binary)], cwd=tmp_path, env=env, stdout=log, stderr=log)
        try:
            deadline = time.monotonic() + 30
            url = ""
            while not url:
                text = log_path.read_text(encoding="utf-8", errors="replace")
                m = re.search(r"http://127\.0\.0\.1:\d+/\?setup=[0-9a-f]+", text)
                if m:
                    url = m.group(0)
                elif proc.poll() is not None or time.monotonic() > deadline:
                    pytest.fail(f"設定模式 server 沒起來：{text[-500:]}")
                else:
                    time.sleep(0.1)
            yield url
        finally:
            proc.terminate()
            proc.wait(timeout=10)


@pytest.mark.parametrize("width,height,theme", [
    (1280, 800, "dark"), (1280, 800, "light"), (390, 844, "dark"), (390, 844, "light"),
])
def test_setup_wizard_folder_picker(page, setup_server, width, height, theme):
    picked = str(Path(__file__).resolve().parent)
    page.set_viewport_size({"width": width, "height": height})
    set_theme(page, theme)
    fake_bridge(page, picked)
    page.goto(setup_server)
    browse = page.get_by_role("button", name="Claude 設定資料夾：選擇資料夾")
    expect(browse).to_be_visible(timeout=15000)
    browse.click()
    expect(page.get_by_label("Claude 設定資料夾", exact=True)).to_have_value(picked)
    expect(page.get_by_role("button", name="Codex 設定資料夾：選擇資料夾")).to_be_visible()
    no_overflow(page)
    shot(page, f"{width}-{theme}-setup-wizard")
