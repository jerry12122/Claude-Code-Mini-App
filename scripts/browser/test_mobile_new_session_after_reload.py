"""#83：手機版重新整理後，按「+」要能打開新建會話。

沿用 conftest 的隔離正式版 server。尺寸模擬不等於手機真機。

    python -m pytest scripts/browser/test_mobile_new_session_after_reload.py -q --browser-channel chrome
"""
from playwright.sync_api import expect


PHONE = {"width": 390, "height": 844}
DESKTOP = {"width": 1280, "height": 800}


def _login_at(page, login, size):
    page.set_viewport_size(size)
    login()
    expect(page.get_by_role("button", name="建立新會話", exact=True)).to_be_visible()


def _plus(page):
    return page.get_by_role("button", name="建立新會話", exact=True)


def _assert_composer(page):
    expect(page.get_by_text("新建會話", exact=True)).to_be_visible()


def _cancel_composer(page):
    page.locator('button[aria-label="取消"]').click()
    expect(_plus(page)).to_be_visible()
    expect(page.get_by_text("新建會話", exact=True)).to_have_count(0)


def test_plus_opens_composer_without_reload(page, login):
    """對照：沒重新整理時，手機按「+」本來就能打開新建會話。"""
    _login_at(page, login, PHONE)
    _plus(page).click()
    _assert_composer(page)


def test_plus_opens_composer_after_reload_on_list(page, login):
    """清單上重新整理後按「+」，新建會話要出來。"""
    _login_at(page, login, PHONE)
    page.reload()
    expect(_plus(page)).to_be_visible()
    _plus(page).click()
    _assert_composer(page)


def test_plus_opens_composer_after_reload_from_composer(page, login):
    """打開新建畫面後重新整理，回到清單再按「+」，新建會話要出來。"""
    _login_at(page, login, PHONE)
    _plus(page).click()
    _assert_composer(page)

    page.reload()
    expect(_plus(page)).to_be_visible()

    _plus(page).click()
    _assert_composer(page)


def test_plus_opens_composer_after_reload_from_chat(page, login):
    """進一個會話後重新整理，回到清單再按「+」，新建會話要出來。"""
    _login_at(page, login, PHONE)
    _plus(page).click()
    page.get_by_placeholder("會話名稱（選填，留空自動產生）").fill("reload-plus")
    page.get_by_role("button", name="建立", exact=True).click()
    expect(page.locator("textarea[data-chat-input]")).to_be_enabled()

    page.reload()
    back = page.get_by_role("button", name="回到會話列表")
    plus = _plus(page)
    expect(back.or_(plus).first).to_be_visible()
    if back.count() and back.first.is_visible():
        back.first.click()
    expect(plus).to_be_visible()

    _plus(page).click()
    _assert_composer(page)


def test_composer_cancel_and_browser_back_return_to_list_after_reload(page, login):
    """重新整理後打開新建畫面，取消與瀏覽器返回都要回到清單。"""
    _login_at(page, login, PHONE)
    _plus(page).click()
    _assert_composer(page)
    page.reload()
    expect(_plus(page)).to_be_visible()

    _plus(page).click()
    _assert_composer(page)
    _cancel_composer(page)

    _plus(page).click()
    _assert_composer(page)
    page.go_back()
    expect(_plus(page)).to_be_visible()
    expect(page.get_by_text("新建會話", exact=True)).to_have_count(0)


def test_desktop_plus_still_works_after_reload(page, login):
    """桌面版重新整理後按「+」不受影響。"""
    _login_at(page, login, DESKTOP)
    page.reload()
    expect(_plus(page)).to_be_visible()
    _plus(page).click()
    _assert_composer(page)
