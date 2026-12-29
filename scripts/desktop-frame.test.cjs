const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// 自製標題列何時啟用。按鈕、縮放與拖曳要有真的版面與視窗，另以瀏覽器／桌面程式驗證。
const repo = path.join(__dirname, '..');
const read = (p) => fs.readFileSync(path.join(repo, p), 'utf8');
const source = read('internal/static/js/desktop-frame.js');

function boot({ webview = true, pathname = '/', top = true, remembered = false } = {}) {
  const store = new Map(remembered ? [['cc_desktop_frame', '1']] : []);
  const win = new EventTarget();
  const bars = [];
  const node = { setAttribute() {}, querySelector: () => node, querySelectorAll: () => [] };
  Object.assign(win, {
    location: { pathname }, innerWidth: 1000, innerHeight: 700, screen: { availWidth: 1920, availHeight: 1040 },
    sessionStorage: { getItem: (k) => store.get(k) ?? null, setItem: (k, v) => store.set(k, v) },
    document: { documentElement: { dataset: {} }, body: { append: (b) => bars.push(b) }, createElement: () => Object.create(node), addEventListener() {} },
  });
  win.window = win;
  win.top = top ? win : {};
  if (webview) win.chrome = { webview: { postMessage() {} } };
  vm.runInNewContext(source, win);
  return { bars, store, notify: () => win.dispatchEvent(new Event('desktop-frame')) };
}

const desktop = boot();
assert.equal(desktop.bars.length, 0, '只有 WebView2 還不夠：Telegram 桌面版也是');
desktop.notify();
desktop.notify();
assert.equal(desktop.bars.length, 1, '收到通知才出現，重複通知不會多畫');
assert.equal(desktop.store.get('cc_desktop_frame'), '1');
assert.equal(boot({ remembered: true }).bars.length, 1, '重新整理後立刻出現');
for (const off of [{ webview: false }, { pathname: '/share/x' }, { top: false }]) {
  const page = boot({ ...off, remembered: true });
  page.notify();
  assert.equal(page.bars.length, 0, JSON.stringify(off));
}

// 兩端約定：前端送出的每個動作 Go 都有處理，通知事件名稱一致。
const go = read('cmd/desktop/frame_windows.go');
for (const k of ['minimise', 'maximise', 'close']) assert.ok(source.includes(`${k}: '`) && go.includes(`"window:${k}"`), k);
assert.ok(go.includes('new Event("desktop-frame")'));
assert.match(read('cmd/desktop/main_windows.go'), /Frameless:\s+true/);

console.log('desktop-frame tests passed');
