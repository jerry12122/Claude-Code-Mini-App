const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// 桌面版資料夾選擇：Go 端注入的 bridge 腳本（internal/folderpick）與前端的 core/desktopFolder.js。
const repo = path.join(__dirname, '..');
const goSource = fs.readFileSync(path.join(repo, 'internal/folderpick/folderpick.go'), 'utf8');
const coreSource = fs.readFileSync(path.join(repo, 'internal/static/js/core/desktopFolder.js'), 'utf8');

const OWNER = 'http://127.0.0.1:8080';

function bridgeScript(origin) {
  const m = goSource.match(/func BridgeScript[\s\S]*?return `([\s\S]*?)` \+ string\(origin\) \+ `([\s\S]*?)`\n}/);
  assert.ok(m, 'BridgeScript 的 JS 應能從 Go 原始碼取出');
  return m[1] + JSON.stringify(origin) + m[2];
}

function resultScript(result) {
  const m = goSource.match(/func ResultScript[\s\S]*?return `([\s\S]*?)` \+ string\(raw\) \+ `([\s\S]*?)`\n}/);
  assert.ok(m, 'ResultScript 的 JS 應能從 Go 原始碼取出');
  return m[1] + JSON.stringify(result) + m[2];
}

function makePage({ origin = OWNER, pathname = '/', top = true, webview = true } = {}) {
  const posted = [];
  const win = new EventTarget();
  win.top = top ? win : {};
  win.location = { origin, pathname };
  win.CustomEvent = CustomEvent;
  if (webview) win.chrome = { webview: { postMessage: (m) => posted.push(m) } };
  const ctx = vm.createContext(win);
  win.window = win;
  // vm 的 global 就是 win：腳本裡的 window、location、CustomEvent 都指向它。
  ctx.window = win;
  ctx.Promise = Promise;
  ctx.JSON = JSON;
  ctx.Object = Object;
  ctx.String = String;
  return { win, ctx, posted, run: (src) => vm.runInContext(src, ctx) };
}

// 1. 只有本機首頁的頂層頁面會裝 bridge。
{
  const cases = [
    { name: '分享頁', opts: { pathname: '/share/abc' } },
    { name: '子框架', opts: { top: false } },
    { name: '別的 origin', opts: { origin: 'http://evil.test' } },
    { name: '沒有 WebView2', opts: { webview: false } },
  ];
  for (const c of cases) {
    const page = makePage(c.opts);
    page.run(bridgeScript(OWNER));
    assert.equal(page.win.__desktopFolderPicker, undefined, `${c.name} 不應有 bridge`);
  }
}

(async () => {
  // 2. 首頁裝 bridge，pick 送出訊息、結果事件回來後 resolve，未知 id 被忽略。
  {
    const page = makePage();
    let announced = 0;
    page.win.addEventListener('desktop-folder-bridge', () => { announced += 1; });
    page.run(bridgeScript(OWNER));
    page.run(bridgeScript(OWNER)); // 每次導航完成都會注入，重複注入不重裝
    assert.equal(announced, 1);
    assert.equal(typeof page.win.__desktopFolderPicker.pick, 'function');
    assert.ok(Object.isFrozen(page.win.__desktopFolderPicker));

    const p1 = page.win.__desktopFolderPicker.pick('D:\\work');
    const p2 = page.win.__desktopFolderPicker.pick(42);
    assert.equal(page.posted.length, 2);
    assert.deepEqual(JSON.parse(page.posted[0].slice('pick-folder:'.length)), { id: 1, dir: 'D:\\work' });
    assert.deepEqual(JSON.parse(page.posted[1].slice('pick-folder:'.length)), { id: 2, dir: '' });
    assert.ok(page.posted.every((m) => m.startsWith('pick-folder:')));

    page.run(resultScript({ id: 99, status: 'picked', path: 'X:\\nope' }));
    page.run(resultScript({ id: 2, status: 'cancelled' }));
    page.run(resultScript({ id: 1, status: 'picked', path: 'D:\\work\\repo' }));
    assert.deepEqual({ ...(await p1) }, { status: 'picked', path: 'D:\\work\\repo' });
    assert.deepEqual({ ...(await p2) }, { status: 'cancelled', path: '' });

    // 很長的路徑在送出前截斷。
    page.win.__desktopFolderPicker.pick('a'.repeat(5000));
    assert.equal(JSON.parse(page.posted[2].slice('pick-folder:'.length)).dir.length, 1024);
  }

  // 3. 沒有 bridge 的頁面不會派發結果事件。
  {
    const page = makePage({ pathname: '/share/x' });
    let fired = 0;
    page.win.addEventListener('desktop-folder-picked', () => { fired += 1; });
    page.run(resultScript({ id: 1, status: 'picked', path: 'C:\\' }));
    assert.equal(fired, 0);
  }

  // 4. core/desktopFolder.js：沒有 bridge 時回 unavailable；有 bridge 時正規化結果、錯誤變成 error。
  {
    const win = {};
    const ctx = vm.createContext({ window: win, Promise });
    vm.runInContext(coreSource, ctx);
    assert.equal(ctx.desktopFolderPickerReady(), false);
    assert.deepEqual({ ...(await ctx.pickDesktopFolder('C:\\')) }, { status: 'unavailable', path: '' });

    const asked = [];
    win.__desktopFolderPicker = { pick: (dir) => { asked.push(dir); return Promise.resolve({ status: 'picked', path: 'C:\\a' }); } };
    assert.equal(ctx.desktopFolderPickerReady(), true);
    assert.deepEqual({ ...(await ctx.pickDesktopFolder('  C:\\x  ')) }, { status: 'picked', path: 'C:\\a' });
    assert.deepEqual(asked, ['C:\\x']);

    win.__desktopFolderPicker = { pick: () => Promise.reject(new Error('boom')) };
    assert.deepEqual({ ...(await ctx.pickDesktopFolder()) }, { status: 'error', path: '' });
    win.__desktopFolderPicker = { pick: () => Promise.resolve(null) };
    assert.deepEqual({ ...(await ctx.pickDesktopFolder()) }, { status: 'error', path: '' });
  }

  console.log('desktop-folder-picker: ok');
})().catch((err) => { console.error(err); process.exit(1); });
