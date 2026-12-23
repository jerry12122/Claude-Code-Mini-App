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
    auto_allows: [{ tool: 'Bash', content: 'curl --version', at: 't' }],
  });
  assert.equal(next[0].content, '先看狀態');
  assert.equal(next[0].autoAllows.length, 1);
  assert.equal(next[0].autoAllows[0].content, 'curl --version');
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
