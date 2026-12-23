/** 新增任務：標題、目標、agent、模型、思考強度、權限、資料夾。原生 dialog + .ra-dialog。 */

function TaskFormModal({ roomId, defaults, parent, onClose, onCreated }) {
  const dialogRef = useRef(null);
  const [form, setForm] = useState(() => parent ? taskFormInitFromParent(parent, defaults) : taskFormInit(defaults));
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);
  const titleId = React.useId();

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    dialog.showModal();
    dialog.focus({ preventScroll: true });
  }, []);

  const patch = (partial) => setForm((prev) => ({ ...prev, ...partial }));

  const submit = async (e) => {
    e.preventDefault();
    const bad = taskFormError(form);
    if (bad) { setError(bad); return; }
    setSaving(true); setError('');
    try {
      const created = await createRoomTask(roomId, form);
      onCreated(created);
      dialogRef.current?.close();
    } catch (err) {
      setError(err.message || '建立任務失敗');
      setSaving(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      tabIndex={-1}
      className="ra-dialog ra-dialog-room overflow-hidden rounded-2xl border border-ra-line bg-ra-bg shadow-2xl shadow-black/50 focus:outline-none"
      aria-labelledby={titleId}
      onClose={onClose}
      onClick={(e) => {
        if (e.target !== e.currentTarget) return;
        const r = e.currentTarget.getBoundingClientRect();
        if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) e.currentTarget.close();
      }}
    >
      <form onSubmit={submit} className="flex min-h-0 flex-1 flex-col">
        <header className="flex shrink-0 items-center gap-2 border-b border-ra-line-soft px-4 py-3">
          <h2 id={titleId} className="min-w-0 flex-1 truncate text-sm font-semibold text-ra-t1">{parent ? '接續這個任務' : '新增任務'}</h2>
          <button type="button" aria-label="關閉" onClick={() => dialogRef.current?.close()}
            className="task-icon-btn flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised">
            <svg viewBox="0 0 24 24" className="h-5 w-5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6" /></svg>
          </button>
        </header>
        <div className="min-h-0 flex-1 overflow-y-auto app-scroll px-4 py-3">
          {parent ? (
            <p className="mb-3 text-xs text-ra-t3">接續自「{parent.title}」。會開新會話，帶入結論和設定，不複製對話。</p>
          ) : null}
          <label htmlFor="task-form-title" className="block text-xs font-semibold text-ra-t3">標題</label>
          <input id="task-form-title" value={form.title} maxLength={TASK_TITLE_MAX} autoComplete="off" autoFocus
            onChange={(e) => patch({ title: e.target.value })}
            className="mt-1 min-h-11 w-full rounded-lg border border-ra-line bg-ra-card px-3 py-2 text-sm text-ra-t1 focus:border-violet-500 focus:outline-none" />
          <label htmlFor="task-form-goal" className="mt-3 block text-xs font-semibold text-ra-t3">目標</label>
          <textarea id="task-form-goal" value={form.goal} rows={3} maxLength={TASK_GOAL_MAX}
            onChange={(e) => patch({ goal: e.target.value })}
            className="mt-1 w-full rounded-lg border border-ra-line bg-ra-card px-3 py-2 text-sm text-ra-t1 focus:border-violet-500 focus:outline-none" />
          <label htmlFor="task-form-agent" className="mt-3 block text-xs font-semibold text-ra-t3">agent</label>
          <select id="task-form-agent" value={form.agent_type}
            onChange={(e) => {
              const agent_type = e.target.value;
              patch({
                agent_type, model: '', effort: '',
                permission_mode: normalizePermMode(agent_type, form.permission_mode),
              });
            }}
            className="mt-1 min-h-11 w-full rounded-lg border border-ra-line bg-ra-card px-3 py-2 text-sm text-ra-t1">
            {NEW_SESSION_AGENT_OPTIONS.map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
          </select>
          <div className="mt-3">
            <label htmlFor="task-form-model" className="block text-xs font-semibold text-ra-t3">模型</label>
            <ModelSelect agentType={form.agent_type} value={form.model} onChange={(model) => patch({ model })} id="task-form-model" />
          </div>
          {form.agent_type !== 'cursor' ? (
            <div className="mt-3">
              <label htmlFor="task-form-effort" className="block text-xs font-semibold text-ra-t3">思考強度</label>
              <EffortSelect value={form.effort} onChange={(effort) => patch({ effort })} id="task-form-effort" />
            </div>
          ) : null}
          <div className="mt-3">
            <label htmlFor="task-form-perm" className="block text-xs font-semibold text-ra-t3">權限</label>
            <PermModeSelect agentType={form.agent_type} value={form.permission_mode} onChange={(permission_mode) => patch({ permission_mode })}
              disabled={['codex', 'kiro'].includes(form.agent_type)} id="task-form-perm" />
          </div>
          <div className="mt-3">
            <div className="text-xs font-semibold text-ra-t3">資料夾</div>
            <WorkDirPicker value={form.work_dir} onChange={(work_dir) => {
              const next = { work_dir };
              if (parent) {
                const sameDir = String(work_dir || '').trim() === String(form.parent_work_dir || '').trim();
                next.branch = sameDir ? (form.parent_branch || '') : '';
              }
              patch(next);
            }} />
          </div>
        </div>
        <footer className="shrink-0 border-t border-ra-line-soft px-4 py-3">
          {error ? <div role="alert" className="mb-2 text-xs text-red-300">{error}</div> : null}
          <div className="flex justify-end gap-2">
            <button type="button" onClick={() => dialogRef.current?.close()}
              className="ra-btn">取消</button>
            <button type="submit" disabled={saving} className="ra-btn ra-btn-primary">
              {saving ? '建立中…' : '建立'}
            </button>
          </div>
        </footer>
      </form>
    </dialog>
  );
}
