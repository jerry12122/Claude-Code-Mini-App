"""真 DOM：工作室的批准卡（刪除成員等需要使用者回答的操作）。

重用 test_room_queue_edit 的 server／tempDB／fake CLI fixture；批准的 REST 由 Go 測試守住，
這裡用路由攔截替身驗證畫面：卡片出現、列出對象與後果、批准／取消送對 body、失敗可見、手機不遮輸入框。
"""
import json
import os
from pathlib import Path

import pytest
from playwright.sync_api import expect

from test_room_queue_edit import _setup, made_rooms  # noqa: F401

OUT = Path(os.environ.get("ROOM_APPROVAL_OUT", "test-results/room-approval"))


@pytest.fixture(scope="session")
def browser_context_args(browser_context_args):
    return {**browser_context_args, "service_workers": "block"}


@pytest.fixture(autouse=True)
def only_loopback(page):
    def gate(route):
        if route.request.url.startswith(("http://127.0.0.1", "ws://127.0.0.1", "data:", "blob:")):
            route.continue_()
        else:
            route.abort()

    page.route("**/*", gate)


class Stub:
    """替身 /rooms/:id/approval：card 為 None 表示沒有待批准；posts 記錄收到的回答。"""

    def __init__(self, page, room):
        self.card = None
        self.posts = []
        self.post_status = 204
        page.route(f"**/rooms/{room}/approval", self.handle)

    def handle(self, route):
        if route.request.method == "GET":
            route.fulfill(status=200, content_type="application/json", body=json.dumps({"approval": self.card}))
            return
        self.posts.append(json.loads(route.request.post_data))
        if self.post_status == 204:
            self.card = None
            route.fulfill(status=204, body="")
        else:
            route.fulfill(status=self.post_status, content_type="application/json", body='{"error":"此批准已回答或已失效"}')


def _card(room, pm, action="delete_sessions"):
    return {
        "id": "ap-1", "action": action, "room_id": room, "pm_id": pm,
        "targets": [{"id": f"id-{i}", "name": f"待刪成員{i}"} for i in range(1, 4)],
        "consequence": "刪除目標 session、訊息、佇列；不刪 provider 本機檔案。",
        "expires_at": "2099-01-01T00:00:00Z",
    }


def _region(screen):
    return screen.get_by_role("region", name="待你確認的操作", exact=True)


def test_card_shows_targets_and_answers(page, login, made_rooms):
    ids, screen, _ = _setup(page, login, made_rooms, "AP-", ("排隊甲",), width=1280)
    stub = Stub(page, ids["room"])
    expect(_region(screen)).to_have_count(0)
    stub.card = _card(ids["room"], ids["pm"])
    region = _region(screen)
    expect(region).to_be_visible(timeout=10000)
    expect(region).to_contain_text("刪除多位成員（3 項）")
    for i in (1, 2, 3):
        expect(region).to_contain_text(f"待刪成員{i}")
    expect(region).to_contain_text("不刪 provider 本機檔案")

    region.get_by_role("button", name="取消").click()
    expect(region).to_have_count(0)
    assert stub.posts == [{"id": "ap-1", "decision": "cancel"}], stub.posts

    stub.card = _card(ids["room"], ids["pm"])
    stub.card["id"] = "ap-2"
    expect(region).to_be_visible(timeout=10000)
    region.get_by_role("button", name="批准").click()
    expect(region).to_have_count(0)
    assert stub.posts[-1] == {"id": "ap-2", "decision": "approve"}, stub.posts


def test_failed_answer_is_visible_and_mobile_keeps_composer(page, login, made_rooms):
    ids, screen, _ = _setup(page, login, made_rooms, "AP2-", ("排隊甲",), width=390)
    page.set_viewport_size({"width": 390, "height": 844})
    stub = Stub(page, ids["room"])
    stub.post_status = 409
    stub.card = _card(ids["room"], ids["pm"])
    region = _region(screen)
    expect(region).to_be_visible(timeout=10000)
    # 手機上卡片不得把輸入框擠出畫面
    textarea = screen.locator("textarea[name=text]")
    box = textarea.bounding_box()
    assert box and box["y"] + box["height"] <= 844, box
    OUT.mkdir(parents=True, exist_ok=True)
    page.screenshot(path=str(OUT / "approval-390.png"))
    region.get_by_role("button", name="批准").click()
    expect(region.get_by_role("alert").filter(has_text="已回答或已失效")).to_be_visible()
    assert stub.posts == [{"id": "ap-1", "decision": "approve"}], stub.posts
    # 失敗後卡片仍在、按鈕可再按（交給後端決定是否過期）
    expect(region.get_by_role("button", name="批准")).to_be_enabled()
