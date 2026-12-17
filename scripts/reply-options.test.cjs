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


test('保底：只看最後一段的最後一句是不是是非問句', () => {
  const yes = [
    '做完了。\n\n要不要我把 `prod` 分支也換掉並 commit？',
    '要不要我把 prod 分支也換掉並 commit?',
    '**要我繼續嗎？**',
    '已完成。真的要刪嗎？）',
    '上一步問：要不要合併？還有，要我直接合嗎？',
    'Should I push it?',
  ];
  const no = [
    '',
    '做完了。',
    '這樣可以嗎？\n\n我先去改。',          // 問句不在最後一段
    `${fence}sh\nrm -rf x?\n${fence}`,      // 程式碼區塊裡的問號
    '要不要先跑 `make?`',                   // 行內程式碼裡的問號
    '- 要不要刪？',                         // 最後是清單
    '錯誤訊息是什麼？',                     // 要你描述
    '要用 SQLite 還是 Postgres？',          // 要你挑做法
    '檔案放在哪裡？',
    'Should I merge or rebase?',
  ];
  for (const text of yes) assert.equal(context.endsWithYesNoQuestion(text), true, text);
  for (const text of no) assert.equal(context.endsWithYesNoQuestion(text), false, text);
});

test('保底按鈕：agent 有附選項就用它的；有區塊或沒開保底都不補', () => {
  const question = '已上傳。\n\n要不要我把 prod 分支也換掉？';
  assert.deepEqual([...context.replyButtonsFor(question, { fallback: true })], ['好', '先不要']);
  assert.deepEqual([...context.replyButtonsFor(question)], []);
  assert.deepEqual([...context.replyButtonsFor(question, { fallback: false })], []);
  const withBlock = `${question}\n\n${fence}miniapp-options\n換掉\n維持原樣\n${fence}`;
  assert.deepEqual([...context.replyButtonsFor(withBlock, { fallback: true })], ['換掉', '維持原樣']);
  const streaming = `${question}\n\n${fence}miniapp-options\n換掉`;
  assert.deepEqual([...context.replyButtonsFor(streaming, { fallback: true })], []);
  assert.deepEqual([...context.replyButtonsFor('做完了。', { fallback: true })], []);
});
