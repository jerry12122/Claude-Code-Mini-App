// 回覆選項區塊的解析與隱藏（internal/static/js/hooks/replyOptions.js）。執行：node --test scripts/reply-options.test.cjs
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.join(__dirname, '..');
const read = rel => fs.readFileSync(path.join(root, rel), 'utf8');
const context = vm.createContext({ parsed: [] });
context.globalThis = context;
vm.runInContext(read('internal/static/js/vendor/marked.min.js'), context);
// parseMarkdown 只記下收到的文字，這裡只驗 agentMarkdown 交給它的內容。
vm.runInContext('function parseMarkdown(text, options) { parsed.push([text, options]); return text; }', context);
vm.runInContext(read('internal/static/js/hooks/replyOptions.js'), context);
const fence = '```';

test('回覆結尾的區塊：拆出正文與選項', () => {
  const text = `要用哪個做法？\n\n${fence}miniapp-options\n- 先修測試\n2. 直接合併\n先修測試\n\n${fence}\n`;
  const got = context.splitReplyOptions(text);
  assert.equal(got.body, '要用哪個做法？');
  assert.deepEqual([...got.options], ['先修測試', '直接合併']);
  assert.equal(got.closed, true);
  assert.deepEqual([...context.replyOptionsFromText(text)], ['先修測試', '直接合併']);
  assert.equal(context.stripReplyOptions(text), '要用哪個做法？');
});

test('回報後問要不要做的是非題：「好／先不要」兩個短選項照樣畫', () => {
  const text = `已上傳完成。\n\n要不要我把 prod 分支也換掉？\n\n${fence}miniapp-options\n好\n先不要\n${fence}`;
  const got = context.splitReplyOptions(text);
  assert.equal(got.body, '已上傳完成。\n\n要不要我把 prod 分支也換掉？');
  assert.deepEqual([...context.replyOptionsFromText(text)], ['好', '先不要']);
});

test('區塊不在最後就照一般程式碼處理', () => {
  const text = `看這段：\n${fence}miniapp-options\nA\n${fence}\n後面還有字`;
  assert.equal(context.splitReplyOptions(text), null);
  assert.deepEqual([...context.replyOptionsFromText(text)], []);
  assert.equal(context.stripReplyOptions(text), text);
});

test('一般程式碼區塊與沒有區塊的回覆不受影響', () => {
  for (const text of ['做完了。', `${fence}js\nconsole.log(1)\n${fence}`, '']) {
    assert.equal(context.splitReplyOptions(text), null);
    assert.deepEqual([...context.replyOptionsFromText(text)], []);
  }
});

test('串流中尚未收尾：先藏起來，但還不給按鈕', () => {
  const text = `要哪個？\n${fence}miniapp-options\n選 A\n選`;
  const got = context.splitReplyOptions(text);
  assert.equal(got.closed, false);
  assert.deepEqual([...context.replyOptionsFromText(text)], []);
  context.parsed.length = 0;
  context.agentMarkdown(text, { streaming: true });
  assert.equal(context.parsed[0][0], '要哪個？');
  assert.equal(context.parsed[0][1].streaming, true);
});

test('~~~ 圍欄、CRLF 與 info 後的多餘字也接受', () => {
  const text = '好\r\n\r\n~~~~ miniapp-options extra\r\nA\r\nB\r\n~~~~\r\n';
  assert.deepEqual([...context.replyOptionsFromText(text)], ['A', 'B']);
});

test('最多 6 個，太長的行略過', () => {
  const lines = ['x'.repeat(201), ...Array.from({ length: 8 }, (_, i) => `選項 ${i + 1}`)];
  const text = `${fence}miniapp-options\n${lines.join('\n')}\n${fence}`;
  assert.deepEqual([...context.replyOptionsFromText(text)], ['選項 1', '選項 2', '選項 3', '選項 4', '選項 5', '選項 6']);
});

