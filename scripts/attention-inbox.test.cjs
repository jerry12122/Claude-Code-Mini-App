// 側欄「等你處理」：普通會話哪些要列、順序與文字。
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const assert = require('node:assert/strict');

const read = (name) => fs.readFileSync(path.join(__dirname, '../internal/static/js', name), 'utf8').replace(/\r\n/g, '\n');
const inbox = read('session/AttentionInbox.js');
const ctx = vm.createContext({
  sessionUnreadCount: (s) => s.unread_count || 0,
  sessionLastActiveMs: (s) => s.at || 0,
  workDirBasename: (dir) => dir.split('/').pop(),
});
vm.runInContext(inbox.slice(0, inbox.indexOf('function AttentionInbox(')), ctx);

const items = ctx.sessionAttentionItems([
  { id: 'old', name: '舊結果', status: 'idle', unread_count: 2, at: 1, work_dir: '/repo/app', attention_preview: '做好了' },
  { id: 'new', name: '新結果', status: 'idle', unread_count: 1, at: 5 },
  { id: 'read', name: '看過了', status: 'idle', unread_count: 0, at: 9 },
  { id: 'busy', name: '還在跑', status: 'running', unread_count: 3, at: 9 },
  { id: 'later', name: '待回看', status: 'idle', unread_count: 0, manual_unread: true, at: 3 },
  { id: 'ask', name: '等授權', status: 'awaiting_confirm', at: 2 },
  { id: 'answer', name: '等回答', status: 'awaiting_input', at: 4 },
  { id: 'worker', name: '成員結果', status: 'idle', unread_count: 1, at: 9 },
  { id: 'worker-ask', name: '成員等授權', status: 'awaiting_shell_confirm', at: 1 },
  { id: 'tg', name: '聊天室', agent_type: 'telegram', status: 'idle', unread_count: 8, at: 9 },
], [{ id: 'r', member_ids: ['worker', 'worker-ask'] }, { id: 'r2' }]);
assert.deepEqual(Array.from(items, (i) => `${i.key}:${i.label}`), [
  'answer:要回答', 'ask:要授權', 'worker-ask:要授權', 'new:新結果', 'later:待回看', 'old:新結果',
]);
assert.equal(items.find((i) => i.key === 'old').roomName, 'app');
assert.deepEqual(['old', 'new'].map((k) => items.find((i) => i.key === k).preview), ['做好了', '']);
assert.equal(ctx.sessionAttentionItems(undefined, []).length, 0);

// 蘋果與玻璃風格沒有工作室時會藏起 .ra-rooms 的內容，「等你處理」必須在它外面。
const rooms = read('session/RoomsSection.js');
assert.ok(rooms.indexOf('<AttentionInbox ') < rooms.indexOf('<section className="ra-rooms'));
console.log('attention inbox: session items, order, labels, placement passed');
