"""真 DOM：工作室手動「重新同步」改用既有 showToast('已重新同步')，佇列區不留成功提示。

重用 scripts/browser conftest 與 test_room_queue_edit fixture（127.0.0.1 server／tempDB／fake CLI）。
"""
import json
import os
import re
from pathlib import Path

import pytest
from playwright.sync_api import expect

from test_room_queue_edit import _accept, _block_pm, _setup, made_rooms  # noqa: F401

OUT = Path(os.environ.get("ROOM_QUEUE_NOTIFICATION_OUT", "test-results/room-queue-notification"))
BLOCKED_EXTERNAL = []


@pytest.fixture(scope="session")
def browser_context_args(browser_context_args):
    return {**browser_context_args, "service_workers": "block"}


@pytest.fixture(autouse=True)
def only_loopback(page):
    def gate(route):
        if route.request.url.startswith(("http://127.0.0.1", "ws://127.0.0.1", "data:", "blob:")):
            route.continue_()
        else:
            BLOCKED_EXTERNAL.append(route.request.url)
            route.abort()

    page.route("**/*", gate)


def _toasts(page):
    return page.locator("body > [popover][role=status]", has_text="已重新同步")


def _wait_until(page, pred, timeout_ms=5000):
    steps = max(1, timeout_ms // 50)
    for _ in range(steps):
        if pred():
            return
        page.wait_for_timeout(50)
    assert pred(), "timed out waiting for condition"


def _queue_region(screen):
    return screen.get_by_role("region", name="排隊中的訊息", exact=True)


def _assert_toast_above_composer(page, screen, tag):
    toast = _toasts(page)
    expect(toast).to_have_count(1)
    expect(toast.first).to_be_visible()
    tb = toast.first.bounding_box()
    cb = screen.locator("textarea[name=text]").bounding_box()
    sb = screen.get_by_role("button", name="傳給 PM", exact=True).bounding_box()
    assert tb and cb and sb, (tb, cb, sb)
    # 既有 showToast 不得遮住送出鈕，且為 pointer-events: none 不阻斷 composer 輸入
    assert toast.first.evaluate("el => getComputedStyle(el).pointerEvents") == "none"
    send_overlap = (
        tb["x"] < sb["x"] + sb["width"] and tb["x"] + tb["width"] > sb["x"]
        and tb["y"] < sb["y"] + sb["height"] and tb["y"] + tb["height"] > sb["y"]
    )
    assert not send_overlap, {"toast": tb, "send_button": sb}
    OUT.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(OUT / f"toast-{tag}.png"))
    layout_file = OUT / "toast-layout.json"
    prev = json.loads(layout_file.read_text(encoding="utf-8")) if layout_file.exists() else {}
    prev[tag] = {"toast": tb, "textarea": cb, "send_button": sb}
    layout_file.write_text(json.dumps(prev, ensure_ascii=False, indent=2), encoding="utf-8")


def test_manual_sync_toast_background_zero_and_viewport_layout(page, login, made_rooms):
    """背景 poll 不觸發成功通知；手動成功只出現 1 筆 body toast、0 筆 inline、不遮 composer、可再觸發。"""
    ids, screen, _ = _setup(page, login, made_rooms, "A1-basic-", ("排隊甲",), width=1280)
    page.set_viewport_size({"width": 1280, "height": 800})
    region = _queue_region(screen)
    toasts = _toasts(page)

    # 背景 poll 至少跑過一輪：不得出現成功通知
    page.wait_for_timeout(3500)
    assert toasts.count() == 0
    assert region.get_by_text("已重新同步").count() == 0

    # 手動重新同步成功（1280）：1 toast、0 inline、不遮 composer
    region.get_by_role("button", name="重新同步").click()
    _assert_toast_above_composer(page, screen, "1280")
    assert region.get_by_text("已重新同步").count() == 0
    expect(toasts).to_have_count(0, timeout=5000)

    # 再次手動重新同步（390）：不漏、不重複、不遮 composer
    page.set_viewport_size({"width": 390, "height": 844})
    region.get_by_role("button", name="重新同步").click()
    _assert_toast_above_composer(page, screen, "390")
    page.wait_for_timeout(400)
    assert toasts.count() == 1
    assert region.get_by_text("已重新同步").count() == 0
    expect(toasts).to_have_count(0, timeout=5000)


def test_manual_replaced_by_poll_notifies_once_and_clears_batch_error(page, login, made_rooms):
    """manual 請求被後來 poll 取代時仍只發 1 次 toast，且保留清 batchError 語意。"""
    ids, screen, _ = _setup(page, login, made_rooms, "A1-poll-", ("排隊甲", "排隊乙"))
    region = _queue_region(screen)
    toasts = _toasts(page)

    # 先製造一筆 batchError，確認保留清除語意
    batch_url = f"**/rooms/{ids['room']}/messages/batch"

    def fail_batch(route):
        route.fulfill(status=500, content_type="application/json", body='{"error":"舊批次錯誤"}')

    page.route(batch_url, fail_batch)
    expect(region.get_by_role("button", name="一起送")).to_be_visible()
    region.get_by_role("button", name="一起送").click()
    expect(region.get_by_role("alert")).to_contain_text("舊批次錯誤")
    page.unroute(batch_url, fail_batch)

    # 攔截 queue 請求：第 1 筆（manual）先扣住，觸發 miniapp:rooms-changed 讓第 2 筆（poll）取代它
    queue_url = f"**/rooms/{ids['room']}/queue?*"
    held = []

    def hold_first(route):
        if not held:
            held.append(route)
            return
        route.continue_()

    page.route(queue_url, hold_first)
    region.get_by_role("button", name="重新同步").click()
    expect(region.get_by_text("正在重新同步佇列…")).to_be_visible()
    expect(region.get_by_role("button", name="重新同步中")).to_be_disabled()
    _wait_until(page, lambda: len(held) == 1)

    # 發出 poll 取代進行中的 manual 請求；第 2 筆繼續放行回真後端
    page.evaluate("() => window.dispatchEvent(new Event('miniapp:rooms-changed'))")
    expect(toasts).to_have_count(1, timeout=10000)
    expect(region.get_by_text("舊批次錯誤")).to_have_count(0)
    assert region.get_by_text("已重新同步").count() == 0

    # 確保已中斷／遲到的第 1 筆不會再補吐第二個 toast
    try:
        held[0].abort()
    except Exception:
        pass
    page.unroute(queue_url, hold_first)
    page.wait_for_timeout(500)
    assert toasts.count() <= 1
    expect(toasts).to_have_count(0, timeout=5000)


def test_failure_handoff_stale_and_unmount_never_false_notify(page, login, made_rooms):
    """失敗、失敗後背景 poll、PM handoff／舊 response、卸載都不冒成功；之後手動仍正常通知一次。"""
    ids, screen, _ = _setup(page, login, made_rooms, "A1-err-", ("排隊甲",))
    region = _queue_region(screen)
    toasts = _toasts(page)
    queue_url = f"**/rooms/{ids['room']}/queue?*"

    # 1) 手動失敗：0 toast、保留錯誤與編輯草稿、之後背景 poll 成功也不補噴 toast
    fail_mode = {"active": False}

    def fail_handler(route):
        if fail_mode["active"]:
            route.fulfill(status=500, content_type="application/json", body='{"error":"同步失敗測試"}')
        else:
            route.continue_()

    page.route(queue_url, fail_handler)
    region.get_by_role("button", name="編輯排隊訊息").click()
    draft = screen.locator("form[data-room-queue-edit] textarea")
    draft.fill("失敗時保留的草稿")
    fail_mode["active"] = True
    region.get_by_role("button", name="重新同步").click()
    expect(region.get_by_role("alert")).to_contain_text("同步失敗測試")
    fail_mode["active"] = False
    expect(draft).to_have_value("失敗時保留的草稿")
    assert toasts.count() == 0
    assert region.get_by_text("已重新同步").count() == 0

    # 等一輪背景 poll 自動恢復：錯誤消失但絕不可冒出手動成功 toast
    expect(region.get_by_role("alert")).to_have_count(0, timeout=8000)
    assert toasts.count() == 0
    page.unroute(queue_url, fail_handler)
    screen.locator("form[data-room-queue-edit]").get_by_role("button", name="取消").click()

    # 2) PM handoff + 舊 response 遲到：0 toast、0 舊內容
    held = []

    def hold_old(route):
        if "expected_pm_id=" + ids["pm"] in route.request.url and not held:
            held.append(route)
            return
        route.continue_()

    page.route(queue_url, hold_old)
    region.get_by_role("button", name="重新同步").click()
    expect(region.get_by_text("正在重新同步佇列…")).to_be_visible()
    _wait_until(page, lambda: len(held) == 1)

    # 真正透過 API 交接 PM 給 worker（先結束舊 PM 待授權卡關，等 PM 閒置後讓後端允許交接）
    screen.get_by_role("button", name="拒絕").click()
    new_pm = ids["worker"]
    try:
        status = page.evaluate("""async ({room, name, newPm, oldPm}) => {
          for (let i = 0; i < 40; i++) {
            const r = await apiFetch('/rooms/' + room, {
              method: 'PUT', headers: {'Content-Type': 'application/json'},
              body: JSON.stringify({name, previous_pm_id: oldPm, members: [{session_id: newPm, role: 'pm'}, {session_id: oldPm, role: 'worker'}]})
            });
            if (r.status === 200 || r.status === 204) {
              window.dispatchEvent(new Event('miniapp:rooms-changed'));
              return r.status;
            }
            if (r.status !== 409) return r.status;
            await new Promise(res => setTimeout(res, 500));
          }
          return 409;
        }""", {"room": ids["room"], "name": ids["name"], "newPm": new_pm, "oldPm": ids["pm"]})
        assert status in (200, 204), status
        page.wait_for_timeout(400)
    finally:
        # 放行舊 PM 的遲到成功回應：不可觸發 toast 也不得污染畫面
        try:
            held[0].fulfill(
                status=200,
                content_type="application/json",
                body=f'{{"pm_id":"{ids["pm"]}","queue":[{{"id":9999,"content":"舊PM殘留"}}],"has_more":false,"next_after_id":0,"batch_ready":false}}',
            )
        except Exception:
            pass
        page.unroute(queue_url, hold_old)
    page.wait_for_timeout(500)
    assert toasts.count() == 0
    assert screen.get_by_text("舊PM殘留").count() == 0

    # 3) 交接後再次手動重新同步（先讓新 PM 進入待授權以留住佇列）→ 應成功通知一次
    _block_pm(page, {"pm": new_pm, "room": ids["room"]})
    _accept(page, {"room": ids["room"], "pm": new_pm}, "新PM排隊")
    expect(region.locator("article[data-queued='true']").filter(has_text="新PM排隊")).to_be_visible(timeout=10000)
    region.get_by_role("button", name="重新同步").click()
    expect(toasts).to_have_count(1, timeout=10000)
    assert region.get_by_text("已重新同步").count() == 0
    expect(toasts).to_have_count(0, timeout=5000)

    # 4) 卸載時進行中請求遲到：不冒 toast、不噴 pageerror
    held_unmount = []
    # 扣住這段期間的輪詢及手動請求，避免輪詢在卸載前合法完成手動通知。
    page.route(queue_url, lambda route: held_unmount.append(route))
    region.get_by_role("button", name="重新同步").click()
    expect(region.get_by_text("正在重新同步佇列…")).to_be_visible()
    _wait_until(page, lambda: bool(held_unmount))
    # 切到其他 session 並確認 RoomView 已卸載，再送遲到回應。
    page.locator(".ra-session-card:not(.room-list-card)").first.click()
    expect(region).to_have_count(0)
    for route in held_unmount:
        try:
            route.fulfill(
                status=200,
                content_type="application/json",
                body=f'{{"pm_id":"{new_pm}","queue":[],"has_more":false,"next_after_id":0,"batch_ready":false}}',
            )
        except Exception:
            pass
    page.wait_for_timeout(400)
    assert toasts.count() == 0
