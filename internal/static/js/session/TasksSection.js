/** 主題空間的主題列表。「需要你」排最上面，已回報與已結束的各收成一組，標題最多兩行。
 *  已回報的列直接顯示「完成」；其餘操作在 ⋯ 選單（手機可長按）。 */

function TaskDeleteDialog({ task, tasks, onClose, onDeleted }) {
  const confirmDelete = async () => {
    deleteRoomTaskWithUndo(task);
    onDeleted(task);
    return '';
  };
  return (
    <ConfirmDialog
      title={`刪除主題「${task.title}」？`}
      description={taskDeleteDescription(task, tasks)}
      confirmLabel="確認刪除"
      busyLabel="刪除中…"
      onConfirm={confirmDelete}
      onClose={onClose}
    />
  );
}

const REPORTED_OPEN_MAX = 3;

function TasksSection({ room, activeTaskId, onOpenTask, touch }) {
  const { tasks, error, loaded, reload } = useRoomTasks(room.id);
  const [doneOpen, setDoneOpen] = useState(false);
  const [reportedOpen, setReportedOpen] = useState(null);
  const [formOpen, setFormOpen] = useState(false);
  const [formParent, setFormParent] = useState(null);
  const [menu, setMenu] = useState(null);
  const [deleting, setDeleting] = useState(null);
  const [busyId, setBusyId] = useState('');
  const { open, reported, done } = splitTasksForList(tasks);
  // 沒按過就看數量：少的直接攤開，多的收起來才看得到還在跑的。
  const showReported = reportedOpen === null ? reported.length <= REPORTED_OPEN_MAX : reportedOpen;
  const summary = taskListSummary(tasks);
  const closeMenu = useCallback(() => setMenu(null), []);
  const menuTask = menu ? tasks.find((item) => item.id === menu.taskId) : null;

  const openTask = (taskId) => {
    rememberOpenTask(room.id, taskId);
    onOpenTask(room.id, taskId);
  };

  const notifyChanged = (taskId) => {
    window.dispatchEvent(new CustomEvent(TASKS_CHANGED_EVENT, { detail: { room_id: room.id, task_id: taskId } }));
  };

  const runAction = async (task, action) => {
    if (!task || busyId) return;
    setBusyId(task.id);
    try {
      const updated = await postTaskAction(task, action);
      notifyChanged(task.id);
      if (action === 'done' && task.state === 'result') offerTaskReopen([updated], '已收起 1 個主題，對話還在');
    } catch (err) {
      if (!(await handleTaskConflict(err, reload))) {
        showToast((err && err.message) || '更新主題失敗', { error: true });
      }
    } finally {
      setBusyId('');
    }
  };

  // 逐一送出：中途有主題又開始跑或被改過，只略過那一個。
  const finishAll = async () => {
    if (busyId) return;
    setBusyId('all');
    const finished = [];
    for (const task of reported) {
      try { finished.push(await postTaskAction(task, 'done')); } catch (_) {}
    }
    setBusyId('');
    notifyChanged();
    const missed = reported.length - finished.length;
    if (finished.length) offerTaskReopen(finished, `已收起 ${finished.length} 個主題，對話都還在`);
    if (missed) showToast(`${missed} 個主題沒收成，請再試一次`, { error: true, duration: 5000 });
  };

  const bindLongPress = useLongPress((payload) => setMenu(payload));

  const menuItems = menuTask ? taskMenuActions(menuTask).map((action) => {
    if (action === 'done') return { label: '完成', onSelect: () => runAction(menuTask, 'done') };
    if (action === 'cancel') return { label: '停止', danger: true, onSelect: () => runAction(menuTask, 'cancel') };
    if (action === 'reopen') return { label: '重新打開', onSelect: () => runAction(menuTask, 'reopen') };
    if (action === 'continue') return { label: '另開相關主題', onSelect: () => { setFormParent(menuTask); setFormOpen(true); } };
    return { label: '刪除', danger: true, onSelect: () => setDeleting(menuTask) };
  }) : [];

  const renderTask = (task) => {
    const active = task.id === activeTaskId;
    const stateLabel = taskStateLabel(task.state);
    const press = bindLongPress({ taskId: task.id });
    return (
      <li key={task.id}>
        <div className={'flex min-w-0 items-center rounded-lg ' + (active ? 'bg-ra-active' : '')}>
          <button type="button" onClick={() => openTask(task.id)} aria-current={active ? 'true' : undefined}
            title={`${task.title}（${stateLabel}）`}
            {...press}
            className={'task-list-item flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg px-2.5 py-2 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400 ' +
              (active ? 'text-ra-t1' : 'text-ra-t3 hover:bg-ra-raised')}>
            {task.state === 'needs_you' ? <span className="ra-status-ask" title="等你" aria-label="等你" /> : (
              <span className={'ra-status-dot ' + (task.state === 'running' ? 'running' : task.state === 'result' ? 'unread' : '')} aria-hidden="true" />
            )}
            <span className="min-w-0 flex-1">
              <span className="line-clamp-2 break-words text-[13.5px] font-medium leading-snug">{task.title}</span>
              <span className="block truncate text-[11px] text-ra-t4">{stateLabel}{task.state === 'queued' ? ' · 等前面的主題做完' : ''}</span>
            </span>
          </button>
          {task.state === 'result' ? (
            <button type="button" disabled={!!busyId} aria-label={`標記完成：${task.title}`} title="標記完成"
              onClick={(e) => { e.stopPropagation(); runAction(task, 'done'); }}
              className="task-icon-btn flex h-11 min-w-11 shrink-0 items-center justify-center rounded-md px-2 text-xs font-semibold text-emerald-400 hover:bg-emerald-500/10">✓ 完成</button>
          ) : null}
          <button type="button" data-context-surface aria-label={`更多操作：${task.title}`} aria-haspopup="menu"
            className="task-icon-btn task-list-menu flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-ra-t4 hover:bg-ra-raised hover:text-ra-t1"
            onClick={(e) => { e.stopPropagation(); setMenu(openContextPayload(e, { taskId: task.id }, touch)); }}>⋯</button>
        </div>
      </li>
    );
  };

  return (
    <div className="task-list mt-0.5" data-task-list={room.id}>
      <div className="flex items-center gap-1 px-1">
        <span className="min-w-0 flex-1 truncate text-[11px] font-semibold text-ra-t4">主題</span>
        <button type="button" onClick={() => { setFormParent(null); setFormOpen(true); }} aria-label={`新增主題：${room.name}`} title="新增主題"
          className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-[16px] font-semibold text-violet-400 hover:bg-violet-500/10">＋</button>
      </div>
      {summary ? <p className="px-2.5 pb-1 text-xs text-ra-t3">{summary}</p> : null}
      {error ? <div role="alert" className="px-2 pb-1 text-[11px] text-red-300">{error}</div> : null}
      {loaded && tasks.length === 0 && !error ? <div className="px-2 pb-2 text-[11px] text-ra-t5">尚無主題，點 ＋ 建立</div> : null}
      <ul className="space-y-0.5">{open.map(renderTask)}</ul>
      {reported.length ? (
        <div className="mt-1">
          <div className="flex items-center">
            <button type="button" onClick={() => setReportedOpen(!showReported)} aria-expanded={showReported}
              className="task-list-item flex min-h-11 min-w-0 flex-1 items-center gap-2 rounded-lg px-2.5 text-left text-[12px] font-semibold text-ra-t3 hover:bg-ra-raised">
              <span className="ra-chevron" aria-hidden="true">{showReported ? '▾' : '▸'}</span>
              待你確認 {reported.length}
            </button>
            {reported.length > 1 ? (
              <button type="button" disabled={!!busyId} onClick={finishAll} title="標為完成並收起，對話會保留"
                className="task-icon-btn flex h-11 shrink-0 items-center rounded-md px-2 text-xs font-semibold text-emerald-400 hover:bg-emerald-500/10">{busyId === 'all' ? '收起中…' : '✓ 全部完成'}</button>
            ) : null}
          </div>
          {showReported ? <ul className="space-y-0.5">{reported.map(renderTask)}</ul> : null}
        </div>
      ) : null}
      {done.length ? (
        <div className="mt-1">
          <button type="button" onClick={() => setDoneOpen((v) => !v)} aria-expanded={doneOpen}
            className="task-list-item flex min-h-11 w-full items-center gap-2 rounded-lg px-2.5 text-left text-[12px] text-ra-t4 hover:bg-ra-raised">
            <span className="ra-chevron" aria-hidden="true">{doneOpen ? '▾' : '▸'}</span>
            已結束 {done.length}
          </button>
          {doneOpen ? <ul className="space-y-0.5">{done.map(renderTask)}</ul> : null}
        </div>
      ) : null}
      <ContextMenu menu={menuTask ? menu : null} items={menuItems} onClose={closeMenu} label="主題操作" />
      {formOpen ? (
        <TaskFormModal roomId={room.id} defaults={room.task_defaults} parent={formParent} onClose={() => { setFormOpen(false); setFormParent(null); }}
          onCreated={(task) => { setFormOpen(false); setFormParent(null); if (task && task.id) openTask(task.id); }} />
      ) : null}
      {deleting ? (
        <TaskDeleteDialog task={deleting} tasks={tasks} onClose={() => setDeleting(null)}
          onDeleted={(task) => {
            setDeleting(null);
            if (task.id === activeTaskId) openTask(TASK_MANAGER_VIEW);
          }} />
      ) : null}
    </div>
  );
}
