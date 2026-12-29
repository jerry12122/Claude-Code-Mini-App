// 回到前景時的連線存活檢查（useChatSocket）：
// 在背景超過 30 秒後回到前景、或網路恢復時送 ping；5 秒內沒收到任何訊息就關掉連線，交給既有重連。
// 執行：node scripts/ws-liveness.test.cjs
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const assert = require('node:assert/strict');

const root = path.join(__dirname, '..', 'internal', 'static', 'js');

function createReact() {
  const store = [];
  const effects = [];
  let cursor = 0;
  return {
    effects,
    useState(init) {
      const i = cursor++;
      if (store[i] === undefined) store[i] = typeof init === 'function' ? init() : init;
      return [store[i], (value) => { store[i] = typeof value === 'function' ? value(store[i]) : value; }];
    },
    useRef(init) { const i = cursor++; if (store[i] === undefined) store[i] = { current: init }; return store[i]; },
    useEffect(fn) { effects.push(fn); },
    useCallback(fn) { return fn; },
    useMemo(fn) { return fn(); },
    rewind() { cursor = 0; effects.length = 0; },
  };
}

let clock = 1_000_000;
let nextTimer = 1;
const timers = new Map();
const docListeners = {};
const winListeners = {};
class FakeDate extends Date { static now() { return clock; } }

const context = {
  Intl, Object, Array, Map, Set, JSON, Math, Number, Promise, String,
  Date: FakeDate,
  console: { ...console, warn() {} },
  isTelegram: false,
  isGuestMode: false,
  socketMessageLimit: 16 * 1024 * 1024,
  AbortController: class { abort() {} },
  setTimeout(fn, ms) { const id = nextTimer++; timers.set(id, { fn, at: clock + (ms || 0) }); return id; },
  clearTimeout(id) { timers.delete(id); },
  WebSocket: class {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSING = 2;
    static CLOSED = 3;
    constructor(url) { this.url = url; this.readyState = 0; this.sent = []; this.closed = 0; context.WebSocket.latest = this; }
    close() { this.closed += 1; this.readyState = 3; }
    send(data) { this.sent.push(JSON.parse(data)); }
  },
  document: {
    hidden: false,
    addEventListener(type, fn) { (docListeners[type] ||= []).push(fn); },
    removeEventListener() {},
    hasFocus() { return true; },
  },
  window: {
    addEventListener(type, fn) { (winListeners[type] ||= []).push(fn); },
    removeEventListener() {},
  },
  normalizePermMode() { return 'default'; },
  readInputModeForSession() { return 'agent'; },
  wsURL(id) { return `ws://fixture/sessions/${id}/ws`; },
  parseMarkdown(text) { return text; },
  mapMessageRow(row) { return row; },
  showToast() {},
  apiFetch() { return Promise.resolve({ ok: true, json: async () => [] }); },
};
vm.createContext(context);
vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'quotaResumeBanner.js'), 'utf8'), context);
vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'secretPrompts.js'), 'utf8'), context);
vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'replyOptions.js'), 'utf8'), context);
vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'autoAllowTrail.js'), 'utf8'), context);
vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'useChatSocket.js'), 'utf8'), context);

const react = createReact();
for (const k of ['useState', 'useRef', 'useEffect', 'useCallback', 'useMemo']) context[k] = react[k].bind(react);
context.useLayoutEffect = context.useEffect;
react.rewind();
context.useChatSocket({ session: { id: 's1', permission_mode: 'default', input_mode: 'agent' }, agentType: 'fakeq' });
react.effects.forEach((e) => e());

const ws = context.WebSocket.latest;
assert.ok(ws, '沒有建立 WebSocket');
ws.readyState = 1;
ws.onopen();
ws.onmessage({ data: JSON.stringify({ type: 'sync', value: 'IDLE' }) });

const fire = (listeners, type) => (listeners[type] || []).forEach((fn) => fn({ type }));
const setHidden = (hidden) => { context.document.hidden = hidden; fire(docListeners, 'visibilitychange'); };
const pings = () => ws.sent.filter((m) => m.type === 'ping').length;
const runDueTimers = (ms) => {
  clock += ms;
  for (const [id, t] of [...timers]) if (t.at <= clock) { timers.delete(id); t.fn(); }
};

// 背景不到 30 秒：不檢查
setHidden(true);
clock += 10_000;
setHidden(false);
assert.equal(pings(), 0, '短暫切到背景不應送 ping');

// 背景超過 30 秒：送 ping，收到任何訊息就算活著
setHidden(true);
clock += 31_000;
setHidden(false);
assert.equal(pings(), 1, '回到前景應送一次 ping');
setHidden(true); setHidden(false);
assert.equal(pings(), 1, '檢查進行中不重複送 ping');
ws.onmessage({ data: JSON.stringify({ type: 'pong' }) });
runDueTimers(6_000);
assert.equal(ws.closed, 0, '收到 pong 後不應關閉連線');

// 網路恢復：送 ping；5 秒內沒有回應就關掉連線（交給既有的 onclose 重連）
fire(winListeners, 'online');
assert.equal(pings(), 2, '網路恢復應送 ping');
runDueTimers(4_000);
assert.equal(ws.closed, 0, '還沒逾時');
runDueTimers(1_500);
assert.equal(ws.closed, 1, '逾時應關閉連線');

// Telegram：重新登入時網路失敗要自己重試；登入真的失效才停。
(async () => {
  const flush = () => new Promise((resolve) => setImmediate(resolve));
  Object.assign(context, { isTelegram: true, telegramAuthEnded: false });
  let online = false;
  context.ensureTelegramSession = () => (online ? Promise.resolve('t') : Promise.reject(new Error('網路失敗')));
  const mount = async (id) => {
    const r = createReact();
    for (const k of ['useState', 'useRef', 'useEffect', 'useCallback', 'useMemo']) context[k] = r[k].bind(r);
    context.useLayoutEffect = context.useEffect;
    timers.clear();
    context.WebSocket.latest = null;
    context.useChatSocket({ session: { id, permission_mode: 'default', input_mode: 'agent' }, agentType: 'fakeq' });
    r.effects.forEach((e) => e());
    await flush();
  };
  await mount('s2');
  assert.equal(context.WebSocket.latest, null, '還沒登入不應連線');
  online = true;
  runDueTimers(3_000);
  await flush();
  assert.ok(context.WebSocket.latest, '網路恢復後應自動重連');

  online = false;
  context.telegramAuthEnded = true;
  await mount('s3');
  online = true;
  runDueTimers(3_000);
  await flush();
  assert.equal(context.WebSocket.latest, null, '登入失效後不應再重試');

  console.log('ws liveness checks passed');
})().catch((e) => { console.error(e); process.exit(1); });
