"""設定畫面重排、對比、分組留白、真實分享與 200% 重排。沿用 conftest 的隔離正式版 server 與假 CLI。

200% 用 CDP 半 CSS viewport（640×400）與 deviceScaleFactor 2，不用 style.zoom。
未涵蓋 Wails 與 Telegram 容器。截圖在 test-results/settings-design/（相對 pytest 工作目錄）。

    python -m pytest scripts/browser/test_settings_design.py -q --browser-channel msedge
"""
import json
import re
from pathlib import Path

import pytest
from playwright.sync_api import expect

OUT = Path("test-results/settings-design")

SECTIONS = [
    ("一般", "工具", "general"),
    ("外觀", "對話文字大小", "appearance"),
    ("權限與自動化", "無人看管時", "automation"),
    ("分享", "沒有進行中的分享。在會話頂欄按「分享」建立。", "shares"),
    ("系統資源與日誌", "伺服器資源", "system"),
    ("關於與更新", "版本資訊", "about"),
]


def shot(page, name):
    path = OUT / f"{name}.png"
    path.parent.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(path), animations="disabled")


def wait_animations(page):
    """手機切換分類有 0.2 秒的滑入動畫（translate 24px），動畫中量 scrollWidth 會多算位移。"""
    page.wait_for_function(
        "() => document.getAnimations().every((a) => a.playState !== 'running'"
        " || a.effect?.getTiming().iterations === Infinity)"
    )


def layout_ok(page):
    wait_animations(page)
    return page.evaluate(
        """() => {
          const dialog = document.querySelector('dialog[open]');
          const root = document.documentElement;
          const close = dialog && [...dialog.querySelectorAll('button')]
            .find((b) => (b.textContent || '').trim() === '關閉');
          const b = close && close.getBoundingClientRect();
          const d = dialog && dialog.getBoundingClientRect();
          return {
            page: root.scrollWidth <= root.clientWidth + 1,
            dialog: !dialog || dialog.scrollWidth <= dialog.clientWidth + 1,
            hidden: !dialog || getComputedStyle(dialog).overflow !== 'scroll',
            close: !!(b && d && b.top >= d.top - 1 && b.bottom <= d.bottom + 1
              && b.left >= d.left - 1 && b.right <= d.right + 1 && b.height >= 36),
          };
        }"""
    )


def open_settings(page):
    opener = page.get_by_role("button", name="設定", exact=True)
    opener.click()
    dialog = page.locator("dialog.ra-dialog-settings")
    expect(dialog).to_be_visible()
    return opener, dialog


def dialog_name(dialog):
    return dialog.evaluate(
        """el => {
          const id = el.getAttribute('aria-labelledby');
          const node = id && el.ownerDocument.getElementById(id);
          return (node && node.textContent || '').replace(/\\s+/g, ' ').trim();
        }"""
    )


def paint_contrast(page, button_name):
    return page.evaluate(
        """(name) => {
          const dialog = document.querySelector('dialog.ra-dialog-settings');
          const save = [...dialog.querySelectorAll('button')].find((b) => (b.textContent || '').trim() === name);
          const rgba = (css) => {
            const ctx = document.createElement('canvas').getContext('2d');
            ctx.fillStyle = '#000';
            ctx.fillStyle = css;
            ctx.fillRect(0, 0, 1, 1);
            return [...ctx.getImageData(0, 0, 1, 1).data];
          };
          const cs = getComputedStyle(save);
          const fg = rgba(cs.color);
          const bg = rgba(cs.backgroundColor);
          const lin = (v) => {
            const c = v / 255;
            return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
          };
          const lum = (c) => 0.2126 * lin(c[0]) + 0.7152 * lin(c[1]) + 0.0722 * lin(c[2]);
          const l1 = lum(fg);
          const l2 = lum(bg);
          return {fg, bg, ratio: (Math.max(l1, l2) + 0.05) / (Math.min(l1, l2) + 0.05)};
        }""",
        button_name,
    )


def group_gaps(page, name):
    """name 所在設定列：文字離列上緣、所在分組離上一組、列底分隔線。"""
    return page.evaluate(
        """(name) => {
          const dialog = document.querySelector('dialog.ra-dialog-settings');
          const title = [...dialog.querySelectorAll('.ra-set-name')].find((n) => (n.textContent || '').trim().startsWith(name));
          const row = title && title.closest('.ra-set-row');
          const group = row && row.closest('.ra-set-group');
          const before = group && group.previousElementSibling;
          const box = (el) => el.getBoundingClientRect();
          return {
            titleGap: title ? box(title).top - box(row).top : null,
            groupGap: group && before ? box(group).top - box(before).bottom : null,
            border: row ? parseFloat(getComputedStyle(row).borderBottomWidth) || 0 : null,
          };
        }""",
        name,
    )


def enter(dialog, label):
    nav = dialog.get_by_role("navigation", name="設定分類")
    if nav.count() == 0:
        dialog.get_by_role("button", name="返回設定分類").click()
        expect(nav).to_be_visible()
    nav.get_by_role("button", name=re.compile("^" + re.escape(label))).click()


@pytest.mark.parametrize(
    "width,height,theme",
    [
        (1280, 800, "dark"),
        (1280, 800, "light"),
        (960, 800, "dark"),
        (960, 800, "light"),
        (768, 1024, "dark"),
        (768, 1024, "light"),
        (390, 844, "dark"),
        (390, 844, "light"),
        (320, 640, "dark"),
        (320, 640, "light"),
        (1280, 480, "dark"),
    ],
)
def test_settings_sections_fit(page, login, width, height, theme):
    page.set_viewport_size({"width": width, "height": height})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    dialog.get_by_role("radio", name="淺色" if theme == "light" else "深色", exact=True).click()
    expect(page.locator("html")).to_have_attribute("data-theme", theme)
    for label, marker, slug in SECTIONS:
        enter(dialog, label)
        if label == "分享":
            expect(
                dialog.get_by_text("沒有進行中的分享。在會話頂欄按「分享」建立。")
                .or_(dialog.locator("[data-share-id]").first)
            ).to_be_visible()
        else:
            expect(dialog.get_by_text(marker, exact=True).first).to_be_visible()
        back = dialog.get_by_role("button", name="返回設定分類")
        assert dialog_name(dialog) == (label if back.count() else "設定")
        if label == "權限與自動化" and width <= 639:
            size = page.locator("#quota-guard-percent").evaluate(
                "el => parseFloat(getComputedStyle(el).fontSize)"
            )
            assert size >= 16
            box = dialog.get_by_role("button", name="關閉", exact=True).bounding_box()
            assert box["height"] >= 47
        assert layout_ok(page) == {
            "page": True,
            "dialog": True,
            "hidden": True,
            "close": True,
        }
        shot(page, f"{width}x{height}/{theme}/{slug}")
    if width > 639:
        enter(dialog, "一般")
        expect(dialog.get_by_role("button", name="儲存", exact=True)).to_have_count(0)
        expect(dialog.get_by_role("button", name="還原預設", exact=True)).to_have_count(0)


@pytest.mark.parametrize("width,height", [(1280, 800), (390, 844)])
def test_settings_focus_and_back(page, login, width, height):
    page.set_viewport_size({"width": width, "height": height})
    login()
    opener, dialog = open_settings(page)
    page.keyboard.press("Tab")
    assert page.evaluate("() => !!document.activeElement?.closest('dialog')")
    page.keyboard.press("Shift+Tab")
    assert page.evaluate("() => !!document.activeElement?.closest('dialog')")
    if width <= 639:
        enter(dialog, "一般")
        expect(dialog.get_by_role("button", name="返回設定分類")).to_be_focused()
        page.keyboard.press("Escape")
        expect(dialog.get_by_role("navigation", name="設定分類")).to_be_visible()
        assert dialog_name(dialog) == "設定"
        expect(dialog.get_by_role("button", name="一般", exact=True)).to_be_focused()
        page.keyboard.press("Escape")
    else:
        page.keyboard.press("Escape")
    expect(dialog).to_be_hidden()
    expect(opener).to_be_focused()


def test_appearance_save_reset_and_failure(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    opener, dialog = open_settings(page)
    enter(dialog, "外觀")
    css = page.locator("#settings-custom-css")
    css.fill(".prose { color: pink; }")
    shot(page, "appearance/before-save")
    dialog.get_by_role("button", name="儲存", exact=True).click()
    expect(dialog.get_by_text("已儲存", exact=True)).to_be_visible()
    shot(page, "appearance/after-save")
    dialog.get_by_role("button", name="關閉", exact=True).click()
    expect(opener).to_be_focused()
    page.reload()
    expect(page.get_by_role("button", name="建立新會話", exact=True)).to_be_visible()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    expect(css).to_have_value(".prose { color: pink; }")
    css.fill(".prose { color: blue; }")
    dialog.get_by_role("button", name="還原預設", exact=True).click()
    expect(css).to_have_value("")
    shot(page, "appearance/reset-unsaved")
    dialog.get_by_role("button", name="關閉", exact=True).click()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    expect(css).to_have_value(".prose { color: pink; }")
    css.fill(".prose { color: orange; }")

    def fail_put(route):
        if route.request.method == "PUT":
            route.fulfill(status=500, content_type="application/json", body='{"error":"伺服器未存到"}')
        else:
            route.continue_()

    page.route("**/settings/appearance", fail_put)
    dialog.get_by_role("button", name="儲存", exact=True).click()
    expect(dialog.get_by_role("alert")).to_contain_text("伺服器未存到")
    expect(css).to_have_value(".prose { color: orange; }")
    shot(page, "appearance/save-failed")
    page.unroute("**/settings/appearance", fail_put)
    dialog.get_by_role("button", name="儲存", exact=True).click()
    expect(dialog.get_by_text("已儲存", exact=True)).to_be_visible()
    page.reload()
    expect(page.get_by_role("button", name="建立新會話", exact=True)).to_be_visible()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    expect(css).to_have_value(".prose { color: orange; }")


def test_general_keeps_its_own_save(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "一般")
    expect(dialog.get_by_role("button", name="儲存", exact=True)).to_have_count(0)
    expect(dialog.get_by_role("button", name="還原預設", exact=True)).to_have_count(0)
    # 一般頁只放常用的幾項，模型清單在最上面；全域指令搬到「Agent 指令」
    first = dialog.locator(".ra-set-group-title").first
    expect(first).to_have_text("模型")
    expect(dialog.get_by_role("button", name="重新抓取模型清單")).to_be_in_viewport()
    expect(dialog.get_by_role("button", name="儲存全域指令")).to_have_count(0)
    enter(dialog, "Agent 指令")
    expect(dialog.get_by_role("button", name="儲存全域指令")).to_be_visible()
    enter(dialog, "一般")
    box = page.locator("#vscode-no-admin")
    expect(box).to_be_enabled()
    with page.expect_response(lambda r: r.url.endswith("/settings/general") and r.request.method == "PUT") as saved:
        box.check()
    assert saved.value.ok
    page.reload()
    expect(page.get_by_role("button", name="建立新會話", exact=True)).to_be_visible()
    _, dialog = open_settings(page)
    enter(dialog, "一般")
    expect(page.locator("#vscode-no-admin")).to_be_checked()
    shot(page, "general/immediate-save")


def test_secondary_sections(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "分享")
    expect(dialog.get_by_role("button", name=re.compile("^結束全部"))).to_be_visible()
    empty = dialog.get_by_text("沒有進行中的分享。在會話頂欄按「分享」建立。")
    expect(empty.or_(dialog.locator("[data-share-id]").first)).to_be_visible()
    shot(page, "states/shares-empty" if empty.count() else "states/shares")
    enter(dialog, "系統資源與日誌")
    expect(dialog.get_by_text("CPU", exact=True)).to_be_visible()
    expect(dialog.get_by_text("記憶體", exact=True)).to_be_visible()
    shot(page, "states/system")
    dialog.get_by_role("tab", name="日誌", exact=True).click()
    expect(dialog.get_by_role("button", name="暫停", exact=True)).to_be_visible()
    expect(dialog.get_by_text(re.compile("連線中…|已連線|沒有符合的日誌")).first).to_be_visible()
    shot(page, "states/logs")
    enter(dialog, "關於與更新")
    expect(dialog.get_by_text(re.compile("不會安裝或重新啟動|請由主機管理者更新|請自行重新整理"))).to_be_visible()
    expect(dialog.get_by_role("button", name=re.compile("下載|重新啟動|確定重新啟動"))).to_have_count(0)
    shot(page, "states/update-web")


def _assert_ratio(sample, theme, state):
    assert sample["ratio"] >= 4.5, {"theme": theme, "state": state, **sample}


def test_settings_contrast_spacing_and_focus(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "一般")
    # 一般頁每組只有一列，組內最後一列本來就不畫底線；這裡只量留白，底線看外觀頁
    general = group_gaps(page, "以一般使用者權限開啟 VSCode")
    assert general["titleGap"] >= 16 and general["groupGap"] >= 16, general
    shot(page, "desktop/general")
    enter(dialog, "外觀")
    appearance = group_gaps(page, "Markdown 顏色")
    assert appearance["titleGap"] >= 16 and appearance["groupGap"] >= 16, appearance
    assert appearance["border"] >= 1, appearance
    shot(page, "desktop/appearance")
    save = dialog.get_by_role("button", name="儲存", exact=True)
    _assert_ratio(paint_contrast(page, "儲存"), "dark", "rest")
    save.hover()
    _assert_ratio(paint_contrast(page, "儲存"), "dark", "hover")
    dialog.get_by_role("button", name="關閉", exact=True).focus()
    page.keyboard.press("Tab")
    outline = page.evaluate(
        """() => {
          const el = document.activeElement;
          const s = getComputedStyle(el);
          return {text: (el.textContent || '').trim(), style: s.outlineStyle, width: parseFloat(s.outlineWidth) || 0};
        }"""
    )
    assert outline["text"] == "儲存", outline
    assert outline["style"] != "none" and outline["width"] >= 1, outline
    dialog.get_by_role("radio", name="淺色", exact=True).click()
    expect(page.locator("html")).to_have_attribute("data-theme", "light")
    _assert_ratio(paint_contrast(page, "儲存"), "light", "rest")
    save.hover()
    _assert_ratio(paint_contrast(page, "儲存"), "light", "hover")
    page.set_viewport_size({"width": 390, "height": 844})
    expect(dialog.get_by_role("heading", name="外觀", exact=True)).to_be_visible()
    assert dialog_name(dialog) == "外觀"
    assert save.bounding_box()["height"] >= 47
    shot(page, "mobile/appearance")
    enter(dialog, "Agent 指令")
    assert dialog_name(dialog) == "Agent 指令"
    instruction = dialog.get_by_role("button", name="儲存全域指令")
    assert instruction.bounding_box()["height"] >= 47
    shot(page, "mobile/general")


def test_settings_reflow_at_200(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    zoom = page.context.new_cdp_session(page)
    try:
        zoom.send("Emulation.setDeviceMetricsOverride", {
            "width": 640,
            "height": 400,
            "deviceScaleFactor": 2,
            "mobile": False,
        })
        viewport = page.evaluate("() => ({w: innerWidth, h: innerHeight, dpr: devicePixelRatio})")
        assert viewport == {"w": 640, "h": 400, "dpr": 2}, viewport
        reach = page.evaluate(
            """() => {
              const dialog = document.querySelector('dialog.ra-dialog-settings');
              const pick = (name) => [...dialog.querySelectorAll('button')].find((b) => (b.textContent || '').trim() === name);
              const close = pick('關閉');
              const save = pick('儲存');
              const d = dialog.getBoundingClientRect();
              const boxes = [close, save].map((el) => el.getBoundingClientRect());
              const h = innerHeight;
              const w = innerWidth;
              const seen = (b) => b.top >= -1 && b.bottom <= h + 1 && b.left >= -1 && b.right <= w + 1
                && b.top >= d.top - 1 && b.bottom <= d.bottom + 1;
              return {
                dialog: d.top >= -1 && d.bottom <= h + 1 && d.left >= -1 && d.right <= w + 1,
                close: seen(boxes[0]),
                save: seen(boxes[1]),
                dialogBottom: d.bottom,
                closeBottom: boxes[0].bottom,
                saveBottom: boxes[1].bottom,
              };
            }"""
        )
        assert reach["dialog"] and reach["close"] and reach["save"], reach
        shot(page, "zoom-200/reflow")
    finally:
        zoom.send("Emulation.clearDeviceMetricsOverride")
        zoom.detach()


LONG_SHARE = "設定分享長名稱驗收" + ("欄位" * 12)
SHORT_SHARE = "已撤銷對照室"


def _api(response):
    if response.ok:
        if response.status == 204:
            return None
        return response.json()
    raise AssertionError(f"{response.status} {response.text()}")


def test_settings_real_shares(page, login):
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    headers = {"Content-Type": "application/json", "Authorization": "Bearer " + page.evaluate("localStorage.getItem(WEB_SESSION_STORAGE_KEY)")}
    active_session = _api(page.request.post(
        page.url.rstrip("/") + "/sessions",
        data=json.dumps({"name": LONG_SHARE, "agent_type": "claude"}),
        headers=headers,
    ))
    ended_session = _api(page.request.post(
        page.url.rstrip("/") + "/sessions",
        data=json.dumps({"name": SHORT_SHARE, "agent_type": "claude"}),
        headers=headers,
    ))
    _api(page.request.post(
        page.url.rstrip("/") + f"/sessions/{active_session['id']}/shares",
        data=json.dumps({"ttl": 3600, "role": "viewer", "mode": "live"}),
        headers=headers,
    ))
    ended = _api(page.request.post(
        page.url.rstrip("/") + f"/sessions/{ended_session['id']}/shares",
        data=json.dumps({"ttl": 3600, "role": "viewer", "mode": "live"}),
        headers=headers,
    ))
    revoked = page.request.delete(page.url.rstrip("/") + f"/shares/{ended['id']}", headers=headers)
    assert revoked.status == 204

    def show(width, height):
        page.evaluate("() => document.querySelector('dialog.ra-dialog-settings')?.close()")
        page.set_viewport_size({"width": width, "height": height})
        _, dialog = open_settings(page)
        enter(dialog, "分享")
        expect(dialog.locator("[data-share-id]", has_text=LONG_SHARE)).to_be_visible()
        return dialog

    dialog = show(390, 844)
    assert dialog_name(dialog) == "分享"
    expect(dialog.locator("[data-share-id]", has_text=SHORT_SHARE)).to_have_count(0)
    dialog.get_by_role("button", name="已結束", exact=True).click()
    ended_row = dialog.locator("[data-share-id]", has_text=SHORT_SHARE)
    expect(ended_row).to_be_visible()
    expect(ended_row).to_contain_text("已結束")
    expect(dialog.locator("[data-share-id]", has_text=LONG_SHARE)).to_have_count(0)
    dialog.get_by_role("button", name="全部", exact=True).click()
    expect(dialog.locator("[data-share-id]", has_text=LONG_SHARE)).to_be_visible()
    expect(ended_row).to_be_visible()

    def rows_fit(dialog):
        fit = page.evaluate(
            """() => {
              const dialog = document.querySelector('dialog.ra-dialog-settings');
              const d = dialog.getBoundingClientRect();
              // 已結束的分享只留狀態列，沒有連結可複製
              return [...dialog.querySelectorAll('[data-share-id]')].filter((row) => row.querySelector('button[aria-label="複製連結"]')).map((row) => {
                const copy = row.querySelector('button[aria-label="複製連結"]');
                copy.scrollIntoView({block: 'nearest', inline: 'nearest'});
                const b = copy.getBoundingClientRect();
                const r = row.getBoundingClientRect();
                return {
                  scroll: row.scrollWidth <= row.clientWidth + 1,
                  right: r.right <= d.right + 1,
                  copyHeight: b.height,
                  enabled: !copy.disabled,
                  copyInside: b.left >= d.left - 1 && b.right <= d.right + 1 && b.bottom > 0 && b.top < innerHeight,
                };
              });
            }"""
        )
        assert fit and all(item["scroll"] and item["right"] and item["enabled"] and item["copyInside"] and item["copyHeight"] >= 47 for item in fit), fit
        return fit

    rows_fit(dialog)
    dialog.locator("[data-share-id]", has_text=LONG_SHARE).get_by_role("button", name="複製連結", exact=True).click()
    shot(page, "mobile/shares")
    dialog = show(320, 640)
    assert dialog_name(dialog) == "分享"
    dialog.get_by_role("button", name="全部", exact=True).click()
    rows_fit(dialog)
    shot(page, "320/shares")


@pytest.mark.parametrize("width,height", [(1280, 800), (390, 844)])
def test_agent_profile_form_opens_in_place(page, login, width, height):
    """新增帳號的表單要在按下的那一組裡、看得到，焦點在第一欄；取消後焦點回到新增鈕。"""
    page.set_viewport_size({"width": width, "height": height})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "Agent 帳號")
    claude = dialog.locator(".ra-set-group").filter(
        has=page.locator(".ra-set-group-title", has_text=re.compile("^Claude$")))
    add = claude.get_by_role("button", name=re.compile("新增 Claude 帳號"))
    add.click()
    form = dialog.get_by_role("form", name="新增帳號")
    expect(form).to_be_visible()
    expect(claude.get_by_role("form", name="新增帳號")).to_have_count(1)
    expect(form).to_be_in_viewport()
    expect(form.get_by_role("textbox").first).to_be_focused()
    shot(page, f"agent-profile/{width}-add")
    form.get_by_role("button", name="取消", exact=True).click()
    expect(form).to_have_count(0)
    expect(add).to_be_focused()


NARROW_SECTIONS = ["Agent 帳號", "MCP", "登入與鎖定", "伺服器"]


@pytest.mark.parametrize("width,height", [(390, 844), (320, 640)])
def test_settings_rows_do_not_squeeze_on_phone(page, login, width, height):
    """長路徑、IP 清單、網址、長選單不能把說明擠成一字一行，也不能超出對話框。"""
    page.set_viewport_size({"width": width, "height": height})
    login()
    _, dialog = open_settings(page)
    for label in NARROW_SECTIONS:
        enter(dialog, label)
        expect(dialog.locator(".ra-set-body").first).to_be_visible()
        result = page.evaluate(
            """() => {
              const dialog = document.querySelector('dialog.ra-dialog-settings');
              const d = dialog.getBoundingClientRect();
              const outside = [...dialog.querySelectorAll('.ra-set-body *')]
                .filter((el) => { const r = el.getBoundingClientRect(); return r.width && r.right > d.right + 1; })
                .map((el) => (el.textContent || '').trim().slice(0, 40));
              const narrow = [...dialog.querySelectorAll('.ra-set-row:not(.stack) > .ra-set-text')]
                .filter((el) => el.textContent.trim() && el.getBoundingClientRect().width < 120)
                .map((el) => el.textContent.trim().slice(0, 40));
              return {outside: outside.slice(0, 5), narrow: narrow.slice(0, 5)};
            }"""
        )
        assert result == {"outside": [], "narrow": []}, (label, result)
        shot(page, f"narrow/{width}/{label}")


DIVIDER_GAPS = "\n".join(
    line for line in (Path(__file__).with_name("divider_gaps.js")).read_text(encoding="utf-8").splitlines()
    if not line.startswith("//")
)
ALL_SECTIONS = ["一般", "外觀", "通知", "Agent 帳號", "Agent 指令", "權限與自動化", "MCP", "分享", "登入與鎖定", "伺服器", "系統資源與日誌", "關於與更新"]


@pytest.mark.parametrize("width,height,theme", [(1280, 800, "dark"), (390, 844, "light")])
def test_settings_controls_clear_dividers(page, login, width, height, theme):
    """下拉選單、按鈕、開關、輸入框不能貼著設定列的分隔線（例如沒有說明文字的子設定列）。"""
    page.set_viewport_size({"width": width, "height": height})
    login()
    _, dialog = open_settings(page)
    enter(dialog, "外觀")
    dialog.get_by_role("radio", name="淺色" if theme == "light" else "深色", exact=True).click()
    found = {}
    for label in ALL_SECTIONS:
        enter(dialog, label)
        if dialog.get_by_role("button", name="返回設定分類").count():
            assert dialog_name(dialog) == label
        page.wait_for_timeout(400)
        if label == "伺服器":
            dialog.get_by_role("button", name="檢查", exact=True).click()
            expect(dialog.get_by_role("button", name="檢查", exact=True)).to_be_enabled(timeout=20000)
        wait_animations(page)
        gaps = page.evaluate(DIVIDER_GAPS, {"root": "dialog.ra-dialog-settings", "minGap": 4})
        if gaps:
            found[label] = gaps
        shot(page, f"divider-gaps/{width}-{theme}/{label}")
    assert found == {}


def test_custom_app_name_and_tab_title(page, login):
    """名稱與分頁標題存伺服器：清掉本機快取後重新載入仍在；留空退回 MiniApp；長名稱在 320px 不撐破標題列。"""
    page.set_viewport_size({"width": 1280, "height": 800})
    login()
    expect(page).to_have_title(re.compile(r"MiniApp$"))

    def save(name, tab):
        _, dialog = open_settings(page)
        enter(dialog, "外觀")
        dialog.get_by_label("左上角名稱").fill(name)
        expect(dialog.get_by_label("分頁標題")).to_have_attribute("placeholder", name or "MiniApp")
        dialog.get_by_label("分頁標題").fill(tab)
        shot(page, f"titles-{len(name)}")
        dialog.get_by_role("button", name="儲存", exact=True).click()
        expect(dialog.get_by_text("已儲存")).to_be_visible()
        dialog.get_by_role("button", name="關閉", exact=True).click()

    header = page.locator(".ra-session-list-header .ra-display")
    try:
        save("家裡主機", "")
        expect(header).to_have_text("家裡主機")
        expect(page).to_have_title(re.compile(r"家裡主機$"))
        save("家裡主機", "工作用")
        expect(page).to_have_title(re.compile(r"工作用$"))

        page.evaluate("localStorage.removeItem('cc_appearance_v1')")
        page.reload()
        expect(header).to_have_text("家裡主機")
        expect(page).to_have_title(re.compile(r"工作用$"))

        save("很長的名稱" * 12, "")
        page.set_viewport_size({"width": 320, "height": 640})
        expect(header).to_be_visible()
        shot(page, "titles-long-320")
        fit = header.evaluate(
            """el => {
              const row = el.closest('.ra-session-list-header');
              const last = [...row.querySelectorAll('button')].pop().getBoundingClientRect();
              return {cut: el.scrollWidth > el.clientWidth, inside: last.right <= innerWidth && row.scrollWidth <= row.clientWidth + 1};
            }"""
        )
        assert fit == {"cut": True, "inside": True}
        page.set_viewport_size({"width": 1280, "height": 800})
    finally:
        page.set_viewport_size({"width": 1280, "height": 800})
        save("", "")
    expect(header).to_have_text("MiniApp")
    expect(page).to_have_title(re.compile(r"MiniApp$"))
