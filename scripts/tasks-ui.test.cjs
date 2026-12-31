// 任務模式前端：網址、排序、表單、模式判斷與接線。
// 執行：node --test scripts/tasks-ui.test.cjs
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');

const ROOT = path.join(__dirname, '..');
const JS = path.join(ROOT, 'internal/static/js');
const read = (rel) => fs.readFileSync(path.join(JS, rel), 'utf8');
const readRoot = (rel) => fs.readFileSync(path.join(ROOT, rel), 'utf8');

const ctx = vm.createContext({
  URL, CustomEvent: class CustomEvent { constructor(type, init) { this.type = type; this.detail = init && init.detail; } },
  window: { dispatchEvent() {} },
});
vm.runInContext('const AGENT_LABEL = { claude: "Claude", codex: "Codex", cursor: "Cursor" };', ctx);
vm.runInContext(read('hooks/useTasks.js'), ctx, { filename: 'hooks/useTasks.js' });
const g = vm.runInContext(`({
  roomTasksUrl, taskUrl, taskActionUrl, roomIsTasksMode, rememberRoomModes, roomIsTasksModeId,
  splitTasksForList, taskListSummary, pickDefaultTaskId, taskStateLabel, taskFormInit, taskFormInitFromParent, taskFormError, taskFormBody,
  taskChatSession, taskCanCancel, taskCanDone, taskCanReopen, TASKS_CHANGED_EVENT, TASK_MANAGER_VIEW, taskManagerSession,
  collectRoomMembers, taskMenuActions, taskDeleteDescription, taskUnstartedFollowUps,
})`, ctx);

test('刪除主題先等復原時間，按復原就不送出', async () => {
  const calls = [], toasts = [], timers = new Map();
  let next = 0;
  const c = vm.createContext({
    CustomEvent: class { constructor(type) { this.type = type; } }, window: { dispatchEvent() {} },
    setTimeout: (fn) => { timers.set(++next, fn); return next; }, clearTimeout: (id) => timers.delete(id),
    showToast: (message, opts) => toasts.push({ message, opts }),
    apiFetch: async (url, init) => { calls.push([init.method, url, init.body]); return { ok: !url.includes('/bad/'), status: 409, json: async () => ({}) }; },
  });
  vm.runInContext(read('hooks/useTasks.js'), c, { filename: 'hooks/useTasks.js' });
  const h = vm.runInContext('({ deleteRoomTaskWithUndo, offerTaskReopen, pendingTaskDeletes })', c);
  const task = { id: 't1', room_id: 'r1', title: '甲', revision: 3 };

  h.deleteRoomTaskWithUndo(task);
  assert.equal(h.pendingTaskDeletes.has('t1'), true);
  toasts.at(-1).opts.action.onClick();
  assert.equal(h.pendingTaskDeletes.has('t1'), false);
  assert.equal(timers.size, 0);
  assert.equal(calls.length, 0);

  h.deleteRoomTaskWithUndo(task);
  await [...timers.values()][0]();
  assert.deepEqual(calls.map((x) => x.slice(0, 2)), [['DELETE', '/tasks/t1']]);
  assert.equal(h.pendingTaskDeletes.size, 0);

  calls.length = 0;
  h.offerTaskReopen([task, { ...task, id: 'bad' }], '已收起');
  await toasts.at(-1).opts.action.onClick();
  assert.deepEqual(calls, [['POST', '/tasks/t1/reopen', '{"revision":3}'], ['POST', '/tasks/bad/reopen', '{"revision":3}']]);
  assert.match(toasts.at(-1).message, /^1 個主題沒有復原/);
});

test('任務網址會編碼識別碼', () => {
  assert.equal(g.roomTasksUrl('r/1'), '/rooms/r%2F1/tasks');
  assert.equal(g.taskUrl('t 1'), '/tasks/t%201');
  assert.equal(g.taskActionUrl('t1', 'cancel'), '/tasks/t1/cancel');
});

test('只有 mode 為 tasks 才算任務模式', () => {
  assert.equal(g.roomIsTasksMode({ id: 'r1', mode: 'tasks' }), true);
  assert.equal(g.roomIsTasksMode({ id: 'r1', mode: 'workroom' }), false);
  assert.equal(g.roomIsTasksMode({ id: 'r1' }), false);
  g.rememberRoomModes([{ id: 'r1', mode: 'tasks' }, { id: 'r2' }]);
  assert.equal(g.roomIsTasksModeId('r1'), true);
  assert.equal(g.roomIsTasksModeId('r2'), false);
});

test('需要你排最上面，完成的另外收合', () => {
  const tasks = [
    { id: 'a', title: '完成項', state: 'done' },
    { id: 'b', title: '執行中', state: 'running' },
    { id: 'c', title: '等你處理', state: 'needs_you' },
    { id: 'd', title: '排隊', state: 'queued' },
    { id: 'e', title: '已回報', state: 'result' },
    { id: 'f', title: '停掉的', state: 'stopped' },
  ];
  const { open, reported, done } = g.splitTasksForList(tasks);
  assert.deepEqual(JSON.parse(JSON.stringify(open.map((t) => t.id))), ['c', 'b', 'd']);
  assert.deepEqual(JSON.parse(JSON.stringify(done.map((t) => t.id))), ['a', 'f']);
  assert.deepEqual(Array.from(reported, (t) => t.id), ['e']);
  assert.equal(g.pickDefaultTaskId(tasks, ''), g.TASK_MANAGER_VIEW);
  assert.equal(g.pickDefaultTaskId(tasks, 'b'), 'b');
  assert.equal(g.pickDefaultTaskId([], ''), g.TASK_MANAGER_VIEW);
  assert.equal(g.pickDefaultTaskId(tasks, g.TASK_MANAGER_VIEW), g.TASK_MANAGER_VIEW);
  assert.equal(g.taskManagerSession({
    pm_id: 'pm1',
    manager_session: { id: 'pm1', name: '總管', work_dir: '/tmp/app', model: 'opus', permission_mode: 'default' },
  }, []).work_dir, '/tmp/app');
  assert.equal(g.taskManagerSession({ pm_id: 'pm1', members: [{ session_id: 'pm1', session_name: '總管', role: 'pm' }] }, []).id, 'pm1');
  assert.equal(g.taskStateLabel('needs_you'), '等你');
  assert.equal(g.taskListSummary(tasks), '1 項等你處理・1 項待你確認・1 項執行中・1 項排隊');
  assert.equal(g.taskListSummary([{ state: 'result' }, { state: 'result' }, { state: 'result', phase: 'done' }]), '2 項待你確認');
  assert.equal(g.taskListSummary([]), '');
});

test('成員彙整整個主題，已回報與完成的進先前的成員', () => {
  const members = g.collectRoomMembers(
    { id: 'pm1', agent_type: 'claude', model: 'opus', status: 'idle' },
    [
      { id: 't1', title: '跑著', state: 'running', agents: [{ session_id: 's1', agent_type: 'claude', model: 'sonnet', joined_at: '1' }] },
      { id: 't2', title: '做完', state: 'done', agents: [{ session_id: 's2', agent_type: 'codex', model: '', joined_at: '2', left_at: '3' }] },
      { id: 't3', title: '回報了', state: 'result', agents: [{ session_id: 's3', agent_type: 'claude', model: '', joined_at: '4' }] },
    ]
  );
  assert.equal(members.current.length, 2);
  assert.equal(members.current[0].kind, 'manager');
  assert.equal(members.current[1].task_id, 't1');
  assert.deepEqual(Array.from(members.left, (m) => m.task_id), ['t2', 't3']);
});

test('新增任務表單檢查必填欄位', () => {
  const form = g.taskFormInit({ work_dir: 'C:\\\\work\\\\app' });
  assert.equal(g.taskFormError(form), '請輸入主題標題');
  form.title = '修登入錯誤';
  assert.equal(g.taskFormError(form), '');
  const body = g.taskFormBody({ ...form, goal: '顯示原因', agent_type: 'cursor', effort: 'high' });
  assert.equal(body.effort, '');
  assert.equal(body.work_dir, 'C:\\\\work\\\\app');
  assert.equal(body.parent_id, undefined);
});

test('接續任務會預填父任務設定並帶 parent_id', () => {
  const form = g.taskFormInitFromParent({
    id: 't-parent', title: '先查原因', agent_type: 'codex', model: 'gpt',
    effort: 'high', permission_mode: 'acceptEdits', work_dir: '/tmp/app', branch: 'feat',
    session: { id: 's-parent', agent_type: 'codex', model: 'gpt-live', effort: 'low', permission_mode: 'default' },
  }, { work_dir: '/other' });
  assert.equal(form.title, '');
  assert.equal(form.goal, '');
  assert.equal(form.agent_type, 'codex');
  assert.equal(form.model, 'gpt-live');
  assert.equal(form.effort, 'low');
  assert.equal(form.permission_mode, 'default');
  assert.equal(form.work_dir, '/tmp/app');
  assert.equal(form.parent_id, 't-parent');
  form.title = '接著修';
  const body = g.taskFormBody(form);
  assert.equal(body.parent_id, 't-parent');
  assert.equal(body.branch, 'feat');
  assert.equal(body.agent_type, 'codex');
});

test('接續時換資料夾不送父任務分支', () => {
  const form = g.taskFormInitFromParent({
    id: 't-parent', title: '先查原因', agent_type: 'claude', model: 'opus',
    effort: 'high', permission_mode: 'acceptEdits', work_dir: '/tmp/app', branch: 'feat',
  }, {});
  form.title = '換資料夾';
  form.work_dir = '/tmp/other';
  form.branch = '';
  const body = g.taskFormBody(form);
  assert.equal(body.parent_id, 't-parent');
  assert.equal(body.work_dir, '/tmp/other');
  assert.equal(body.branch, undefined);
});

test('聊天畫面優先使用任務附上的 session', () => {
  const session = g.taskChatSession({
    session_id: 's1', title: '修登入錯誤', agent_type: 'claude',
    session: { id: 's1', name: '匿名會話', agent_type: 'claude' },
  });
  assert.equal(session.id, 's1');
  assert.equal(session.name, '匿名會話');
  assert.equal(g.taskCanCancel({ state: 'running' }), true);
  assert.equal(g.taskCanDone({ state: 'result' }), true);
  assert.equal(g.taskCanDone({ state: 'stopped' }), false);
  assert.equal(g.taskCanReopen({ state: 'done' }), true);
  assert.deepEqual(JSON.parse(JSON.stringify(g.taskMenuActions({ state: 'result' }))), ['done', 'cancel', 'continue', 'delete']);
  assert.deepEqual(JSON.parse(JSON.stringify(g.taskMenuActions({ state: 'queued' }))), ['cancel', 'continue', 'delete']);
  assert.deepEqual(JSON.parse(JSON.stringify(g.taskMenuActions({ state: 'done' }))), ['reopen', 'continue', 'delete']);
  assert.equal(g.taskDeleteDescription({ id: 't1', state: 'result' }, []), '主題和對話會刪除，刪除後 5 秒內可以復原。資料夾裡的檔案不會動。');
  assert.match(g.taskDeleteDescription({ id: 't1', state: 'running' }, []), /會先停止再刪除/);
  assert.match(g.taskDeleteDescription({ id: 't1', state: 'result' }, [{ id: 't2', parent_id: 't1', phase: 'queued', state: 'queued' }]), /拿不到這個主題的結論/);
  assert.equal(g.taskUnstartedFollowUps([{ id: 't2', parent_id: 't1', phase: 'active', state: 'running' }], 't1').length, 0);
});

test('新檔已依依賴順序登記，對話框使用原生 dialog', () => {
  const html = readRoot('internal/static/index.html');
  const order = [...html.matchAll(/src="\.\/js\/([^"]+)"/g)].map((m) => m[1]);
  const idx = (name) => order.indexOf(name);
  assert.ok(idx('hooks/useTasks.js') > idx('hooks/rooms.js'));
  assert.ok(idx('session/TasksSection.js') > idx('session/TaskFormModal.js'));
  assert.ok(idx('session/TaskSidePane.js') > idx('session/TasksSection.js'));
  assert.ok(idx('session/TaskSidePane.js') > idx('session/TaskMembers.js'));
  assert.ok(idx('session/RoomsSection.js') > idx('session/TaskSidePane.js'));
  assert.ok(idx('session/TaskView.js') > idx('chat/ChatView.js'));
  assert.ok(idx('app.js') > idx('session/TaskView.js'));
  const modal = read('session/TaskFormModal.js');
  assert.match(modal, /<dialog\b/);
  assert.match(modal, /ra-dialog-room/);
  assert.match(modal, /\.showModal\(\)/);
  assert.doesNotMatch(modal, /role="dialog"/);
  assert.doesNotMatch(modal, /ra-dialog-task/);
});

test('SessionView 只轉發 tasks_changed，app 依模式切換畫面', () => {
  const sessionView = read('session/SessionView.js');
  assert.match(sessionView, /tasks_changed/);
  assert.match(sessionView, /TASKS_CHANGED_EVENT/);
  assert.ok(sessionView.split('\n').length <= 850);
  const app = read('app.js');
  assert.match(app, /roomIsTasksModeId\(openRoomId\)/);
  assert.match(app, /<TaskView /);
  assert.match(app, /<RoomView /);
  assert.match(app, /if \(roomScreen\) \{/);
  assert.match(app, /if \(!roomIsTasksModeId\(openRoomId\)\) return roomScreen;/);
  assert.match(app, /<div hidden>/);
  assert.doesNotMatch(app, /new WebSocket/);
  const rooms = read('session/RoomsSection.js');
  assert.match(rooms, /roomIsTasksMode\(r\)/);
  assert.doesNotMatch(rooms, /<TasksSection /);
  assert.match(rooms, /TASKS_CHANGED_EVENT/);
  assert.match(rooms, /miniapp:sessions-changed/);
  assert.match(rooms, /setTimeout\(load, 150\)/);
  assert.match(rooms, /needs_you/);
  assert.match(rooms, /主題和主題對話/);
  const view = read('session/TaskView.js');
  assert.match(view, /ResizeObserver/);
  assert.match(view, /clientWidth >= 960/);
  assert.match(view, /sidebarVisible/);
  assert.doesNotMatch(view, /task-drawer/);
  assert.match(view, /開啟主題與成員/);
  assert.match(view, /ra-btn-danger/);
  assert.match(view, /另開相關主題/);
  assert.match(view, /TASK_MANAGER_VIEW/);
  assert.match(view, /ROOMS_CHANGED_EVENT/);
  assert.match(view, /setTimeout\(loadRoom, 150\)/);
  assert.match(view, /roomGeneration/);
  assert.match(read('hooks/useTasks.js'), /setTimeout\(load, 150\)/);
  assert.match(view, /›/);
  assert.match(view, /!tasks\.some\(\(item\) => item\.id === preferred\)/);
  assert.match(read('session/TaskFormModal.js'), /taskFormInitFromParent/);
  assert.match(read('session/TaskSidePane.js'), /<TasksSection /);
  assert.match(read('session/TaskSidePane.js'), /<TaskMembers /);
  assert.match(read('session/TaskSidePane.js'), /同時執行上限/);
  assert.match(read('session/TaskSidePane.js'), /miniapp:open-settings/);
  assert.match(read('session/TaskSidePane.js'), /focus: 'task-limits'/);
  assert.match(app, /miniapp:open-settings/);
  assert.match(app, /openTarget=\{settingsTarget\}/);
  assert.match(read('ui/SettingsModal.js'), /task-mode-settings/);
  assert.match(read('ui/GeneralSettings.js'), /id="task-mode-settings"/);
  assert.match(read('session/TasksSection.js'), /openTask\(TASK_MANAGER_VIEW\)/);
  const list = read('session/TasksSection.js');
  assert.match(list, /task.state === 'result'/);
  assert.match(list, /標記完成/);
  assert.match(list, /ContextMenu/);
  assert.match(list, /useLongPress/);
  assert.match(list, /ConfirmDialog|TaskDeleteDialog/);
  assert.match(list, /handleTaskConflict/);
  assert.match(view, /更多操作/);
  assert.match(view, /TaskDeleteDialog/);
  assert.match(view, /handleTaskConflict/);
  assert.match(read('hooks/useTasks.js'), /method: 'DELETE'/);
  assert.match(read('hooks/useTasks.js'), /res\.status === 404/);
  assert.match(read('hooks/useTasks.js'), /rememberOpenTask\(roomId, TASK_MANAGER_VIEW\)/);
  assert.doesNotMatch(view, /new WebSocket/);
  assert.doesNotMatch(view, /matchMedia/);
  const members = read('session/TaskMembers.js');
  assert.match(members, /collectRoomMembers/);
  assert.match(members, /先前的成員/);
  assert.match(members, /aria-expanded=\{leftOpen\}/);
  const form = read('session/RoomFormModal.js');
  assert.match(form, /omitMembers/);
  assert.match(app, /rememberOpenTask\(id, taskId \|\| TASK_MANAGER_VIEW\)/);
  assert.match(app, /readOpenTask\(roomId\)/);
  assert.match(app, /!history\.state\?\.miniappNav/);
  const html = readRoot('internal/static/index.html');
  assert.match(html, /@container \(min-width: 960px\)/);
  assert.match(html, /@container \(max-width: 959px\)/);
  assert.doesNotMatch(html, /task-drawer/);
  assert.doesNotMatch(html, /ra-dialog-task/);
  assert.doesNotMatch(html, /\.task-screen \.ra-btn/);
  assert.match(html, /@media \(pointer: coarse\) \{ \.ra-btn \{ min-height: 44px; \} \}/);
});
