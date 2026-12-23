// 插話後前端要把前一則回覆收尾，後續 delta 寫進新的泡泡。
// 執行：node --test scripts/steer-reply.test.cjs
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const assert = require('node:assert/strict');
const { test } = require('node:test');

const root = path.join(__dirname, '..', 'internal', 'static', 'js');
const hookSrc = fs.readFileSync(path.join(root, 'hooks', 'useChatSocket.js'), 'utf8');

function createReact() {
  const store = [];
  const effects = [];
  let cursor = 0;
  return {
    effects,
    useState(init) {
      const i = cursor++;
      if (store[i] === undefined) store[i] = typeof init === 'function' ? init() : init;
      return [store[i], (value) => {
        store[i] = typeof value === 'function' ? value(store[i]) : value;
      }];
    },
    useRef(init) {
      const i = cursor++;
      if (store[i] === undefined) store[i] = { current: init };
      return store[i];
    },
    useEffect(fn) { effects.push(fn); },
    useCallback(fn) { return fn; },
    useMemo(fn) { return fn(); },
    rewind() { cursor = 0; effects.length = 0; },
  };
}

function bind(context, react) {
  context.useState = react.useState.bind(react);
  context.useRef = react.useRef.bind(react);
  context.useEffect = react.useEffect.bind(react);
  context.useLayoutEffect = react.useEffect.bind(react);
  context.useCallback = react.useCallback.bind(react);
  context.useMemo = react.useMemo.bind(react);
}

function mount(context, react, session) {
  bind(context, react);
  react.rewind();
  context.useChatSocket({
    session,
    agentType: 'claude',
    showPermModeSelect: false,
    showEffortSelect: false,
  });
  react.effects.forEach((effect) => effect());
}

function read(context, react, session) {
  bind(context, react);
  react.rewind();
  return context.useChatSocket({
    session,
    agentType: 'claude',
    showPermModeSelect: false,
    showEffortSelect: false,
  });
}

function wait(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

test('delta then steer then delta stay in separate bubbles', async () => {
  const context = {
    Intl, Date, Object, Array, Map, Set, JSON, Math, Number, Promise, String,
    console,
    isTelegram: false,
    isGuestMode: false,
    socketMessageLimit: 16 * 1024 * 1024,
    AbortController: class { abort() {} },
    setTimeout,
    clearTimeout,
    WebSocket: class {
      static CONNECTING = 0;
      static OPEN = 1;
      static CLOSED = 3;
      static CLOSING = 2;
      constructor(url) { this.url = url; this.readyState = 1; context.WebSocket.latest = this; }
      close() { this.readyState = 3; }
      send() {}
    },
    document: { hidden: false, addEventListener() {}, removeEventListener() {}, hasFocus() { return false; } },
    window: { addEventListener() {}, removeEventListener() {} },
    normalizePermMode() { return 'default'; },
    readInputModeForSession() { return 'agent'; },
    wsURL(id) { return `ws://fixture/sessions/${id}/ws`; },
    parseMarkdown(text) { return text; },
    agentMarkdown(text) { return text; },
    mapMessageRow(row) { return row; },
    showToast() {},
    apiFetch() { return Promise.resolve({ ok: true, json: async () => [] }); },
  };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'quotaResumeBanner.js'), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'secretPrompts.js'), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'autoAllowTrail.js'), 'utf8'), context);
  vm.runInContext(hookSrc, context);

  const session = { id: 'session-steer', permission_mode: 'default', model: '', effort: '', input_mode: 'agent' };
  const react = createReact();
  mount(context, react, session);
  const ws = context.WebSocket.latest;
  const deliver = (msg) => ws.onmessage({ data: JSON.stringify(msg) });

  deliver({ type: 'sync', value: 'IDLE', queue: [], queue_paused: false });
  deliver({ type: 'status', value: 'THINKING' });
  deliver({ type: 'delta', content: '前半段' });
  await wait(80);
  let view = read(context, react, session);
  const firstClaude = [...view.messages].reverse().find((m) => m.role === 'claude');
  assert.equal(firstClaude && firstClaude.content, '前半段');

  deliver({
    type: 'user_message',
    id: 21,
    content: '改做 B',
    kind: 'steer',
    reply_id: 22,
    created_at: '2026-12-23 00:00:00',
  });
  view = read(context, react, session);
  const afterSteer = view.messages;
  assert.equal(afterSteer[afterSteer.length - 2].role, 'user');
  assert.equal(afterSteer[afterSteer.length - 2].content, '改做 B');
  assert.equal(afterSteer[afterSteer.length - 1].role, 'claude');
  assert.equal(afterSteer[afterSteer.length - 1].id, 22);
  assert.equal(afterSteer[afterSteer.length - 1].content, '');
  assert.equal(afterSteer[afterSteer.length - 3].content, '前半段');
  assert.equal(afterSteer[afterSteer.length - 3].streaming, false);

  deliver({ type: 'delta', content: '後半段' });
  await wait(80);
  view = read(context, react, session);
  const bubbles = view.messages.filter((m) => m.role === 'claude');
  assert.equal(bubbles.length, 2);
  assert.equal(bubbles[0].content, '前半段');
  assert.equal(bubbles[1].content, '後半段');
});

function createDeferredReact() {
  const store = [];
  const effects = [];
  const pending = [];
  let cursor = 0;
  return {
    effects,
    useState(init) {
      const i = cursor++;
      if (store[i] === undefined) store[i] = typeof init === 'function' ? init() : init;
      return [store[i], (value) => {
        pending.push(() => {
          store[i] = typeof value === 'function' ? value(store[i]) : value;
        });
      }];
    },
    useRef(init) {
      const i = cursor++;
      if (store[i] === undefined) store[i] = { current: init };
      return store[i];
    },
    useEffect(fn) { effects.push(fn); },
    useCallback(fn) { return fn; },
    useMemo(fn) { return fn(); },
    rewind() { cursor = 0; effects.length = 0; },
    flush() {
      while (pending.length) pending.shift()();
    },
  };
}

test('steer then immediate delta keeps the following text when updates are deferred', async () => {
  const context = {
    Intl, Date, Object, Array, Map, Set, JSON, Math, Number, Promise, String,
    console,
    isTelegram: false,
    isGuestMode: false,
    socketMessageLimit: 16 * 1024 * 1024,
    AbortController: class { abort() {} },
    setTimeout,
    clearTimeout,
    WebSocket: class {
      static CONNECTING = 0;
      static OPEN = 1;
      static CLOSED = 3;
      static CLOSING = 2;
      constructor(url) { this.url = url; this.readyState = 1; context.WebSocket.latest = this; }
      close() { this.readyState = 3; }
      send() {}
    },
    document: { hidden: false, addEventListener() {}, removeEventListener() {}, hasFocus() { return false; } },
    window: { addEventListener() {}, removeEventListener() {} },
    normalizePermMode() { return 'default'; },
    readInputModeForSession() { return 'agent'; },
    wsURL(id) { return `ws://fixture/sessions/${id}/ws`; },
    parseMarkdown(text) { return text; },
    agentMarkdown(text) { return text; },
    mapMessageRow(row) { return row; },
    showToast() {},
    apiFetch() { return Promise.resolve({ ok: true, json: async () => [] }); },
  };
  vm.createContext(context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'quotaResumeBanner.js'), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'secretPrompts.js'), 'utf8'), context);
  vm.runInContext(fs.readFileSync(path.join(root, 'hooks', 'autoAllowTrail.js'), 'utf8'), context);
  vm.runInContext(hookSrc, context);

  const session = { id: 'session-steer-deferred', permission_mode: 'default', model: '', effort: '', input_mode: 'agent' };
  const react = createDeferredReact();
  mount(context, react, session);
  react.flush();
  const ws = context.WebSocket.latest;
  const deliver = (msg) => ws.onmessage({ data: JSON.stringify(msg) });

  deliver({ type: 'sync', value: 'IDLE', queue: [], queue_paused: false });
  deliver({ type: 'status', value: 'THINKING' });
  deliver({ type: 'delta', content: '前半段' });
  await wait(80);
  react.flush();
  let view = read(context, react, session);
  const firstClaude = [...view.messages].reverse().find((m) => m.role === 'claude');
  assert.equal(firstClaude && firstClaude.content, '前半段');

  deliver({
    type: 'user_message',
    id: 21,
    content: '改做 B',
    kind: 'steer',
    reply_id: 22,
    created_at: '2026-12-23 00:00:00',
  });
  deliver({ type: 'delta', content: '緊接著後半段' });
  await wait(80);
  react.flush();
  view = read(context, react, session);
  const bubbles = view.messages.filter((m) => m.role === 'claude');
  assert.equal(bubbles.length, 2);
  assert.equal(bubbles[0].content, '前半段');
  assert.equal(bubbles[1].content, '緊接著後半段');
});
