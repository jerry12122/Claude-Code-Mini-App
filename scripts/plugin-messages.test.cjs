// 外掛面板：只顯示最近一則已送出訊息的結果，並經過 useChatSocket 的真實送出與 onmessage。
// 執行：node --test scripts/plugin-messages.test.cjs
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.join(__dirname, '..', 'internal', 'static', 'js');
const read = (p) => fs.readFileSync(path.join(root, p), 'utf8');
const plain = (v) => JSON.parse(JSON.stringify(v));
const context = {};
vm.createContext(context);
vm.runInContext(read('hooks/pluginMessages.js'), context);
const { pluginSent, pluginReduce, pluginDismiss, pluginItems, pluginBlocks } = context;
const msg = (request_id, value, content) => ({ type: 'plugin_message', request_id, value, content });

test('只收最近一則訊息的結果，多個外掛依序列出', () => {
  let s = pluginSent(null, 'A', 'r1');
  assert.deepEqual(plain(pluginItems(s, 'A')), []);
  s = pluginReduce(s, msg('r1', 'coach', '一'));
  s = pluginReduce(s, msg('r1', 'other', '二'));
  assert.deepEqual(plain(pluginItems(s, 'A')), [{ name: 'coach', content: '一' }, { name: 'other', content: '二' }]);
  assert.equal(pluginSent(s, 'A', 'r1'), s, '重試同一則不清空');
  s = pluginSent(s, 'A', 'r2');
  assert.deepEqual(plain(pluginItems(s, 'A')), [], '送出新訊息就清空');
  s = pluginReduce(s, msg('r1', 'coach', '晚到'));
  assert.deepEqual(plain(pluginItems(s, 'A')), [], '舊訊息的結果要忽略');
});

test('關閉後清空，切換會話不顯示', () => {
  let s = pluginReduce(pluginSent(null, 'A', 'r1'), msg('r1', 'coach', '一'));
  assert.deepEqual(plain(pluginItems(s, 'B')), []);
  s = pluginDismiss(s);
  assert.deepEqual(plain(pluginItems(s, 'A')), []);
});

test('還沒送出過就收到結果時不顯示', () => {
  assert.deepEqual(plain(pluginItems(pluginReduce(null, msg('r1', 'coach', '一')), 'A')), []);
  assert.deepEqual(plain(pluginItems(pluginDismiss(null), 'A')), []);
});

test('面板以純文字呈現，不經過 Markdown 或 HTML', () => {
  const src = read('chat/PluginPanel.js');
  assert.match(src, /whitespace-pre-wrap/);
  assert.doesNotMatch(src, /dangerouslySetInnerHTML|parseMarkdown|innerHTML/);
  assert.match(read('chat/ChatView.js'), /<PluginPanel items=\{pluginItems\(pluginState, session\.id\)\}/);
  const socket = read('hooks/useChatSocket.js');
  assert.match(socket, /msg\.type === 'plugin_message'/);
  assert.match(socket, /pluginSent\(s, session\.id, requestId\)/);
});

test('條列上方的單行文字是重點，條列拆出短標籤', () => {
  assert.deepEqual(plain(pluginBlocks('He went.\n• 文法：要用 went\n• 用字：a → b')), [
    { text: 'He went.', lead: true },
    { rows: [{ label: '文法', text: '要用 went' }, { label: '用字', text: 'a → b' }] },
  ]);
});

test('一般文字原樣保留，網址不會被當成標籤', () => {
  assert.deepEqual(plain(pluginBlocks('第一行\n\n  第二行')), [{ text: '第一行\n\n  第二行', lead: false }]);
  assert.deepEqual(plain(pluginBlocks('- https://a.b/c\n- <b>x</b>')), [
    { rows: [{ label: '', text: 'https://a.b/c' }, { label: '', text: '<b>x</b>' }] },
  ]);
  assert.deepEqual(plain(pluginBlocks('')), []);
});

test('面板有按鈕直接開到「設定 → 外掛」', () => {
  assert.match(read('chat/PluginPanel.js'), /miniapp:open-settings', \{ detail: \{ section: 'plugins' \} \}/);
  assert.match(read('ui/SettingsParts.js'), /'plugins'/);
});
