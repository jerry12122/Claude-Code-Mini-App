/** 任務空間右側欄：上面任務列表，下面整個主題的成員。窄螢幕由呼叫端決定是否滑出。 */

function TaskSidePane({ room, tasks, managerSession, activeTaskId, onOpenTask, compact, onClose, touch }) {
  if (!room) return null;
  return (
    <div className="task-side-pane flex h-full min-h-0 min-w-0 flex-col">
      {compact ? (
        <div className="flex items-center justify-between border-b border-ra-line-soft px-2 py-1">
          <span className="px-2 text-sm font-semibold text-ra-t1">任務與成員</span>
          <button type="button" onClick={onClose} aria-label="關閉任務與成員"
            className="task-icon-btn flex h-11 w-11 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised">✕</button>
        </div>
      ) : null}
      <div className="min-h-0 flex-1 overflow-y-auto app-scroll px-1 py-1">
        <TasksSection room={room} activeTaskId={activeTaskId} onOpenTask={onOpenTask} touch={touch} />
        <button type="button"
          onClick={() => window.dispatchEvent(new CustomEvent('miniapp:open-settings', { detail: { section: 'general', focus: 'task-limits' } }))}
          className="task-list-item mt-1 flex min-h-11 w-full items-center rounded-lg px-2.5 text-left text-[12px] text-ra-t3 hover:bg-ra-raised">
          同時執行上限
        </button>
      </div>
      <div className="flex min-h-0 max-h-[46%] shrink-0 flex-col overflow-hidden border-t border-ra-line-soft">
        <TaskMembers collapsible={compact} managerSession={managerSession} tasks={tasks} onOpenTask={(taskId) => onOpenTask(room.id, taskId)} />
      </div>
    </div>
  );
}
