// Claude auto 權限模式：選項只給 claude、選中時有警語、授權卡只能關閉。
// 執行：node --test scripts/auto-mode.test.cjs（需要 go，用來呼叫 esbuild 轉 JSX）
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { execFileSync } = require('node:child_process');

const repo = path.join(__dirname, '..');
const js = path.join(repo, 'internal', 'static', 'js');
const source = ['ui/uiAtoms.js', 'chat/SessionActionCards.js']
  .map((f) => fs.readFileSync(path.join(js, f), 'utf8')).join('\n');
const compiled = execFileSync('go', ['run', 'github.com/evanw/esbuild/cmd/esbuild', '--loader=jsx', '--target=es2020'],
  { cwd: repo, input: source, encoding: 'utf8' });
const React = {
  Fragment: 'fragment',
  createElement: (type, props, ...children) => ({ type, props: { ...(props || {}), children } }),
};
const ctx = vm.createContext({
  React, console, window: {}, document: {},
  PermToolDetail() {}, EDIT_TOOL_NAMES: new Set(['Edit', 'Write']),
  useState: (v) => [v, () => {}], useRef: (v) => ({ current: v }), useEffect() {}, useLayoutEffect() {},
  useCallback: (f) => f, useMemo: (f) => f(),
});
vm.runInContext(compiled, ctx);

const text = (node) => {
  if (node == null || node === false) return '';
  if (Array.isArray(node)) return node.map(text).join('');
  return typeof node === 'object' ? text(node.props.children) : String(node);
};
const HINT = '不是沙盒：工作目錄內的檔案改動不會審查';

test('只有 claude 有自動審查', () => {
  const has = (agent) => ctx.permModeOptionsFor(agent).some((o) => o.value === 'auto');
  assert.equal(has('claude'), true);
  for (const agent of ['cursor', 'antigravity', 'codex', 'kiro', 'kiroacp']) assert.equal(has(agent), false, agent);
});

test('選中自動審查時顯示警語', () => {
  for (const name of ['PermModeSwitch', 'PermModeSelect']) {
    assert.match(text(ctx[name]({ agentType: 'claude', value: 'auto' })), new RegExp(HINT), name);
    assert.doesNotMatch(text(ctx[name]({ agentType: 'claude', value: 'default' })), new RegExp(HINT), name);
  }
});

test('精簡選單選到自動審查時用提示列顯示警語', () => {
  const toasts = [];
  ctx.showToast = (m) => toasts.push(m);
  const tree = ctx.PermModeSelect({ agentType: 'claude', value: 'default', compact: true, onChange() {} });
  const find = (n) => Array.isArray(n) ? n.map(find).find(Boolean)
    : n?.type === 'select' ? n : n?.props && find(n.props.children);
  find(tree).props.onChange({ target: { value: 'auto' } });
  assert.match(toasts.join(), new RegExp(HINT));
});

const card = (permNoAllow, permRetryTools = true) => text(ctx.SessionActionCards({
  socket: { state: 'AWAITING_CONFIRM', permRetryTools, permNoAllow, connected: true,
    permTools: [{ tool_name: 'Edit', tool_input: {} }] },
}));

test('auto 模式的授權卡只能關閉', () => {
  const out = card(true);
  assert.match(out, /關閉/);
  assert.doesNotMatch(out, /允許工具並重試|允許並自動允許編輯|拒絕|本次重試中放行/);
});

test('其他模式的授權卡不變', () => {
  const out = card(false);
  assert.match(out, /允許工具並重試/);
  assert.match(out, /允許並自動允許編輯/);
  assert.match(out, /拒絕/);
});

test('執行中途的即時詢問仍可允許', () => {
  assert.match(card(false, false), /允許此操作/);
});

test('跳過授權重跑：只給擁有者，且確認後才送出', async () => {
  assert.match(card(true), /跳過授權重跑/);
  assert.doesNotMatch(card(false), /跳過授權重跑/);
  const sent = [];
  const render = (isGuest) => ctx.SessionActionCards({
    isGuest,
    socket: { state: 'AWAITING_CONFIRM', permRetryTools: true, permNoAllow: true, connected: true,
      permTools: [{ tool_name: 'Bash', tool_input: {} }], setPermTools() {}, send: (m) => (sent.push(m), true) },
  });
  assert.doesNotMatch(text(render(true)), /跳過授權重跑/);
  const find = (n) => Array.isArray(n) ? n.map(find).find(Boolean)
    : n?.type === 'button' && text(n) === '跳過授權重跑' ? n : n?.props && find(n.props.children);
  for (const answer of [false, true]) {
    ctx.askConfirm = async () => answer;
    await find(render(false)).props.onClick();
    assert.deepEqual(sent.map((m) => m.type), answer ? ['force_retry'] : []);
  }
});
