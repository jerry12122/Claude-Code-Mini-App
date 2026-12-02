"""驗證四項頁面回饋：工作概況調寬、聊天標頭固定、對話篩選滾輪且隱藏捲軸、工作室列表狀態燈。"""
import uuid

from playwright.sync_api import expect


def test_ui_feedback_four_fixes(page, login):
    page.set_default_timeout(60000)
    page.set_viewport_size({"width": 1810, "height": 1022})
    login()

    room_name = "回饋室-" + uuid.uuid4().hex[:6]
    chat_name = "一般會話-" + uuid.uuid4().hex[:6]
    created = page.evaluate("""async ({roomName, chatName}) => {
      const post = async (url, body) => {
        const res = await apiFetch(url, {
          method: 'POST',
          headers: {'Content-Type': 'application/json'},
          body: JSON.stringify(body),
        });
        if (!res.ok) throw new Error(await res.text());
        return res.json();
      };
      const chat = await post('/sessions', {name: chatName, agent_type: 'claude', permission_mode: 'default'});
      const pm = await post('/sessions', {name: roomName + '-PM很長的名字用來撐開成員篩選列', agent_type: 'claude', permission_mode: 'default'});
      const members = [{session_id: pm.id, role: 'pm'}];
      for (let i = 0; i < 24; i++) {
        const w = await post('/sessions', {
          name: `${roomName}-成員名稱加長版-${i}`,
          agent_type: 'claude',
          permission_mode: 'default',
        });
        members.push({session_id: w.id, role: 'worker'});
      }
      const room = await post('/rooms', {name: roomName, members});
      return {roomId: room.id, pmId: pm.id, chatId: chat.id};
    }""", {"roomName": room_name, "chatName": chat_name})

    page.reload()

    # 1. 一般聊天標頭：1810x1022 下不應隨滾輪／觸控板上下滑動
    chat_card = page.locator(".ra-session-card:not(.room-list-card)").filter(has_text=chat_name)
    expect(chat_card).to_be_visible()
    chat_card.click()
    header_desk = page.locator(".session-group-content > .flex > .ra-chat-header > .ra-chat-header-desktop")
    expect(header_desk).to_be_visible()

    before_box = header_desk.bounding_box()
    assert before_box is not None
    header_box_center = (before_box["x"] + before_box["width"] / 2, before_box["y"] + before_box["height"] / 2)
    page.mouse.move(*header_box_center)
    page.mouse.wheel(0, 320)
    page.wait_for_timeout(80)
    page.mouse.wheel(0, -180)
    page.wait_for_timeout(80)
    after_box = header_desk.bounding_box()
    scroll_state = page.evaluate("""() => {
      const content = document.querySelector('.session-group-content');
      const chatPane = document.querySelector('.session-group-content > .flex');
      return {
        winY: window.scrollY,
        docOverflow: document.documentElement.scrollHeight - document.documentElement.clientHeight,
        bodyOverflow: document.body.scrollHeight - document.body.clientHeight,
        contentTop: content ? content.scrollTop : -1,
        contentOverflow: content ? content.scrollHeight - content.clientHeight : -1,
        chatOverflow: chatPane ? chatPane.scrollHeight - chatPane.clientHeight : -1,
        overscrollY: getComputedStyle(document.documentElement).overscrollBehaviorY,
      };
    }""")
    assert abs(after_box["y"] - before_box["y"]) < 1, (before_box, after_box)
    assert scroll_state["winY"] == 0, scroll_state
    assert scroll_state["docOverflow"] <= 0, scroll_state
    assert scroll_state["contentTop"] == 0, scroll_state
    assert scroll_state["chatOverflow"] <= 0, scroll_state
    assert scroll_state["overscrollY"] == "none", scroll_state

    # 2. 開啟工作室：驗證對話篩選滾輪橫移＋隱藏捲軸、工作概況可調寬＋雙擊重設
    room_card = page.locator(".room-list-card").filter(has_text=room_name)
    expect(room_card).to_be_visible()
    room_card.locator(".room-list-open").click()
    screen = page.get_by_role("region", name="工作室 " + room_name, exact=True)
    expect(screen).to_be_visible()

    members_full = screen.locator(".room-members-full")
    expect(members_full).to_be_visible()
    filter_metrics = members_full.evaluate("""el => ({
      scrollWidth: el.scrollWidth,
      clientWidth: el.clientWidth,
      scrollLeft: el.scrollLeft,
      scrollbarWidth: getComputedStyle(el).scrollbarWidth,
    })""")
    assert filter_metrics["scrollWidth"] > filter_metrics["clientWidth"] + 20, filter_metrics
    assert filter_metrics["scrollbarWidth"] == "none", filter_metrics
    assert filter_metrics["scrollLeft"] == 0, filter_metrics

    fbox = members_full.bounding_box()
    page.mouse.move(fbox["x"] + fbox["width"] / 2, fbox["y"] + fbox["height"] / 2)
    page.mouse.wheel(0, 240)
    page.wait_for_timeout(80)
    scrolled_left = members_full.evaluate("el => el.scrollLeft")
    assert scrolled_left > 0, f"expected horizontal wheel scroll, got scrollLeft={scrolled_left}"

    # 3. 工作概況側欄調寬
    screen.locator(".room-board-toggle").click()
    board = screen.locator("#room-work-board")
    resizer = screen.locator(".room-board-resizer")
    expect(board).to_be_visible()
    expect(resizer).to_be_visible()

    initial_w = board.bounding_box()["width"]
    assert 278 <= initial_w <= 342, initial_w
    rbox = resizer.bounding_box()
    rx = rbox["x"] + rbox["width"] / 2
    ry = rbox["y"] + rbox["height"] / 2
    page.mouse.move(rx, ry)
    page.mouse.down()
    page.mouse.move(rx - 140, ry, steps=5)
    page.mouse.up()
    resized_w = board.bounding_box()["width"]
    assert resized_w >= initial_w + 100, (initial_w, resized_w)

    # 重整頁面後寬度應保留，雙擊分隔線應重設回預設寬度
    page.reload()
    page.locator(".room-list-card").filter(has_text=room_name).locator(".room-list-open").click()
    screen = page.get_by_role("region", name="工作室 " + room_name, exact=True)
    screen.locator(".room-board-toggle").click()
    expect(screen.locator("#room-work-board")).to_be_visible()
    persisted_w = screen.locator("#room-work-board").bounding_box()["width"]
    assert abs(persisted_w - resized_w) <= 2, (resized_w, persisted_w)
    screen.locator(".room-board-resizer").dblclick()
    reset_w = screen.locator("#room-work-board").bounding_box()["width"]
    assert 278 <= reset_w <= 342, reset_w

    # 4. 工作室列表狀態燈：讓 PM 進入待授權（awaiting_confirm），檢查左側欄 .room-list-open 出現 ra-status-ask
    screen.locator('textarea[name="text"]').fill("PERM")
    screen.get_by_role("button", name="傳給 PM", exact=True).click()
    ask_badge = page.locator(".room-list-card").filter(has_text=room_name).locator(".room-list-open .ra-status-ask")
    expect(ask_badge).to_be_visible(timeout=30000)
    expect(ask_badge).to_have_attribute("aria-label", "待授權")
