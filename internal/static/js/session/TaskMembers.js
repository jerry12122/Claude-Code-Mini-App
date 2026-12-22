/** 任務成員欄：目前與已離開的 agent。寬螢幕固定在右側；窄螢幕由呼叫端決定是否顯示。 */

function TaskMembers({ agents, onOpenSession }) {
  const list = Array.isArray(agents) ? agents : [];
  const current = list.filter((agent) => !agent.left_at);
  const left = list.filter((agent) => !!agent.left_at);

  const renderAgent = (agent, gone) => {
    const label = taskAgentLabel(agent.agent_type);
    const model = agent.model || '預設模型';
    const title = `${label}，${model}${gone ? '，已離開' : '，目前成員'}`;
    return (
      <li key={(agent.session_id || '') + ':' + (agent.joined_at || '')}>
        <button type="button" onClick={() => agent.session_id && onOpenSession && onOpenSession(agent.session_id)}
          title={title} aria-label={title}
          className="task-member-btn flex min-h-11 w-full items-center gap-2 rounded-lg border border-ra-line-soft bg-ra-card px-2.5 py-2 text-left hover:bg-ra-raised">
          <span className={`inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md ${getAgentBadgeClass(agent.agent_type)}`} aria-hidden="true">
            <AgentBadgeIcon agentType={agent.agent_type} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-sm font-semibold text-ra-t1">{label}</span>
            <span className="block truncate text-xs text-ra-t3">{model}{gone ? ' · 已離開' : ''}</span>
          </span>
        </button>
      </li>
    );
  };

  return (
    <aside className="task-members flex h-full min-h-0 min-w-0 flex-col bg-ra-card" aria-label="任務成員">
      <div className="shrink-0 border-b border-ra-line-soft px-3 py-2">
        <h2 className="text-sm font-semibold text-ra-t1">成員</h2>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto app-scroll px-3 py-2">
        {current.length ? (
          <ul className="space-y-1.5">{current.map((agent) => renderAgent(agent, false))}</ul>
        ) : (
          <p className="px-1 py-3 text-xs text-ra-t4">目前沒有成員</p>
        )}
        {left.length ? (
          <>
            <h3 className="mt-3 px-1 text-xs font-semibold text-ra-t4">已離開</h3>
            <ul className="mt-1.5 space-y-1.5">{left.map((agent) => renderAgent(agent, true))}</ul>
          </>
        ) : null}
      </div>
    </aside>
  );
}
