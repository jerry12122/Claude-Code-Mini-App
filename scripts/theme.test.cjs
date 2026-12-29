const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/core/core.js'), 'utf8');
const tgSource = fs.readFileSync(path.join(__dirname, '../internal/static/js/core/telegramTheme.js'), 'utf8');
const start = source.indexOf("const THEME_KEY = 'cc_theme_v1'");
const end = source.indexOf('// head inline 已同步 data-theme', start);
assert.ok(start >= 0 && end > start, 'theme block must exist in core.js');

const context = vm.createContext({
  localStorage: {
    _data: {},
    getItem(k) { return Object.prototype.hasOwnProperty.call(this._data, k) ? this._data[k] : null; },
    setItem(k, v) { this._data[k] = String(v); },
    removeItem(k) { delete this._data[k]; },
  },
  window: {
    matchMediaAvailable: true,
    prefersDark: true,
    events: [],
    dispatchEvent(ev) {
      this.events.push(ev);
      return true;
    },
  },
  document: {
    documentElement: { dataset: {}, style: {} },
    getElementById() { return null; },
  },
});
context.window.matchMedia = (q) => ({
  matches: context.window.matchMediaAvailable ? context.window.prefersDark : false,
  addEventListener() {},
  removeEventListener() {},
});
context.CustomEvent = class CustomEvent {
  constructor(type, init) {
    this.type = type;
    this.detail = init && init.detail;
  }
};

vm.runInContext(tgSource, context);
vm.runInContext(source.slice(start, end), context);

assert.match(source, /const THEME_KEY = 'cc_theme_v1'/);
const resolveTheme = context.resolveTheme;
const readThemePref = context.readThemePref;
const setThemePref = context.setThemePref;
assert.equal(typeof resolveTheme, 'function');

// Resolution table (spec)
assert.equal(resolveTheme('dark', false), 'dark');
assert.equal(resolveTheme('light', true), 'light');
assert.equal(resolveTheme('system', false), 'light');
assert.equal(resolveTheme('system', true), 'dark');
assert.equal(resolveTheme('garbage', false), 'dark');
assert.equal(resolveTheme(undefined, false), 'dark');
assert.equal(resolveTheme(null, false), 'dark');

// Default when nothing stored → dark effective (via read + resolve)
context.localStorage._data = {};
assert.equal(readThemePref(), 'dark');
assert.equal(resolveTheme(readThemePref(), false), 'dark');

context.localStorage.setItem('cc_theme_v1', 'light');
assert.equal(readThemePref(), 'light');
assert.equal(resolveTheme(readThemePref(), true), 'light');

context.localStorage.setItem('cc_theme_v1', 'system');
assert.equal(readThemePref(), 'system');

context.localStorage.setItem('cc_theme_v1', 'not-a-theme');
assert.equal(readThemePref(), 'dark');

// system + matchMedia unavailable → dark
assert.equal(resolveTheme('system', null), 'dark');
assert.equal(resolveTheme('system', undefined), 'dark');

// localStorage unavailable
const throwStorage = {
  getItem() { throw new Error('denied'); },
  setItem() { throw new Error('denied'); },
  removeItem() { throw new Error('denied'); },
};
const ctx2 = vm.createContext({
  localStorage: throwStorage,
  window: context.window,
  document: context.document,
  CustomEvent: context.CustomEvent,
});
vm.runInContext(tgSource, ctx2);
vm.runInContext(source.slice(start, end), ctx2);
assert.equal(ctx2.readThemePref(), 'dark');
assert.doesNotThrow(() => ctx2.setThemePref('light'));

// 在 Telegram 裡「跟隨系統」看 Telegram 的 colorScheme，不看 WebView 的 prefers-color-scheme
const tgCalls = [];
const tgWindow = Object.assign({}, context.window, {
  prefersDark: true,
  Telegram: { WebApp: { colorScheme: 'light', setHeaderColor(c) { tgCalls.push(c); } } },
});
tgWindow.matchMedia = () => ({ matches: true, addEventListener() {}, removeEventListener() {} });
const ctx3 = vm.createContext({
  localStorage: context.localStorage,
  window: tgWindow,
  document: { documentElement: { dataset: {}, style: {} }, getElementById() { return null; } },
  CustomEvent: context.CustomEvent,
});
vm.runInContext(tgSource, ctx3);
vm.runInContext(source.slice(start, end), ctx3);
assert.equal(ctx3.getPrefersDark(), false);
ctx3.setThemePref('system');
assert.equal(ctx3.document.documentElement.dataset.theme, 'light');
tgWindow.Telegram.WebApp.colorScheme = 'dark';
ctx3.setThemePref('system');
assert.equal(ctx3.document.documentElement.dataset.theme, 'dark');
// 明確選了淺色就不被 Telegram 蓋掉
ctx3.setThemePref('light');
assert.equal(ctx3.document.documentElement.dataset.theme, 'light');

// 風格：獨立於深淺色，預設與不認得的值都不設 data-skin；localStorage 不可用也不能拋錯
const skinSource = fs.readFileSync(path.join(__dirname, '../internal/static/js/core/skin.js'), 'utf8');
vm.runInContext(skinSource, ctx3);
assert.equal(ctx3.readSkin(), 'default');
ctx3.setSkin('apple');
assert.equal(ctx3.readSkin(), 'apple');
assert.equal(ctx3.localStorage.getItem('cc_skin_v1'), 'apple');
assert.equal(ctx3.document.documentElement.dataset.theme, 'light');
ctx3.setSkin('glass');
assert.equal(ctx3.readSkin(), 'glass');
ctx3.setSkin('garbage');
assert.equal('skin' in ctx3.document.documentElement.dataset, false);
vm.runInContext(skinSource, ctx2);
assert.doesNotThrow(() => ctx2.setSkin('apple'));
// 淺色區塊漏寫顏色時會吃到蘋果深色值，所以兩個區塊的顏色變數要對得起來
const skinsCss = fs.readFileSync(path.join(__dirname, '../internal/static/js/skins.css'), 'utf8').replace(/\r\n/g, '\n');
const skinVars = (selector) => {
  const at = skinsCss.indexOf(`\n${selector} {`);
  assert.ok(at >= 0, selector);
  const body = skinsCss.slice(at, skinsCss.indexOf('}\n', at));
  return new Set([...body.matchAll(/(--[\w-]+): (?=[\d.])/g)].map((m) => m[1]));
};
const skinLight = skinVars('html[data-skin][data-theme="light"]');
// 液態玻璃的聊天區會墊到輸入區底下；輸入區沒有定位的話，外掛面板的按鈕會被聊天區擋住點擊
assert.match(skinsCss, /html\[data-skin="glass"\] \.ra-chat-composer \{ position: relative; \}/);
for (const name of skinVars('html[data-skin]')) assert.ok(skinLight.has(name), `淺色缺 ${name}`);

// 自製主題：以內建風格為底；重新載入時換成新內容、寫壞時維持原樣、被移除就退回底下的風格
(async () => {
  const root = ctx3.document.documentElement;
  const pack = { id: 'p/a', base: 'glass', radius: true, css: 'v1' };
  const serve = (themes) => { ctx3.apiFetch = async () => ({ ok: true, json: async () => ({ themes }) }); return ctx3.loadThemePacks(); };
  ctx3.setThemePack(pack);
  assert.deepEqual([ctx3.readSkin(), root.dataset.pack, ctx3.readSkinChoice()], ['glass', 'radius', 'p/a']);
  await serve([{ ...pack, css: 'v2' }]);
  assert.equal(ctx3.readThemePack().css, 'v2');
  await serve([{ id: 'p/a', error: '壞了' }]);
  assert.equal(ctx3.readThemePack().css, 'v2');
  await serve([]);
  assert.deepEqual([ctx3.readSkinChoice(), 'pack' in root.dataset, ctx3.readThemePack()], ['glass', false, null]);
  ctx3.setThemePack({ ...pack, base: 'default', radius: false });
  assert.deepEqual([ctx3.readSkin(), root.dataset.pack], ['default', 'color']);
  ctx3.setSkin('apple');
  assert.deepEqual([ctx3.readSkinChoice(), 'pack' in root.dataset], ['apple', false]);
  console.log('theme checks passed');
})();


// applyAppearance：預設值走 removeProperty，自訂才 setProperty
const appStart = source.indexOf('const APPEARANCE_DEFAULTS = {');
const appEnd = source.indexOf('/** PUT /settings/appearance', appStart);
assert.ok(appStart >= 0 && appEnd > appStart, 'applyAppearance block must exist in core.js');

function makeAppearanceDoc() {
  const styleEl = { textContent: '' };
  const styleLog = { setProperty: [], removeProperty: [] };
  const style = {
    setProperty(k, v) { styleLog.setProperty.push([k, v]); },
    removeProperty(k) { styleLog.removeProperty.push(k); },
  };
  const document = {
    documentElement: { style },
    getElementById: (id) => (id === 'ra-custom-css' ? styleEl : null),
  };
  return { document, styleLog };
}

const doc1 = makeAppearanceDoc();
const appCtx = vm.createContext({ document: doc1.document, window: new EventTarget(), Event });
vm.runInContext(source.slice(appStart, appEnd), appCtx);
const applyAppearance = appCtx.applyAppearance;
assert.equal(typeof applyAppearance, 'function');

const defaults = { ...appCtx.APPEARANCE_DEFAULTS };
applyAppearance(defaults);
assert.equal(doc1.styleLog.setProperty.length, 0, 'defaults must not setProperty md colors');
assert.deepEqual(
  doc1.styleLog.removeProperty.sort(),
  ['--md-bold-color', '--md-code-color', '--md-heading-color'],
  'defaults must remove all three md CSS vars',
);

const doc2 = makeAppearanceDoc();
const appCtx2 = vm.createContext({ document: doc2.document, window: new EventTarget(), Event });
vm.runInContext(source.slice(appStart, appEnd), appCtx2);
const applyAppearance2 = appCtx2.applyAppearance;
applyAppearance2({ ...defaults, headingColor: 'oklch(0.5 0.2 30)' });
assert.equal(doc2.styleLog.setProperty.length, 1, 'custom heading only one setProperty');
assert.equal(doc2.styleLog.setProperty[0][0], '--md-heading-color');
assert.ok(doc2.styleLog.removeProperty.includes('--md-bold-color'));
assert.ok(doc2.styleLog.removeProperty.includes('--md-code-color'));

console.log('applyAppearance checks passed (3 new assertion groups)');
