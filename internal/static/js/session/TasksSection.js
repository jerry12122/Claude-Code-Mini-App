/** 任務模式空間底下的任務列表。「需要你」排最上面，完成的收起來，標題一行。 */

function TasksSection({ room, activeTaskId, onOpenTask, touch }) {
  const { tasks, error, loaded } = useRoomTasks(room.id);
  const [doneOpen, setDoneOpen] = useState(false);
  const [formOpen, setFormOpen] = useState(false);
  const { open, done } = splitTasksForList(tasks);

  const openTask = (taskId) => {
    rememberOpenTask(room.id, taskId);
    onOpenTask(room.id, taskId);
  };
  const managerActive = activeTaskId === TASK_MANAGER_VIEW;

  const renderTask = (task) => {
    const active = task.id === activeTaskId;
    const stateLabel = taskStateLabel(task.state);
    return (
      <li key={task.id}>
        <button type="button" onClick={() => openTask(task.id)} aria-current={active ? 'true' : undefined}
          title={`${task.title}（${stateLabel}）`}
          className={'task-list-item flex min-h-11 w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400 ' +
            (active ? 'bg-ra-active text-ra-t1' : 'text-ra-t3 hover:bg-ra-raised')}>
          {task.state === 'needs_you' ? <span className="ra-status-ask" title="等你" aria-label="等你" /> : (
            <span className={'ra-status-dot ' + (task.state === 'running' ? 'running' : task.state === 'result' ? 'unread' : '')} aria-hidden="true" />
          )}
          <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium leading-snug">{task.title}</span>
          <span className="shrink-0 text-[11px] text-ra-t4">{stateLabel}</span>
        </button>
      </li>
    );
  };

  return (
    <div className="task-list mt-0.5" data-task-list={room.id}>
      <div className="flex items-center gap-1 px-1">
        <span className="min-w-0 flex-1 truncate text-[11px] font-semibold text-ra-t4">任務</span>
        <button type="button" onClick={() => setFormOpen(true)} aria-label={`新增任務：${room.name}`} title="新增任務"
          className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-[16px] font-semibold text-violet-400 hover:bg-violet-500/10">＋</button>
      </div>
      <button type="button" onClick={() => openTask(TASK_MANAGER_VIEW)} aria-current={managerActive ? 'true' : undefined}
        className={'task-list-item mb-0.5 flex min-h-11 w-full items-center gap-2 rounded-lg px-2.5 py-2 text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400 ' +
          (managerActive ? 'bg-ra-active text-ra-t1' : 'text-ra-t3 hover:bg-ra-raised')}>
        <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium leading-snug">總管</span>
        <span className="shrink-0 text-[11px] text-ra-t4">派工</span>
      </button>
      {error ? <div role="alert" className="px-2 pb-1 text-[11px] text-red-300">{error}</div> : null}
      {loaded && tasks.length === 0 && !error ? <div className="px-2 pb-2 text-[11px] text-ra-t5">尚無任務，點 ＋ 建立</div> : null}
      <ul className="space-y-0.5">{open.map(renderTask)}</ul>
      {done.length ? (
        <div className="mt-1">
          <button type="button" onClick={() => setDoneOpen((v) => !v)} aria-expanded={doneOpen}
            className="task-list-item flex min-h-11 w-full items-center gap-2 rounded-lg px-2.5 text-left text-[12px] text-ra-t4 hover:bg-ra-raised">
            <span className="ra-chevron" aria-hidden="true">{doneOpen ? '▾' : '▸'}</span>
            完成 {done.length}
          </button>
          {doneOpen ? <ul className="space-y-0.5">{done.map(renderTask)}</ul> : null}
        </div>
      ) : null}
      {formOpen ? (
        <TaskFormModal roomId={room.id} defaults={room.task_defaults} onClose={() => setFormOpen(false)}
          onCreated={(task) => { setFormOpen(false); if (task && task.id) openTask(task.id); }} />
      ) : null}
    </div>
  );
}
