/** 任務成員欄：整個主題的總管與任務 agent。已離開預設收合。寬螢幕在右側任務列表下方。 */

function TaskMembers({ managerSession, tasks, onOpenTask, collapsible }) {
  const { current, left } = collectRoomMembers(managerSession, tasks);
  const [leftOpen, setLeftOpen] = useState(false);
  const [open, setOpen] = useState(false);
  const expanded = !collapsible || open;

  const renderMember = (member, gone) => {
    const label = taskAgentLabel(member.agent_type);
    const model = member.model || '預設模型';
    const state = member.kind === 'manager'
      ? (typeof sessionStatusLabel === 'function' ? sessionStatusLabel({ status: member.status }) : member.status)
      : taskStateLabel(member.task_state || member.status);
    const title = `${label}，${model}${member.kind === 'task' ? '，' + member.task_title : '，總管'}${gone ? '，已離開' : ''}${state ? '，' + state : ''}`;
    const body = (
      <>
        <span className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full ${getAgentBadgeClass(member.agent_type)}`} aria-hidden="true">
          <AgentBadgeIcon agentType={member.agent_type} />
        </span>
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-semibold text-ra-t1">{member.kind === 'manager' ? '總管' : label}</span>
          <span className="block truncate text-xs text-ra-t3">
            {model}
            {member.kind === 'task' ? ' · ' + member.task_title : ''}
            {state ? ' · ' + state : ''}
            {gone ? ' · 已離開' : ''}
          </span>
        </span>
      </>
    );
    const className = 'task-member-row flex min-h-11 w-full items-center gap-2 rounded-lg border border-ra-line-soft bg-ra-card px-2.5 py-2 text-left';
    if (!gone && member.kind === 'task' && member.task_id && typeof onOpenTask === 'function') {
      return (
        <li key={(member.session_id || '') + ':' + (member.task_id || '') + ':' + (member.joined_at || '')}>
          <button type="button" title={title} aria-label={title} onClick={() => onOpenTask(member.task_id)}
            className={className + ' hover:bg-ra-raised'}>
            {body}
          </button>
        </li>
      );
    }
    return (
      <li key={(member.session_id || '') + ':' + (member.task_id || '') + ':' + (member.joined_at || '')}>
        <div title={title} aria-label={title} className={className}>{body}</div>
      </li>
    );
  };

  return (
    <aside className="task-members flex min-h-0 min-w-0 flex-col bg-ra-card" aria-label="任務成員">
      {collapsible ? (
        <button type="button" onClick={() => setOpen((v) => !v)} aria-expanded={open}
          className="task-list-item flex min-h-11 w-full shrink-0 items-center gap-2 px-3 text-left hover:bg-ra-raised">
          <span className="text-sm font-semibold text-ra-t1">成員 {current.length}</span>
          <span className="flex min-w-0 flex-1 items-center justify-end -space-x-1.5 overflow-hidden" aria-hidden="true">
            {current.slice(0, 5).map((member, i) => (
              <span key={i} className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-full ring-2 ring-ra-card ${getAgentBadgeClass(member.agent_type)}`}>
                <AgentBadgeIcon agentType={member.agent_type} />
              </span>
            ))}
          </span>
          <span className="ra-chevron text-ra-t4" aria-hidden="true">{open ? '▾' : '▸'}</span>
        </button>
      ) : (
        <div className="shrink-0 border-b border-ra-line-soft px-3 py-2">
          <h2 className="text-sm font-semibold text-ra-t1">成員</h2>
        </div>
      )}
      <div hidden={!expanded} className="min-h-0 flex-1 overflow-y-auto app-scroll px-3 py-2">
        {current.length ? (
          <ul className="space-y-1.5">{current.map((member) => renderMember(member, false))}</ul>
        ) : (
          <p className="px-1 py-3 text-xs text-ra-t4">目前沒有成員</p>
        )}
        {left.length ? (
          <div className="mt-3">
            <button type="button" onClick={() => setLeftOpen((v) => !v)} aria-expanded={leftOpen}
              className="task-list-item flex min-h-11 w-full items-center gap-2 rounded-lg px-1 text-left text-xs font-semibold text-ra-t4 hover:bg-ra-raised">
              <span className="ra-chevron" aria-hidden="true">{leftOpen ? '▾' : '▸'}</span>
              已離開 {left.length}
            </button>
            {leftOpen ? <ul className="mt-1.5 space-y-1.5">{left.map((member) => renderMember(member, true))}</ul> : null}
          </div>
        ) : null}
      </div>
    </aside>
  );
}
