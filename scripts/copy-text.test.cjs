const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/core/toast.js'), 'utf8');

/** 假 DOM：有 modal 開著時，只有 top 裡的元素能取得焦點（其餘是 inert）。execCommand 一律回 true，和瀏覽器一樣。 */
function setup({ modals = [], top = 'body' } = {}) {
  const copied = [];
  const button = { focus() { document.activeElement = button; } };
  const host = (name) => ({ name, appendChild(el) { el.parentNode = this; }, removeChild(el) { el.parentNode = null; } });
  const body = host('body');
  const dialogs = modals.map(host);
  const document = {
    body,
    activeElement: button,
    querySelectorAll: (selector) => (selector === 'dialog:modal' ? dialogs : []),
    createElement: () => ({
      style: {}, setAttribute() {}, select() {}, setSelectionRange() {},
      focus() { if (this.parentNode.name === top) document.activeElement = this; },
    }),
    execCommand() { copied.push(document.activeElement.value || ''); return true; },
  };
  const context = vm.createContext({ document, window: { isSecureContext: false }, navigator: {} });
  vm.runInContext(source, context);
  return { context, copied, document, button };
}

test('HTTP 頁面沒有對話框時可以複製', async () => {
  const { context, copied } = setup();
  assert.equal(await context.copyText('link'), true);
  assert.deepEqual(copied, ['link']);
});

test('HTTP 頁面在對話框裡可以複製，焦點回到原本的按鈕', async () => {
  const { context, copied, document, button } = setup({ modals: ['share'], top: 'share' });
  assert.equal(await context.copyText('link'), true);
  assert.deepEqual(copied, ['link']);
  assert.equal(document.activeElement, button);
});

test('疊了兩層對話框時，用最上層那個，不看 DOM 順序', async () => {
  const { context, copied } = setup({ modals: ['confirm', 'settings'], top: 'confirm' });
  assert.equal(await context.copyText('link'), true);
  assert.deepEqual(copied, ['link']);
});

test('選不到文字時回報失敗，不假裝成功', async () => {
  const { context, copied } = setup({ modals: ['share'], top: 'none' });
  assert.equal(await context.copyText('link'), false);
  assert.deepEqual(copied, []);
});
