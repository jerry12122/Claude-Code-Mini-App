// 錯誤邊界與訊息列快取：
// 1. ErrorBoundary 拋錯後改顯示 fallback，resetKey 變了才重試。
// 2. VirtualMessages 給了 rowDeps 時，未變的列沿用同一個元素（不重新呼叫 render 函式），
//    message、index 或 rowDeps 任一改變才重算；沒給 rowDeps 時維持每次重算。
// 每一列都包在 ErrorBoundary 裡，單則訊息壞掉不會拖垮整個畫面。
// 執行：node --test scripts/error-boundary-rows.test.cjs（需要 go，用來呼叫 esbuild 轉 JSX）
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { execFileSync } = require('node:child_process');

const repo = path.join(__dirname, '..');
const js = path.join(repo, 'internal', 'static', 'js');
const source = ['ui/ErrorBoundary.js', 'chat/VirtualMessages.js']
  .map((f) => fs.readFileSync(path.join(js, f), 'utf8')).join('\n');
const compiled = execFileSync('go', ['run', 'github.com/evanw/esbuild/cmd/esbuild', '--loader=jsx', '--target=es2020'],
  { cwd: repo, input: source, encoding: 'utf8' });

function createContext() {
  const store = [];
  let cursor = 0;
  class Component { constructor(props) { this.props = props; } }
  const React = {
    Component,
    createElement(type, props, ...children) {
      return { type, props: { ...(props || {}), children: children.length <= 1 ? children[0] : children } };
    },
  };
  const ctx = vm.createContext({
    React,
    console,
    window: {},
    useRef(init) { const i = cursor++; if (!store[i]) store[i] = { current: init }; return store[i]; },
    useState(init) { const i = cursor++; if (!store[i]) store[i] = [typeof init === 'function' ? init() : init, () => {}]; return store[i]; },
    useMemo(fn) { return fn(); },
    useEffect() {},
    useLayoutEffect() {},
  });
  vm.runInContext(compiled, ctx);
  // class 宣告不會掛到全域物件上（bundle 裡是同一個全域詞法範圍），測試另外取出來。
  ctx.ErrorBoundary = vm.runInContext('ErrorBoundary', ctx);
  ctx.rewind = () => { cursor = 0; };
  return ctx;
}

function rowElements(tree) {
  const items = tree.props.children.find(Array.isArray);
  return items.map((item) => {
    const boundary = item.props.children;
    return { boundary, row: boundary.props.children };
  });
}

function renderList(ctx, props) {
  ctx.rewind();
  return rowElements(ctx.VirtualMessages({
    scrollRef: { current: null }, followRef: { current: true }, gestureRef: { current: false },
    showAll: false, ...props,
  }));
}

test('ErrorBoundary 拋錯後顯示 fallback，resetKey 改變才重試', () => {
  const ctx = createContext();
  const { ErrorBoundary } = ctx;
  const props = { resetKey: 'a', fallback: 'FALLBACK', children: 'CHILD' };
  const b = new ErrorBoundary(props);
  assert.equal(b.render(), 'CHILD');
  b.state = { ...b.state, ...ErrorBoundary.getDerivedStateFromError(new Error('boom')) };
  assert.equal(b.render(), 'FALLBACK');
  assert.equal(ErrorBoundary.getDerivedStateFromProps(props, b.state), null, '同一個 resetKey 不清錯誤');
  const next = { ...props, resetKey: 'b' };
  b.state = { ...b.state, ...ErrorBoundary.getDerivedStateFromProps(next, b.state) };
  b.props = next;
  assert.equal(b.render(), 'CHILD');
  const fn = new ErrorBoundary({ fallback: (err) => `ERR:${err.message}` });
  fn.state = { error: new Error('x') };
  assert.equal(fn.render(), 'ERR:x');
});

test('每一列都包在 ErrorBoundary 裡', () => {
  const ctx = createContext();
  const messages = [{ id: 1 }, { id: 2 }];
  const rows = renderList(ctx, { messages, rowDeps: [1], children: (m) => ({ row: m.id }) });
  assert.equal(rows.length, 2);
  for (const { boundary } of rows) {
    assert.equal(boundary.type, ctx.ErrorBoundary);
    assert.equal(boundary.props.fallback.type, ctx.MessageRowErrorFallback);
  }
});

test('rowDeps 不變時沿用同一個列元素，只重算有變的列', () => {
  const ctx = createContext();
  let calls = 0;
  const children = (m, i) => { calls += 1; return { row: m.id, i }; };
  const a = { id: 1 }, b = { id: 2 }, c = { id: 3 };
  const deps = ['RUNNING', false];

  const first = renderList(ctx, { messages: [a, b, c], rowDeps: deps, children });
  assert.equal(calls, 3);

  calls = 0;
  const again = renderList(ctx, { messages: [a, b, c], rowDeps: [...deps], children });
  assert.equal(calls, 0, '內容相同的 rowDeps 陣列不應觸發重算');
  again.forEach((r, i) => assert.equal(r.row, first[i].row));

  calls = 0;
  const c2 = { ...c, content: 'more' };
  const streamed = renderList(ctx, { messages: [a, b, c2], rowDeps: deps, children });
  assert.equal(calls, 1, '只有串流中的那一列重算');
  assert.equal(streamed[0].row, first[0].row);
  assert.notEqual(streamed[2].row, first[2].row);

  calls = 0;
  renderList(ctx, { messages: [a, b, c2], rowDeps: ['IDLE', false], children });
  assert.equal(calls, 3, 'rowDeps 有變時全部重算');

  calls = 0;
  const z = { id: 0 };
  renderList(ctx, { messages: [z, a, b, c2], rowDeps: ['IDLE', false], children });
  assert.equal(calls, 4, '前面插入舊訊息、index 改變時重算');
});

test('沒給 rowDeps 時每次都重新呼叫 render 函式', () => {
  const ctx = createContext();
  let calls = 0;
  const children = (m) => { calls += 1; return { row: m.id }; };
  const messages = [{ id: 1 }, { id: 2 }];
  renderList(ctx, { messages, children });
  renderList(ctx, { messages, children });
  assert.equal(calls, 4);
});
