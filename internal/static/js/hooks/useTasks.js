// ── 主題空間的純邏輯與 hook（無 JSX）────────────────────────
// 網址、排序、表單與讀寫都放這裡。core/core.js 已接近行數上限，不再加主題網址。
// GET /rooms 的項目要有 mode: "tasks" 才走新畫面；缺這個欄位時行為與舊工作室相同。

const TASKS_CHANGED_EVENT = 'miniapp:tasks-changed';
const TASK_OPEN_EVENT = 'miniapp:task-open';
const TASK_MANAGER_VIEW = '__manager__';
const TASK_UNDO_MS = 5000;
const TASK_TITLE_MAX = 100;
const TASK_GOAL_MAX = 4000;
const TASK_STATE_LABEL = {
  queued: '排隊', running: '執行中', needs_you: '等你',
  result: '已回報，待確認', done: '完成', stopped: '停止',
};
const TASK_STATE_RANK = { needs_you: 0, running: 1, result: 2, queued: 3, stopped: 4, done: 5 };

const roomModeById = new Map();
let pendingOpenTask = { roomId: '', taskId: '' };

function roomTasksUrl(roomId) { return `/rooms/${encodeURIComponent(roomId)}/tasks`; }
function taskUrl(id) { return `/tasks/${encodeURIComponent(id)}`; }
function taskActionUrl(id, action) { return `${taskUrl(id)}/${encodeURIComponent(action)}`; }

function roomIsTasksMode(room) {
  return !!(room && room.mode === 'tasks');
}

function rememberRoomModes(rooms) {
  roomModeById.clear();
  for (const room of Array.isArray(rooms) ? rooms : []) {
    if (room && room.id) roomModeById.set(room.id, room.mode === 'tasks' ? 'tasks' : 'workroom');
  }
}

function roomIsTasksModeId(roomId) {
  return roomModeById.get(roomId) === 'tasks';
}

function rememberOpenTask(roomId, taskId) {
  pendingOpenTask = { roomId: String(roomId || ''), taskId: String(taskId || '') };
  if (typeof window !== 'undefined') {
    window.dispatchEvent(new CustomEvent(TASK_OPEN_EVENT, { detail: pendingOpenTask }));
  }
}

function readOpenTask(roomId) {
  return pendingOpenTask.roomId === roomId ? pendingOpenTask.taskId : '';
}

function taskStateLabel(state) {
  return TASK_STATE_LABEL[state] || state || '';
}

/** 主題列表最上面的一行總結；數量為 0 的不寫。 */
function taskListSummary(tasks) {
  const list = Array.isArray(tasks) ? tasks : [];
  return [
    ['needs_you', '項等你處理'], ['result', '項待你確認'], ['running', '項執行中'], ['queued', '項排隊'],
  ].map(([state, text]) => [list.filter((task) => !taskIsClosed(task) && task.state === state).length, text])
    .filter(([count]) => count > 0)
    .map(([count, text]) => `${count} ${text}`)
    .join('・');
}

function taskIsClosed(task) {
  return !!(task && (task.state === 'done' || task.phase === 'done'));
}

/** 「需要你」最上面，其餘依狀態；已回報的與已結束的（完成、停止）各自收成一組。同狀態維持原順序。 */
function splitTasksForList(tasks) {
  const list = Array.isArray(tasks) ? tasks.slice() : [];
  const open = [];
  const reported = [];
  const done = [];
  for (const task of list) {
    if (taskIsClosed(task) || task.state === 'stopped') done.push(task);
    else (task.state === 'result' ? reported : open).push(task);
  }
  const rank = (task) => {
    const n = TASK_STATE_RANK[task && task.state];
    return Number.isFinite(n) ? n : 9;
  };
  open.sort((a, b) => rank(a) - rank(b));
  return { open, reported, done };
}

function pickDefaultTaskId(tasks, preferredId) {
  const list = Array.isArray(tasks) ? tasks : [];
  if (preferredId === TASK_MANAGER_VIEW) return TASK_MANAGER_VIEW;
  if (preferredId && list.some((task) => task.id === preferredId)) return preferredId;
  return TASK_MANAGER_VIEW;
}

function taskManagerSession(room, sessions) {
  if (room && room.manager_session && room.manager_session.id) return room.manager_session;
  const pmId = room && (room.pm_id || ((room.members || []).find((m) => m.role === 'pm') || {}).session_id);
  if (!pmId) return null;
  const found = (Array.isArray(sessions) ? sessions : []).find((item) => item && item.id === pmId);
  if (found) return found;
  const member = (room.members || []).find((item) => item.session_id === pmId) || {};
  return {
    id: pmId,
    name: member.session_name || '總管',
    agent_type: member.agent_type || 'claude',
    work_dir: member.work_dir || '',
    model: member.model || '',
    permission_mode: member.permission_mode || 'default',
    status: member.status || 'idle',
  };
}

function taskIsActiveMember(task) {
  const state = task && task.state;
  return state === 'queued' || state === 'running' || state === 'needs_you';
}

/** 整個空間的成員：總管在前，進行中／排隊中主題其次；已回報、完成或停止的進「先前的成員」，不跟主題列表重複佔位。 */
function collectRoomMembers(managerSession, tasks) {
  const current = [];
  const left = [];
  if (managerSession && managerSession.id) {
    current.push({
      kind: 'manager',
      session_id: managerSession.id,
      agent_type: managerSession.agent_type || 'claude',
      model: managerSession.model || '',
      status: managerSession.status || 'idle',
      task_id: '',
      task_title: '總管',
    });
  }
  for (const task of Array.isArray(tasks) ? tasks : []) {
    const agents = Array.isArray(task.agents) ? task.agents : [];
    const active = taskIsActiveMember(task);
    for (const agent of agents) {
      const row = {
        kind: 'task',
        session_id: agent.session_id || '',
        agent_type: agent.agent_type || task.agent_type || 'claude',
        model: agent.model || '',
        status: agent.status || task.state || '',
        task_id: task.id,
        task_title: task.title || '主題',
        task_state: task.state || '',
        joined_at: agent.joined_at || '',
        left_at: agent.left_at || '',
      };
      if (!active || agent.left_at) left.push(row);
      else current.push(row);
    }
  }
  return { current, left };
}

function taskAgentLabel(agentType) {
  return (typeof AGENT_LABEL === 'object' && AGENT_LABEL[agentType]) || agentType || 'Claude';
}

function taskChatSession(task) {
  if (!task) return null;
  const session = task.session && typeof task.session === 'object' ? task.session : null;
  if (session && session.id) return session;
  if (!task.session_id) return null;
  return {
    id: task.session_id,
    name: task.title || '主題',
    agent_type: task.agent_type || 'claude',
    work_dir: task.work_dir || '',
    model: task.model || '',
    effort: task.effort || '',
    permission_mode: task.permission_mode || 'default',
    status: task.state === 'running' ? 'running' : 'idle',
  };
}

function taskCanCancel(task) {
  const state = task && task.state;
  return state === 'queued' || state === 'running' || state === 'needs_you' || state === 'result';
}

function taskCanDone(task) {
  const state = task && task.state;
  return state === 'result' || state === 'needs_you' || state === 'running';
}

function taskCanReopen(task) {
  const state = task && task.state;
  return state === 'done' || state === 'stopped';
}

function taskIsRunning(task) {
  const state = task && task.state;
  return state === 'running' || state === 'needs_you';
}

function taskUnstartedFollowUps(tasks, parentId) {
  return (Array.isArray(tasks) ? tasks : []).filter((item) => item && item.parent_id === parentId && (item.phase === 'queued' || item.state === 'queued'));
}

function taskDeleteDescription(task, tasks) {
  const parts = ['主題和對話會刪除，刪除後 5 秒內可以復原。資料夾裡的檔案不會動。'];
  if (taskIsRunning(task)) parts.push('這個主題正在跑，會先停止再刪除。');
  const waiting = taskUnstartedFollowUps(tasks, task && task.id);
  if (waiting.length) parts.push('從這裡另開、還沒開始的主題，會拿不到這個主題的結論。');
  return parts.join('');
}

function taskMenuActions(task) {
  const items = [];
  if (taskCanDone(task)) items.push('done');
  if (taskCanCancel(task)) items.push('cancel');
  if (taskCanReopen(task)) items.push('reopen');
  items.push('continue', 'delete');
  return items;
}

function taskFormInit(defaults) {
  const d = defaults || {};
  return {
    title: '',
    goal: '',
    agent_type: d.agent_type || 'claude',
    model: d.model || '',
    effort: d.effort || '',
    permission_mode: d.permission_mode || 'default',
    work_dir: d.work_dir || '',
    parent_id: '',
    branch: '',
  };
}

function taskParentLiveSettings(parent) {
  const session = parent && parent.session && typeof parent.session === 'object' ? parent.session : null;
  const agentType = (session && session.agent_type) || (parent && parent.agent_type) || '';
  return {
    agent_type: agentType,
    model: session && session.model != null ? session.model : ((parent && parent.model) || ''),
    effort: session && session.effort != null ? session.effort : ((parent && parent.effort) || ''),
    permission_mode: (session && session.permission_mode) || (parent && parent.permission_mode) || 'default',
    work_dir: (parent && parent.work_dir) || '',
    branch: (parent && parent.branch) || '',
  };
}

/** 另開相關主題：標題與目標留空，設定沿用原主題（模型／思考強度／權限優先用會話目前值）。 */
function taskFormInitFromParent(parent, defaults) {
  const form = taskFormInit(defaults);
  if (!parent) return form;
  const live = taskParentLiveSettings(parent);
  return {
    ...form,
    agent_type: live.agent_type || form.agent_type,
    model: live.model || '',
    effort: live.agent_type === 'cursor' ? '' : (live.effort || ''),
    permission_mode: live.permission_mode || 'default',
    work_dir: live.work_dir || form.work_dir,
    parent_id: parent.id || '',
    parent_work_dir: live.work_dir || '',
    parent_branch: live.branch || '',
    branch: live.branch || '',
  };
}

function taskFormError(form) {
  const title = String(form && form.title || '').trim();
  if (!title) return '請輸入主題標題';
  if (title.length > TASK_TITLE_MAX) return `主題標題最多 ${TASK_TITLE_MAX} 個字`;
  if (String(form && form.goal || '').length > TASK_GOAL_MAX) return `目標最多 ${TASK_GOAL_MAX} 個字`;
  if (!String(form && form.agent_type || '').trim()) return '請選擇 agent';
  if (!String(form && form.work_dir || '').trim()) return '請選擇資料夾';
  return '';
}

function taskFormBody(form) {
  const body = {
    title: String(form.title || '').trim(),
    goal: String(form.goal || '').trim(),
    agent_type: form.agent_type || 'claude',
    model: form.model || '',
    effort: form.agent_type === 'cursor' ? '' : (form.effort || ''),
    permission_mode: form.permission_mode || 'default',
    work_dir: String(form.work_dir || '').trim(),
  };
  const parentId = String(form && form.parent_id || '').trim();
  if (parentId) {
    body.parent_id = parentId;
    const workDir = String(form.work_dir || '').trim();
    const parentDir = String(form.parent_work_dir || '').trim();
    const branch = String(form.branch || '').trim();
    if (branch && workDir === parentDir) body.branch = branch;
  }
  return body;
}

async function taskReadError(res, fallback) {
  try {
    const data = await res.json();
    if (data && data.error) return data.error;
  } catch (_) {}
  return fallback;
}

// 按了刪除、還在復原時間內的主題：先從列表藏起來，時間到才真的刪。
const pendingTaskDeletes = new Set();

function useRoomTasks(roomId) {
  const [tasks, setTasks] = useState([]);
  const [needsYou, setNeedsYou] = useState(0);
  const [unread, setUnread] = useState(0);
  const [error, setError] = useState('');
  const [loaded, setLoaded] = useState(false);
  const generation = useRef(0);

  const load = useCallback(async () => {
    if (!roomId) return;
    const mine = ++generation.current;
    try {
      const res = await apiFetch(roomTasksUrl(roomId));
      if (mine !== generation.current) return;
      if (!res.ok) { setError(await taskReadError(res, '載入主題失敗')); return; }
      const data = await res.json();
      if (mine !== generation.current) return;
      setTasks((Array.isArray(data && data.tasks) ? data.tasks : []).filter((task) => !pendingTaskDeletes.has(task.id)));
      setNeedsYou(Number(data && data.needs_you) || 0);
      setUnread(Number(data && data.unread) || 0);
      setError('');
      setLoaded(true);
    } catch (_) {
      if (mine === generation.current) setError('載入主題失敗');
    }
  }, [roomId]);

  useEffect(() => {
    setLoaded(false);
    setTasks([]);
    load();
    let debounce = null;
    const schedule = (event) => {
      const detail = event && event.detail;
      if (detail && detail.room_id && detail.room_id !== roomId) return;
      clearTimeout(debounce);
      debounce = setTimeout(load, 150);
    };
    window.addEventListener(TASKS_CHANGED_EVENT, schedule);
    return () => { ++generation.current; clearTimeout(debounce); window.removeEventListener(TASKS_CHANGED_EVENT, schedule); };
  }, [load, roomId]);

  return { tasks, needsYou, unread, error, loaded, reload: load };
}

function useTaskDetail(taskId, roomId) {
  const [task, setTask] = useState(null);
  const [error, setError] = useState('');
  const generation = useRef(0);

  const load = useCallback(async () => {
    if (!taskId || taskId === TASK_MANAGER_VIEW) { setTask(null); setError(''); return; }
    const mine = ++generation.current;
    try {
      const res = await apiFetch(taskUrl(taskId));
      if (mine !== generation.current) return;
      if (!res.ok) {
        if (res.status === 404 && roomId) {
          rememberOpenTask(roomId, TASK_MANAGER_VIEW);
          setTask(null);
          setError('');
          return;
        }
        setError(await taskReadError(res, '載入主題失敗'));
        setTask(null);
        return;
      }
      const data = await res.json();
      if (mine !== generation.current) return;
      setTask(data);
      setError('');
    } catch (_) {
      if (mine === generation.current) setError('載入主題失敗');
    }
  }, [taskId, roomId]);

  useEffect(() => {
    load();
    const onChanged = (event) => {
      const detail = event && event.detail;
      if (detail && detail.task_id && detail.task_id !== taskId) return;
      load();
    };
    window.addEventListener(TASKS_CHANGED_EVENT, onChanged);
    return () => { ++generation.current; window.removeEventListener(TASKS_CHANGED_EVENT, onChanged); };
  }, [load, taskId]);

  return { task, error, reload: load };
}

async function postTaskAction(task, action) {
  const res = await apiFetch(taskActionUrl(task.id, action), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ revision: task.revision }),
  });
  if (!res.ok) {
    const err = new Error(await taskReadError(res, '更新主題失敗'));
    err.status = res.status;
    throw err;
  }
  return res.json();
}

async function deleteRoomTask(task) {
  const res = await apiFetch(taskUrl(task.id), { method: 'DELETE' });
  if (!res.ok && res.status !== 404) {
    const err = new Error(await taskReadError(res, '刪除主題失敗'));
    err.status = res.status;
    throw err;
  }
}

function announceTaskChange(task) {
  window.dispatchEvent(new CustomEvent(TASKS_CHANGED_EVENT, { detail: { room_id: task.room_id, task_id: task.id } }));
}

/** 刪除無法從伺服器救回，所以先等復原時間過了才送出；這段時間關掉頁面就等於沒刪。 */
function deleteRoomTaskWithUndo(task) {
  if (pendingTaskDeletes.has(task.id)) return;
  pendingTaskDeletes.add(task.id);
  announceTaskChange(task);
  const settle = () => { pendingTaskDeletes.delete(task.id); announceTaskChange(task); };
  const timer = setTimeout(async () => {
    try {
      await deleteRoomTask(task);
    } catch (err) {
      showToast((err && err.message) || '刪除主題失敗', { error: true, duration: 5000 });
    }
    settle();
  }, TASK_UNDO_MS);
  showToast(`已刪除「${task.title}」`, { duration: TASK_UNDO_MS, action: { label: '復原', onClick: () => { clearTimeout(timer); settle(); } } });
}

/** 收起後可以一次復原。finished 是伺服器剛回的主題（帶最新 revision）；之後又被改過的不動它。 */
function offerTaskReopen(finished, message) {
  showToast(message, {
    duration: TASK_UNDO_MS,
    action: {
      label: '復原',
      onClick: async () => {
        let missed = 0;
        for (const task of finished) {
          try { await postTaskAction(task, 'reopen'); } catch (_) { missed += 1; }
        }
        announceTaskChange(finished[0]);
        if (missed) showToast(`${missed} 個主題沒有復原，請到「已結束」重新打開`, { error: true, duration: 5000 });
      },
    },
  });
}

async function handleTaskConflict(err, reload) {
  if (!err || err.status !== 409) return false;
  if (typeof reload === 'function') await reload();
  if (typeof showToast === 'function') showToast(err.message || '主題已被更新，請重新整理後再試', { error: true });
  return true;
}

async function createRoomTask(roomId, form) {
  const res = await apiFetch(roomTasksUrl(roomId), {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(taskFormBody(form)),
  });
  if (!res.ok) throw new Error(await taskReadError(res, '建立主題失敗'));
  return res.json();
}
