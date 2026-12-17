// 手機版返回鍵（useMobileBackNav）：返回鍵回上一層，畫面上的返回按鈕會吃掉多出來的 history，
// 有對話框時先關對話框，Telegram 返回鍵只在清單以外的畫面出現。
// 執行：node scripts/mobile-back-nav.test.cjs
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const test = require('node:test');

const src = fs.readFileSync(path.join(__dirname, '..', 'internal', 'static', 'js', 'hooks', 'mobileBackNav.js'), 'utf8');

function setup() {
  // 依 deps 重跑、帶 cleanup 的最小 hooks 實作
  const slots = [];
  let cursor = 0;
  const pending = [];
  const React = {
    useRef(init) { const i = cursor++; if (!slots[i]) slots[i] = { current: init }; return slots[i]; },
    useEffect(fn, deps) {
      const i = cursor++;
      const prev = slots[i];
      if (prev && deps && prev.deps && deps.length === prev.deps.length && deps.every((d, k) => Object.is(d, prev.deps[k]))) return;
      pending.push(() => {
        if (prev && typeof prev.cleanup === 'function') prev.cleanup();
        slots[i] = { deps, cleanup: fn() };
      });
    },
  };

  const entries = [{ state: null }];
  let index = 0;
  const popQueue = [];
  const listeners = {};
  const history = {
    get state() { return entries[index].state; },
    pushState(state) { entries.splice(index + 1); entries.push({ state }); index += 1; },
    back() { if (index > 0) { index -= 1; popQueue.push(true); } },
    get length() { return entries.length; },
  };
  const dialogs = [];
  const button = {
    visible: false, handlers: [],
    isVisible: false,
    show() { this.visible = true; },
    hide() { this.visible = false; },
    onClick(fn) { this.handlers.push(fn); },
    offClick(fn) { this.handlers = this.handlers.filter((h) => h !== fn); },
    press() { for (const h of [...this.handlers]) h(); },
  };
  const ctx = vm.createContext({
    ...React,
    history,
    location: { href: 'https://example.test/' },
    setTimeout: () => 1,
    clearTimeout() {},
    Event: class { constructor(type, init) { this.type = type; this.cancelable = !!init?.cancelable; this.defaultPrevented = false; } },
    document: { querySelectorAll: (sel) => (sel === 'dialog[open]' ? dialogs.filter((d) => d.open) : []) },
    window: {
      Telegram: { WebApp: { isVersionAtLeast: () => true, BackButton: button } },
      addEventListener(type, fn) { (listeners[type] ||= []).push(fn); },
      removeEventListener(type, fn) { listeners[type] = (listeners[type] || []).filter((f) => f !== fn); },
    },
  });
  vm.runInContext(src, ctx);

  const app = { screen: 'list', ups: 0 };
  const goUp = () => {
    app.ups += 1;
    app.screen = app.screen === 'composer' && app.from ? app.from : 'list';
    render();
  };
  function render(enabled = true) {
    cursor = 0;
    ctx.useMobileBackNav(app.screen, { chat: goUp, room: goUp, composer: goUp }, enabled);
    while (pending.length) pending.shift()();
  }
  function flushPops() {
    while (popQueue.length) {
      popQueue.shift();
      for (const fn of [...(listeners.popstate || [])]) fn();
    }
  }
  function systemBack() { history.back(); flushPops(); }
  function makeDialog(own = false) {
    const d = {
      open: true, closed: 0,
      hasAttribute: (name) => own && name === 'data-own-back',
      dispatchEvent() { return true; },
      close() { this.open = false; this.closed += 1; },
    };
    dialogs.push(d);
    return d;
  }
  return { app, render, history, entries: () => entries, index: () => index, flushPops, systemBack, button, makeDialog };
}

test('進入對話後按手機返回鍵回到清單，不離開 App', () => {
  const t = setup();
  t.render();
  assert.equal(t.history.length, 1);
  t.app.screen = 'chat';
  t.render();
  assert.equal(t.history.state?.miniappNav, true);
  t.systemBack();
  assert.equal(t.app.ups, 1);
  assert.equal(t.app.screen, 'list');
  assert.equal(t.index(), 0, '回到清單後停在第一筆，下一次返回才離開');
});

test('用畫面上的返回按鈕回清單時，吃掉多出來的 history', () => {
  const t = setup();
  t.render();
  t.app.screen = 'chat';
  t.render();
  assert.equal(t.index(), 1);
  t.app.screen = 'list';
  t.render();
  t.flushPops();
  assert.equal(t.index(), 0);
  assert.equal(t.app.ups, 0, '吃掉 history 時不能再觸發回上一層');
});

test('新增 Session 畫面返回後回到原本的對話，history 補回一筆', () => {
  const t = setup();
  t.render();
  t.app.screen = 'chat';
  t.render();
  t.app.from = 'chat';
  t.app.screen = 'composer';
  t.render();
  assert.equal(t.index(), 1, '同一層內換畫面不再多推');
  t.systemBack();
  assert.equal(t.app.screen, 'chat');
  assert.equal(t.history.state?.miniappNav, true, '回到對話後要補回一筆，下一次返回才回清單');
  t.app.from = null;
  t.systemBack();
  assert.equal(t.app.screen, 'list');
});

test('有對話框開著時，返回鍵先關對話框、畫面不動', () => {
  const t = setup();
  t.render();
  t.app.screen = 'chat';
  t.render();
  const d = t.makeDialog();
  t.systemBack();
  assert.equal(d.closed, 1);
  assert.equal(t.app.screen, 'chat');
  assert.equal(t.history.state?.miniappNav, true);
});

test('Telegram 返回鍵：清單隱藏、對話顯示；按下回上一層；工具面板自己處理', () => {
  const t = setup();
  t.render();
  assert.equal(t.button.visible, false);
  t.app.screen = 'chat';
  t.render();
  assert.equal(t.button.visible, true);
  const own = t.makeDialog(true);
  t.button.press();
  assert.equal(t.app.ups, 0, '工具面板開著時不回上一層');
  assert.equal(own.closed, 0);
  own.open = false;
  t.button.press();
  assert.equal(t.app.screen, 'list');
  t.flushPops();
  assert.equal(t.button.visible, false);
  assert.equal(t.button.handlers.length, 0);
});

test('寬螢幕不推 history、不顯示 Telegram 返回鍵', () => {
  const t = setup();
  t.app.screen = 'chat';
  t.render(false);
  assert.equal(t.history.length, 1);
  assert.equal(t.button.visible, false);
});
