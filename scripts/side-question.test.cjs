// 側問（/btw）：指令判斷、狀態轉換，以及送出路徑不會變成一般訊息。
// 執行：node --test scripts/side-question.test.cjs
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.join(__dirname, '..', 'internal', 'static', 'js');
const read = (p) => fs.readFileSync(path.join(root, p), 'utf8');
const context = {};
vm.createContext(context);
vm.runInContext(read('hooks/sideQuestion.js'), context);
const { sideCommand, sideRejectCopy, sideStart, sideReduce, sideDisconnected } = context;

test('只有 /btw 本身或後面接空白才是側問', () => {
  assert.equal(sideCommand('/btw 代號是什麼？'), '代號是什麼？');
  assert.equal(sideCommand('/BTW\n第一行\n第二行'), '第一行\n第二行');
  assert.equal(sideCommand('/btw'), '');
  assert.equal(sideCommand('/btw   '), '');
  for (const text of ['/btwx 問題', '說明 /btw 怎麼用', 'btw 問題', '', null]) assert.equal(sideCommand(text), null, String(text));
});

test('不能側問時給原因', () => {
  const claude = { supported: true, isGuest: false };
  assert.equal(sideRejectCopy('問題', claude), '');
  assert.match(sideRejectCopy('', claude), /輸入問題/);
  assert.match(sideRejectCopy('問題', { supported: false, isGuest: false }), /不支援/);
  assert.match(sideRejectCopy('問題', { supported: false, isGuest: true }), /分享/);
});

test('只收目前這一則的答案，失敗與斷線都會結束等待', () => {
  const s = sideStart('A', 'r2', '問題');
  assert.equal(s.status, 'pending');
  assert.equal(sideReduce(s, { request_id: 'r1', content: '舊的' }), s);
  const done = sideReduce(s, { request_id: 'r2', content: '答案' });
  assert.deepEqual([done.status, done.text], ['done', '答案']);
  const failed = sideReduce(s, { request_id: 'r2', code: 'timeout', content: '逾時' });
  assert.deepEqual([failed.status, failed.text], ['error', '逾時']);
  assert.equal(sideReduce(null, { request_id: 'r2', content: '關掉後才到' }), null);
  assert.equal(sideDisconnected(s).status, 'error');
  assert.equal(sideDisconnected(done), done, '已有答案就保留');
  assert.equal(sideDisconnected(null), null);
});

// 取 ChatView 的 handleSend 前半段實際執行，確認執行中送出也只走側問。
function sendWith({ text, sideSupported = true, isGuest = false, inputMode = 'agent', isTGChat = false, quick = false, state = 'STREAMING' }) {
  const src = read('chat/ChatView.js').replace(/\r\n/g, '\n');
  const start = src.indexOf('  const handleSend = async');
  const end = src.indexOf('\n  };\n', start) + 5;
  assert.ok(start > 0 && end > start);
  const log = { sent: [], toasts: [], normal: 0, side: null };
  const env = {
    ...context, String, pendingInput: null, pendingSendRef: { current: null }, isDisabled: false, input: text, inputMode,
    attachmentItemsRef: { current: [] }, mentionChips: [], steerSupported: true, state, preferQueue: false, canQueue: true,
    shouldSteerSend: () => true, socketPayloadError: () => '', expandMentionPrompt: (t) => t, session: { id: 'A' }, agentType: 'claude',
    isGuest, sideSupported, isTGChat, sendFollowUntilRef: { current: 0 }, Date,
    showToast: (t) => log.toasts.push(t), sendOrToast: (o) => { log.sent.push(o); return true; }, flushOrToast: () => true,
    newInputRequestID: () => 'r1', setSideQuestion: (s) => { log.side = s; }, clearDraftInputForSession() {}, setInput() {}, closeComposerMenus() {},
    beginPendingInput: () => { log.normal++; return {}; }, updateAttachments() {}, setMentionChips() {}, jumpToLatest() {}, sendComposerInput: async () => {},
  };
  vm.createContext(env);
  vm.runInContext(`${src.slice(start, end)}\nhandleSend(undefined, { quick: ${quick} });`, env);
  return log;
}

test('閒置與執行中送出 /btw 都只送 side_question', () => {
  for (const state of ['IDLE', 'STREAMING', 'AWAITING_CONFIRM']) {
    const log = sendWith({ text: '/btw 代號？', state });
    assert.deepEqual(JSON.parse(JSON.stringify(log.sent)), [{ type: 'side_question', request_id: 'r1', data: '代號？' }]);
    assert.equal(log.normal, 0);
    assert.equal(log.side.status, 'pending');
  }
});

test('不支援、訪客或沒有問題時只提示，不會當成一般訊息送出', () => {
  for (const opts of [{ text: '/btw 問題', sideSupported: false }, { text: '/btw 問題', sideSupported: false, isGuest: true }, { text: '/btw' }]) {
    const log = sendWith(opts);
    assert.deepEqual([log.sent.length, log.normal, log.toasts.length, log.side], [0, 0, 1, null]);
  }
});

test('Shell 指令與傳給真人的 Telegram 訊息不攔截', () => {
  assert.equal(sendWith({ text: '/btw x', inputMode: 'shell', state: 'SHELL_IDLE' }).sent[0].type, 'shell_exec');
  assert.equal(sendWith({ text: '/btw x', isTGChat: true, sideSupported: false }).normal, 1);
});

test('浮層用原生 dialog，關閉走 close()', () => {
  const src = read('chat/SideQuestionDialog.js');
  assert.match(src, /<dialog\b/);
  assert.match(src, /\.showModal\(\)/);
  assert.match(src, /role="status"/);
  assert.doesNotMatch(src, /role="dialog"|aria-modal|key === 'Escape'|onClick=\{onClose\}/);
  assert.match(read('chat/ChatView.js'), /type: 'side_question_cancel'/);
  assert.match(read('ui/uiAtoms.js'), /command: '\/btw'/);
});
