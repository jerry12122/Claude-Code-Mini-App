/** 任務模式空間：中間對話、右側任務與成員。
 *  左側欄只留主題一列。主區寬度小於 960px 時，任務與成員從下方滑出。
 *  對話連到任務的 session_id 或總管會話。寬窄依 .task-screen 自己的寬度，不看整個視窗。 */

function TaskView({ roomId, sessions, onClose, onOpenComposer, sidebarVisible, touch }) {
  const screenRef = useRef(null);
  const [room, setRoom] = useState(null);
  const [roomError, setRoomError] = useState('');
  const { tasks, loaded, reload: reloadTasks } = useRoomTasks(roomId);
  const [taskId, setTaskId] = useState(() => readOpenTask(roomId));
  const { task, error: taskError, reload } = useTaskDetail(taskId === TASK_MANAGER_VIEW ? '' : taskId, roomId);
  const [paneOpen, setPaneOpen] = useState(false);
  const [formOpen, setFormOpen] = useState(false);
  const [formParent, setFormParent] = useState(null);
  const [busy, setBusy] = useState('');
  const [actionError, setActionError] = useState('');
  const [isWideTask, setIsWideTask] = useState(false);
  const [menu, setMenu] = useState(null);
  const [deleting, setDeleting] = useState(null);
  const closeMenu = useCallback(() => setMenu(null), []);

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

  const roomGeneration = useRef(0);
  const loadRoom = useCallback(() => {
    const mine = ++roomGeneration.current;
    apiFetch(roomUrl(roomId)).then(async (res) => {
      if (mine !== roomGeneration.current) return;
      if (!res.ok) { setRoomError(await taskReadError(res, '載入空間失敗')); return; }
      const data = await res.json();
      if (mine !== roomGeneration.current) return;
      setRoom(data);
      setRoomError('');
    }).catch(() => { if (mine === roomGeneration.current) setRoomError('載入空間失敗'); });
  }, [roomId]);

  useEffect(() => {
    loadRoom();
    let debounce = null;
    const schedule = () => {
      clearTimeout(debounce);
      debounce = setTimeout(loadRoom, 150);
    };
    window.addEventListener(TASKS_CHANGED_EVENT, schedule);
    window.addEventListener('miniapp:sessions-changed', schedule);
    window.addEventListener(ROOMS_CHANGED_EVENT, schedule);
    return () => {
      ++roomGeneration.current;
      clearTimeout(debounce);
      window.removeEventListener(TASKS_CHANGED_EVENT, schedule);
      window.removeEventListener('miniapp:sessions-changed', schedule);
      window.removeEventListener(ROOMS_CHANGED_EVENT, schedule);
    };
  }, [loadRoom]);

  useEffect(() => {
    const onOpen = (event) => {
      const detail = event && event.detail;
      if (!detail || detail.roomId !== roomId || !detail.taskId) return;
      setTaskId(detail.taskId);
      setPaneOpen(false);
    };
    window.addEventListener(TASK_OPEN_EVENT, onOpen);
    return () => window.removeEventListener(TASK_OPEN_EVENT, onOpen);
  }, [roomId]);

  useEffect(() => {
    if (!loaded) return;
    const preferred = taskId || readOpenTask(roomId);
    // 剛建立的任務可能還沒出現在列表裡，先留在該 id，避免被預設總管蓋回去。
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
      if (await handleTaskConflict(err, async () => { await reload(); await reloadTasks(); })) return;
      setActionError(err.message || '更新任務失敗');
    } finally {
      setBusy('');
    }
  };

  const openTask = (id, nextTaskId) => {
    rememberOpenTask(id, nextTaskId);
    setTaskId(nextTaskId);
    setPaneOpen(false);
  };

  const goManager = () => openTask(roomId, TASK_MANAGER_VIEW);
  const goBack = () => {
    if (!viewingManager) { goManager(); return; }
    onClose();
  };

  const compact = !isWideTask;
  const parentTask = task && task.parent_id ? tasks.find((item) => item.id === task.parent_id) : null;
  const openCreateForm = () => { setFormParent(null); setFormOpen(true); };
  const openContinueForm = () => { if (!task) return; setFormParent(task); setFormOpen(true); };
  const roomName = (room && room.name) || '任務空間';
  const heading = viewingManager ? '總管' : (task ? task.title : roomName);
  const menuItems = task && !viewingManager ? taskMenuActions(task).map((action) => {
    if (action === 'done') return { label: '完成', onSelect: () => runAction('done') };
    if (action === 'cancel') return { label: '停止', danger: true, onSelect: () => runAction('cancel') };
    if (action === 'reopen') return { label: '重新打開', onSelect: () => runAction('reopen') };
    if (action === 'continue') return { label: '接續這個任務', onSelect: openContinueForm };
    return { label: '刪除', danger: true, onSelect: () => setDeleting(task) };
  }) : [];
  const openHeaderMenu = (event) => {
    event.stopPropagation();
    setMenu(openContextPayload(event, { taskId: task.id }, touch));
  };

  return (
    <section ref={screenRef} className={'task-screen h-app' + (sidebarVisible ? ' task-screen-sidebar' : '')}
      data-task-screen={roomId} aria-label={room ? room.name : '任務'}>
      <header className={'task-header flex min-w-0 shrink-0 border-b border-ra-line-soft bg-ra-card px-2 py-1.5 ' + (compact ? 'w-full flex-col flex-nowrap gap-1 overflow-hidden' : 'items-center gap-2')}>
        <div className="flex w-full min-w-0 items-center gap-1">
          <button type="button" onClick={goBack} aria-label={viewingManager ? '關閉任務空間' : '回到總管'} title={viewingManager ? '關閉任務空間' : '回到總管'}
            className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-ra-t3 hover:bg-ra-raised">
            <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M15 18l-6-6 6-6" /></svg>
          </button>
          {compact ? <div className="min-w-0 flex-1" /> : (
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-base font-bold text-ra-t1" title={viewingManager ? roomName : `${roomName} › ${heading}`}>
                {viewingManager ? (
                  roomName
                ) : (
                  <>
                    <button type="button" onClick={goManager} className="inline-flex h-11 min-w-11 max-w-[46%] items-center truncate align-bottom text-ra-t2 hover:text-ra-t1 hover:underline">{roomName}</button>
                    <span className="px-1 text-ra-t4">›</span>
                    <span>{heading}</span>
                  </>
                )}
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
              {task && !viewingManager ? (
                <button type="button" data-context-surface aria-label={`更多操作：${task.title}`} aria-haspopup="menu"
                  className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-ra-t3 hover:bg-ra-raised"
                  onClick={openHeaderMenu}>⋯</button>
              ) : null}
            </>
          )}
          {compact ? (
            <button type="button" onClick={() => setPaneOpen(true)} aria-label="開啟任務與成員" aria-expanded={paneOpen}
              className="task-icon-btn flex h-11 min-w-11 shrink-0 items-center justify-center rounded-lg px-2 text-sm font-semibold text-ra-t2 hover:bg-ra-raised">任務</button>
          ) : null}
          <button type="button" onClick={openCreateForm} aria-label="新增任務"
            className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-lg font-semibold text-violet-400 hover:bg-violet-500/10">＋</button>
        </div>
        {compact ? (
          <div className="flex w-full min-w-0 items-center gap-2 px-1">
            <div className="min-w-0 flex-1">
              <h1 className="truncate text-base font-bold text-ra-t1" title={viewingManager ? roomName : `${roomName} › ${heading}`}>
                {viewingManager ? (
                  roomName
                ) : (
                  <>
                    <button type="button" onClick={goManager} className="inline-flex h-11 min-w-11 max-w-[46%] items-center truncate align-bottom text-ra-t2 hover:text-ra-t1 hover:underline">{roomName}</button>
                    <span className="px-1 text-ra-t4">›</span>
                    <span>{heading}</span>
                  </>
                )}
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
            {task && !viewingManager ? (
              <button type="button" data-context-surface aria-label={`更多操作：${task.title}`} aria-haspopup="menu"
                className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-ra-t3 hover:bg-ra-raised"
                onClick={openHeaderMenu}>⋯</button>
            ) : null}
          </div>
        ) : null}
      </header>
      {roomError || taskError || actionError ? (
        <div role="alert" className="shrink-0 px-3 py-1 text-xs text-red-300">{roomError || taskError || actionError}</div>
      ) : null}
      <div className="task-workspace min-h-0 min-w-0 flex-1">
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
              {loaded ? '跟總管說話，或從右側選擇任務' : '載入任務…'}
            </div>
          )}
        </div>
        <div className={'task-members-pane task-side-pane-wrap' + (paneOpen || isWideTask ? ' is-open' : '')}>
          <TaskSidePane room={room} tasks={tasks} managerSession={managerSession} activeTaskId={taskId}
            onOpenTask={openTask} compact={compact} onClose={() => setPaneOpen(false)} touch={touch || compact} />
        </div>
        {compact && paneOpen ? (
          <button type="button" className="task-members-backdrop" aria-label="關閉任務與成員" onClick={() => setPaneOpen(false)} />
        ) : null}
      </div>
      {formOpen && room ? (
        <TaskFormModal roomId={room.id} defaults={room.task_defaults} parent={formParent} onClose={() => { setFormOpen(false); setFormParent(null); }}
          onCreated={(created) => { setFormOpen(false); setFormParent(null); if (created && created.id) openTask(room.id, created.id); }} />
      ) : null}
      <ContextMenu menu={menu && task && menu.taskId === task.id ? menu : null} items={menuItems} onClose={closeMenu} label="任務操作" />
      {deleting ? (
        <TaskDeleteDialog task={deleting} tasks={tasks} onClose={() => setDeleting(null)}
          onDeleted={(deleted) => {
            setDeleting(null);
            if (!viewingManager && taskId === deleted.id) goManager();
            window.dispatchEvent(new CustomEvent(TASKS_CHANGED_EVENT, { detail: { room_id: roomId, task_id: deleted.id } }));
            showToast('已刪除任務，資料夾裡的檔案未受影響');
          }} />
      ) : null}
    </section>
  );
}
