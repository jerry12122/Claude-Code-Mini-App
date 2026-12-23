/** 任務模式空間：中間任務頁（沿用現有聊天畫面）、右側成員。
 *  側欄看得到時，任務列表只留在側欄。主區寬度小於 960px 時，列表變抽屜，成員從下方滑出。
 *  對話連到任務的 session_id。寬窄依 .task-screen 自己的寬度，不看整個視窗。 */

function TaskView({ roomId, sessions, onClose, onOpenComposer, sidebarVisible }) {
  const screenRef = useRef(null);
  const [room, setRoom] = useState(null);
  const [roomError, setRoomError] = useState('');
  const { tasks, loaded } = useRoomTasks(roomId);
  const [taskId, setTaskId] = useState(() => readOpenTask(roomId));
  const { task, error: taskError, reload } = useTaskDetail(taskId === TASK_MANAGER_VIEW ? '' : taskId);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [membersOpen, setMembersOpen] = useState(false);
  const [formOpen, setFormOpen] = useState(false);
  const [formParent, setFormParent] = useState(null);
  const [busy, setBusy] = useState('');
  const [actionError, setActionError] = useState('');
  const [isWideTask, setIsWideTask] = useState(false);

  useEffect(() => {
    const el = screenRef.current;
    if (!el) return undefined;
    const sync = () => setIsWideTask(el.clientWidth >= 960);
    sync();
    if (typeof ResizeObserver === 'undefined') return undefined;
    const observer = new ResizeObserver(sync);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  useEffect(() => {
    let cancelled = false;
    apiFetch(roomUrl(roomId)).then(async (res) => {
      if (cancelled) return;
      if (!res.ok) { setRoomError(await taskReadError(res, '載入空間失敗')); return; }
      setRoom(await res.json());
      setRoomError('');
    }).catch(() => { if (!cancelled) setRoomError('載入空間失敗'); });
    return () => { cancelled = true; };
  }, [roomId]);

  useEffect(() => {
    const onOpen = (event) => {
      const detail = event && event.detail;
      if (!detail || detail.roomId !== roomId || !detail.taskId) return;
      setTaskId(detail.taskId);
      setDrawerOpen(false);
    };
    window.addEventListener(TASK_OPEN_EVENT, onOpen);
    return () => window.removeEventListener(TASK_OPEN_EVENT, onOpen);
  }, [roomId]);

  useEffect(() => {
    if (!loaded) return;
    const preferred = taskId || readOpenTask(roomId);
    // 剛建立的任務可能還沒出現在列表裡，先留在該 id，避免被預設任務蓋回去。
    if (preferred && preferred !== TASK_MANAGER_VIEW && !tasks.some((item) => item.id === preferred)) return;
    const next = pickDefaultTaskId(tasks, preferred);
    if (next && next !== taskId) {
      rememberOpenTask(roomId, next);
      setTaskId(next);
    }
  }, [loaded, tasks, taskId, roomId]);

  const viewingManager = taskId === TASK_MANAGER_VIEW;
  const managerSession = taskManagerSession(room, sessions);
  const session = viewingManager ? managerSession : taskChatSession(task);
  const chatSessions = useMemo(() => {
    const list = Array.isArray(sessions) ? sessions.slice() : [];
    if (session && !list.some((item) => item.id === session.id)) list.unshift(session);
    return list;
  }, [sessions, session]);

  const runAction = async (action) => {
    if (!task || busy) return;
    setBusy(action); setActionError('');
    try {
      await postTaskAction(task, action);
      await reload();
      window.dispatchEvent(new CustomEvent(TASKS_CHANGED_EVENT, { detail: { room_id: roomId, task_id: task.id } }));
    } catch (err) {
      setActionError(err.message || '更新任務失敗');
    } finally {
      setBusy('');
    }
  };

  const openTask = (id, nextTaskId) => {
    rememberOpenTask(id, nextTaskId);
    setTaskId(nextTaskId);
    setDrawerOpen(false);
  };

  const showOwnList = !sidebarVisible;
  const compact = !isWideTask;
  const parentTask = task && task.parent_id ? tasks.find((item) => item.id === task.parent_id) : null;
  const openCreateForm = () => { setFormParent(null); setFormOpen(true); };
  const openContinueForm = () => { if (!task) return; setFormParent(task); setFormOpen(true); };
  const list = room ? (
    <TasksSection room={room} activeTaskId={taskId} onOpenTask={openTask} />
  ) : null;

  return (
    <section ref={screenRef} className={'task-screen h-app' + (sidebarVisible ? ' task-screen-sidebar' : '')}
      data-task-screen={roomId} aria-label={room ? room.name : '任務'}>
      <header className={'task-header flex min-w-0 shrink-0 border-b border-ra-line-soft bg-ra-card px-2 py-1.5 ' + (compact ? 'w-full flex-col flex-nowrap gap-1 overflow-hidden' : 'items-center gap-2')}>
        <div className="flex w-full min-w-0 items-center gap-1">
          <button type="button" onClick={onClose} aria-label="關閉任務空間" title="關閉任務空間"
            className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-ra-t3 hover:bg-ra-raised">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6" /></svg>
          </button>
          {showOwnList && compact ? (
            <button type="button" onClick={() => setDrawerOpen(true)} aria-label="開啟任務列表" aria-expanded={drawerOpen}
              className="task-icon-btn flex h-11 min-w-11 shrink-0 items-center justify-center rounded-lg px-2 text-sm font-semibold text-ra-t2 hover:bg-ra-raised">任務</button>
          ) : null}
          {compact ? <div className="min-w-0 flex-1" /> : (
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-base font-bold text-ra-t1" title={viewingManager ? '總管' : (task ? task.title : (room && room.name) || '任務')}>
                {viewingManager ? '總管' : (task ? task.title : (room && room.name) || '任務')}
              </h1>
              {viewingManager ? (
                <p className="truncate text-xs text-ra-t3">派完工就結束，結果回來再叫醒</p>
              ) : task ? (
                <p className="truncate text-xs text-ra-t3">
                  {taskStateLabel(task.state)}
                  {' · '}{taskAgentLabel(task.agent_type)}
                  {' · '}{task.model || '預設模型'}
                  {parentTask ? ' · 接續自 ' + parentTask.title : ''}
                </p>
              ) : (
                <p className="truncate text-xs text-ra-t4">{room ? room.name : '載入中…'}</p>
              )}
            </div>
          )}
          {compact ? null : (
            <>
              <button type="button" onClick={() => openTask(roomId, TASK_MANAGER_VIEW)}
                className="ra-btn shrink-0">總管</button>
              {task && !viewingManager ? (
                <button type="button" onClick={openContinueForm}
                  className="ra-btn shrink-0">接續這個任務</button>
              ) : null}
              {task && !viewingManager && taskCanCancel(task) ? (
                <button type="button" disabled={!!busy} onClick={() => runAction('cancel')}
                  className="ra-btn ra-btn-danger shrink-0">{busy === 'cancel' ? '停止中…' : '停止'}</button>
              ) : null}
              {task && !viewingManager && taskCanDone(task) ? (
                <button type="button" disabled={!!busy} onClick={() => runAction('done')}
                  className="ra-btn ra-btn-primary shrink-0">{busy === 'done' ? '完成中…' : '完成'}</button>
              ) : null}
              {task && !viewingManager && taskCanReopen(task) ? (
                <button type="button" disabled={!!busy} onClick={() => runAction('reopen')}
                  className="ra-btn shrink-0">{busy === 'reopen' ? '打開中…' : '重新打開'}</button>
              ) : null}
            </>
          )}
          {compact ? (
            <button type="button" onClick={() => setMembersOpen(true)} aria-label="開啟成員" aria-expanded={membersOpen}
              className="task-icon-btn flex h-11 min-w-11 shrink-0 items-center justify-center rounded-lg px-2 text-sm font-semibold text-ra-t2 hover:bg-ra-raised">成員</button>
          ) : null}
          <button type="button" onClick={openCreateForm} aria-label="新增任務"
            className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-lg font-semibold text-violet-400 hover:bg-violet-500/10">＋</button>
        </div>
        {compact ? (
          <div className="flex w-full min-w-0 items-center gap-2 px-1">
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-base font-bold text-ra-t1" title={viewingManager ? '總管' : (task ? task.title : (room && room.name) || '任務')}>
                {viewingManager ? '總管' : (task ? task.title : (room && room.name) || '任務')}
              </h1>
              {viewingManager ? (
                <p className="truncate text-xs text-ra-t3">派完工就結束，結果回來再叫醒</p>
              ) : task ? (
                <p className="truncate text-xs text-ra-t3">
                  {taskStateLabel(task.state)}
                  {' · '}{taskAgentLabel(task.agent_type)}
                  {' · '}{task.model || '預設模型'}
                  {parentTask ? ' · 接續自 ' + parentTask.title : ''}
                </p>
              ) : (
                <p className="truncate text-xs text-ra-t4">{room ? room.name : '載入中…'}</p>
              )}
            </div>
            {task && !viewingManager ? (
              <button type="button" onClick={openContinueForm} aria-label="接續這個任務"
                className="ra-btn shrink-0">接續</button>
            ) : null}
            {task && !viewingManager && taskCanCancel(task) ? (
              <button type="button" disabled={!!busy} onClick={() => runAction('cancel')}
                className="ra-btn ra-btn-danger shrink-0">{busy === 'cancel' ? '停止中…' : '停止'}</button>
            ) : null}
            {task && !viewingManager && taskCanDone(task) ? (
              <button type="button" disabled={!!busy} onClick={() => runAction('done')}
                className="ra-btn ra-btn-primary shrink-0">{busy === 'done' ? '完成中…' : '完成'}</button>
            ) : null}
            {task && !viewingManager && taskCanReopen(task) ? (
              <button type="button" disabled={!!busy} onClick={() => runAction('reopen')}
                className="ra-btn shrink-0">{busy === 'reopen' ? '打開中…' : '重新打開'}</button>
            ) : null}
          </div>
        ) : null}
      </header>
      {roomError || taskError || actionError ? (
        <div role="alert" className="shrink-0 px-3 py-1 text-xs text-red-300">{roomError || taskError || actionError}</div>
      ) : null}
      <div className="task-workspace min-h-0 min-w-0 flex-1">
        {showOwnList ? (
          <div className={'task-drawer' + (drawerOpen || isWideTask ? ' is-open' : '')}>
            {compact ? (
              <div className="flex items-center justify-between border-b border-ra-line-soft px-2 py-1">
                <span className="px-2 text-sm font-semibold text-ra-t1">任務</span>
                <button type="button" onClick={() => setDrawerOpen(false)} aria-label="關閉任務列表"
                  className="task-icon-btn flex h-11 w-11 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised">✕</button>
              </div>
            ) : (
              <div className="border-b border-ra-line-soft px-3 py-2 text-sm font-semibold text-ra-t1">任務</div>
            )}
            <div className="min-h-0 flex-1 overflow-y-auto app-scroll px-1 py-1">{list}</div>
          </div>
        ) : null}
        {showOwnList && compact && drawerOpen ? (
          <button type="button" className="task-drawer-backdrop" aria-label="關閉任務列表" onClick={() => setDrawerOpen(false)} />
        ) : null}
        <div className="task-main min-h-0 min-w-0">
          {session ? (
            <ChatView
              key={session.id}
              session={session}
              onBack={onClose}
              showBack={false}
              fullHeight={false}
              usePermModeDropdown
              allSessions={chatSessions}
              onOpenComposer={onOpenComposer}
            />
          ) : (
            <div className="flex h-full items-center justify-center px-4 text-center text-sm text-ra-t4">
              {loaded ? (showOwnList ? '跟總管說話，或選擇任務' : '跟總管說話，或從側欄選擇任務') : '載入任務…'}
            </div>
          )}
        </div>
        <div className={'task-members-pane' + (membersOpen || isWideTask ? ' is-open' : '')}>
          {compact ? (
            <div className="flex items-center justify-end px-2 pt-1">
              <button type="button" onClick={() => setMembersOpen(false)} aria-label="關閉成員"
                className="task-icon-btn flex h-11 w-11 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised">✕</button>
            </div>
          ) : null}
          <TaskMembers agents={viewingManager ? [] : (task && task.agents)} />
        </div>
        {compact && membersOpen ? (
          <button type="button" className="task-members-backdrop" aria-label="關閉成員" onClick={() => setMembersOpen(false)} />
        ) : null}
      </div>
      {formOpen && room ? (
        <TaskFormModal roomId={room.id} defaults={room.task_defaults} parent={formParent} onClose={() => { setFormOpen(false); setFormParent(null); }}
          onCreated={(created) => { setFormOpen(false); setFormParent(null); if (created && created.id) openTask(room.id, created.id); }} />
      ) : null}
    </section>
  );
}
