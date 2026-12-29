"""輸入框下方的設定改了就存：不送訊息、切走再切回來、重新整理都不會變回舊值。

MINIAPP_TEST_SCREENSHOTS 有設時另存截圖供人工看版面。
"""
import io
import os
from pathlib import Path
import uuid

from PIL import Image
from playwright.sync_api import expect

SHOTS = os.environ.get("MINIAPP_TEST_SCREENSHOTS")


def shot(page, name):
    if SHOTS:
        Path(SHOTS).mkdir(parents=True, exist_ok=True)
        page.screenshot(path=str(Path(SHOTS) / f"{name}.png"))


def create(page, names):
    return page.evaluate("""async names => {
      const ids = [];
      for (const name of names) {
        const res = await apiFetch('/sessions', {method: 'POST', headers: {'Content-Type': 'application/json'},
          body: JSON.stringify({name, agent_type: 'claude', permission_mode: 'default'})});
        if (!res.ok) throw new Error(await res.text());
        ids.push((await res.json()).id);
      }
      return ids;
    }""", names)


def open_session(page, name):
    page.locator(".ra-session-card").filter(has_text=name).first.click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()
    expect(page.locator(".ra-chat-composer")).to_have_count(1)


def test_settings_survive_session_switch(page, login):
    page.set_viewport_size({"width": 1360, "height": 860})
    login()
    tag = uuid.uuid4().hex[:6]
    first, second = f"設定甲-{tag}", f"設定乙-{tag}"
    first_id, _ = create(page, [first, second])
    page.reload()

    open_session(page, first)
    mode, effort = page.locator("#chat-perm-mode"), page.locator("#chat-effort")
    shot(page, "1-idle")
    mode.select_option("bypassPermissions")
    effort.select_option("high")
    # 存檔走 WebSocket，讀回來前給它一點時間
    for _ in range(50):
        saved = page.evaluate("async id => (await (await apiFetch('/sessions')).json()).find(s => s.id === id)", first_id)
        if saved["effort"] == "high":
            break
        page.wait_for_timeout(100)
    assert (saved["permission_mode"], saved["effort"]) == ("bypassPermissions", "high"), "沒送訊息也要已存檔"

    # 馬上切走再切回來（清單可能還沒重抓完），值要是新的
    open_session(page, second)
    expect(mode).to_have_value("default")
    expect(effort).to_have_value("")
    open_session(page, first)
    expect(mode).to_have_value("bypassPermissions")
    expect(effort).to_have_value("high")

    # Shell／聊天切換同樣保留，另一個會話不受影響
    page.get_by_role("button", name="AI 代理模式，點擊切換至 Shell").click()
    expect(mode).to_have_count(0)
    open_session(page, second)
    expect(page.get_by_role("button", name="AI 代理模式，點擊切換至 Shell")).to_be_visible()
    open_session(page, first)
    expect(page.get_by_role("button", name="Shell 模式，點擊切換至 AI 代理")).to_be_visible()
    shot(page, "2-shell")
    page.reload()
    open_session(page, first)
    page.get_by_role("button", name="Shell 模式，點擊切換至 AI 代理").click()
    expect(mode).to_have_value("bypassPermissions")
    expect(effort).to_have_value("high")

    # 清單展開時的 Esc 只收起清單，連續幾次也不能關掉分頁
    for name, picker in (("3-menu-mode", mode), ("4-menu-effort", effort), ("5-menu-model", page.locator("#chat-model"))):
        picker.click()
        expect(picker.locator("option").first).to_be_visible()
        if SHOTS:
            page.wait_for_timeout(200)
            shot(page, name)
        page.keyboard.press("Escape")
        expect(page.locator("select:open")).to_have_count(0)
    expect(page.locator(".ra-chat-header-desktop")).to_contain_text(first)


def test_activity_pill_expands_and_collapses(page, login):
    page.set_viewport_size({"width": 1360, "height": 860})
    login()
    name = "執行中-" + uuid.uuid4().hex[:6]
    create(page, [name])
    page.reload()
    open_session(page, name)
    page.locator("textarea[data-chat-input]").fill("STREAM")
    page.get_by_role("button", name="送出", exact=True).click()
    activity = page.get_by_role("region", name="即時執行狀態")
    expect(activity.get_by_role("status")).to_be_visible()
    expect(activity.get_by_role("timer")).to_be_visible()
    detail = activity.get_by_role("button", name="展開或收起目前活動詳情")
    # 工具活動每次只出現約 0.1 秒，在它出現的當下點開
    page.wait_for_function("""() => {
      const b = document.querySelector('.ra-activity-pill button[aria-expanded]');
      if (b) b.click();
      return !!b;
    }""", polling=20)
    page.wait_for_function("() => !!document.querySelector('.ra-activity-pill pre')", polling=20)
    shot(page, "6-running")
    expect(detail).to_have_count(0, timeout=20000)
    expect(activity).to_have_count(0, timeout=20000)


def test_permission_card_explains_the_command(page, login):
    page.set_viewport_size({"width": 1360, "height": 860})
    login()
    name = "授權說明-" + uuid.uuid4().hex[:6]
    create(page, [name])
    page.reload()
    open_session(page, name)
    page.locator("textarea[data-chat-input]").fill("PERM")
    page.get_by_role("button", name="送出", exact=True).click()
    expect(page.get_by_text("AI 的說明：列出目前資料夾的檔案")).to_be_visible(timeout=20000)
    expect(page.locator("pre").filter(has_text="ls -la").first).to_be_visible()  # 完整指令仍要看得到
    shot(page, "7-permission")


def test_translucent_background_has_no_bands(page, login):
    """自訂 CSS 換成背景圖加半透明面板時，聊天、執行狀態與輸入區要是同一層底色，不能一段深一段淺。"""
    page.set_viewport_size({"width": 1360, "height": 860})
    login()
    name = "底色-" + uuid.uuid4().hex[:6]
    create(page, [name])
    page.reload()
    page.add_style_tag(content="""
      body::before { content: ''; position: fixed; inset: 0; z-index: -1; background: #7ab; }
      body .bg-ra-bg, body .bg-ra-sunken { background-color: oklch(var(--ra-bg) / 0.7) !important; }
    """)
    open_session(page, name)
    page.locator("textarea[data-chat-input]").fill("STREAM")
    page.get_by_role("button", name="送出", exact=True).click()
    expect(page.locator(".ra-activity-pill")).to_be_visible()
    # 訊息與輸入框左邊都有留白，沿著那條留白往下量，中間不能變色
    top = page.locator("[data-chat-pane] .app-scroll").first.bounding_box()
    bottom = page.locator(".ra-chat-composer").bounding_box()
    y = top["y"] + top["height"] / 2
    strip = page.screenshot(clip={"x": top["x"] + 8, "y": y, "width": 1, "height": bottom["y"] + bottom["height"] - y - 2})
    colors = Image.open(io.BytesIO(strip)).convert("RGB").getcolors()
    assert len(colors) == 1, f"底色斷成 {len(colors)} 種：{colors[:6]}"
