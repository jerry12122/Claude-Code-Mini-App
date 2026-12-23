// 自動允許收合列的摘要與事件合併。執行：node --test scripts/auto-allow-trail.test.cjs
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const src = fs.readFileSync(path.join(__dirname, '..', 'internal/static/js/hooks/autoAllowTrail.js'), 'utf8');
const context = vm.createContext({});
vm.runInContext(src, context);

test('一次 Bash：摘要取第一個非空白行', () => {
  const items = [{ tool: 'Bash', content: '\n\nset -e; cd /d/Installer\npython <<\'EOF\'\nprint(1)\nEOF' }];
  assert.equal(context.autoAllowSummary(items), '已自動允許 · Bash · set -e; cd /d/Installer');
});

test('多次只顯示次數', () => {
  const items = Array.from({ length: 10 }, (_, i) => ({ tool: 'Bash', content: `echo ${i}` }));
  assert.equal(context.autoAllowSummary(items), '已自動允許 10 次');
});

test('其他工具摘要取 file_path、path、url，都沒有只顯示工具名', () => {
  assert.equal(context.autoAllowSummary([{ tool: 'Edit', content: '{\n  "file_path": "a.go"\n}' }]), '已自動允許 · Edit · a.go');
  assert.equal(context.autoAllowSummary([{ tool: 'WebFetch', content: '{"url":"https://example.com"}' }]), '已自動允許 · WebFetch · https://example.com');
  assert.equal(context.autoAllowSummary([{ tool: 'mcp__x__y', content: '{"foo":1}' }]), '已自動允許 · mcp__x__y');
});

test('即時事件把紀錄掛到對應訊息，不改寫正文', () => {
  const prev = [{ id: 7, role: 'claude', content: '先看狀態', html: '<p>先看狀態</p>' }];
  const next = context.applyAutoAllowEvent(prev, {
    id: 7,
    auto_allow: { tool: 'Bash', content: 'curl --version', at: 't' },
    auto_allow_count: 1,
  });
  assert.equal(next.needSync, false);
  assert.equal(next.messages[0].content, '先看狀態');
  assert.equal(next.messages[0].autoAllows.length, 1);
  assert.equal(next.messages[0].autoAllows[0].content, 'curl --version');
});

test('插話後找不到新回覆時新增一則，不蓋掉前一則紀錄', () => {
  const prev = [
    { id: 10, role: 'claude', content: '前半', autoAllows: [{ tool: 'Bash', content: 'old', at: 't1' }] },
    { id: 11, role: 'user', content: '改做 B', kind: 'steer' },
  ];
  const next = context.applyAutoAllowEvent(prev, {
    id: 12,
    auto_allow: { tool: 'Bash', content: 'new', at: 't2' },
    auto_allow_count: 1,
  });
  assert.equal(next.needSync, false);
  assert.equal(next.messages[0].autoAllows[0].content, 'old');
  assert.equal(next.messages.length, 3);
  assert.equal(next.messages[2].id, 12);
  assert.equal(next.messages[2].autoAllows[0].content, 'new');
});

test('只退回還沒有 ID 且正在串流的回覆', () => {
  const prev = [{ id: null, role: 'claude', content: '', streaming: true, autoAllows: [] }];
  const next = context.applyAutoAllowEvent(prev, {
    id: 8,
    auto_allow: { tool: 'Bash', content: 'pwd', at: 't' },
    auto_allow_count: 1,
  });
  assert.equal(next.needSync, false);
  assert.equal(next.messages.length, 1);
  assert.equal(next.messages[0].id, 8);
  assert.equal(next.messages[0].autoAllows[0].content, 'pwd');
});

test('序號對不上時要求重新同步', () => {
  const prev = [{ id: 7, role: 'claude', autoAllows: [] }];
  const next = context.applyAutoAllowEvent(prev, {
    id: 7,
    auto_allow: { tool: 'Bash', content: 'second', at: 't' },
    auto_allow_count: 2,
  });
  assert.equal(next.needSync, true);
  assert.equal(next.messages[0].autoAllows.length, 0);
});

test('連續兩筆只接上新的那一筆', () => {
  const first = context.applyAutoAllowEvent(
    [{ id: 7, role: 'claude', autoAllows: [] }],
    { id: 7, auto_allow: { tool: 'Bash', content: 'one', at: 't1' }, auto_allow_count: 1 },
  );
  const second = context.applyAutoAllowEvent(first.messages, {
    id: 7,
    auto_allow: { tool: 'Edit', content: '{"file_path":"a.go"}', at: 't2' },
    auto_allow_count: 2,
  });
  assert.equal(second.needSync, false);
  assert.equal(second.messages[0].autoAllows.length, 2);
  assert.equal(second.messages[0].autoAllows[1].tool, 'Edit');
});

test('展開狀態記在訊息 id 上，後續更新不會自己收合', () => {
  context.setAutoAllowOpen(3, true);
  assert.equal(context.isAutoAllowOpen(3), true);
  context.setAutoAllowOpen(3, false);
  assert.equal(context.isAutoAllowOpen(3), false);
});

test('只有自動允許、沒有正文的回覆仍留在時間軸', () => {
  const chat = fs.readFileSync(path.join(__dirname, '..', 'internal/static/js/chat/ChatView.js'), 'utf8');
  assert.match(chat, /m\.autoAllows/);
  assert.match(chat, /<AutoAllowTrail /);
});
