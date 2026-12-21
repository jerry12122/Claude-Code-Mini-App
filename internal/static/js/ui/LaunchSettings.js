// 切換既有會話的「啟動設定」：帳號與工作目錄，下一回合生效（POST /sessions/:id/launch）。
// 有 CLI 對話時可以選帶著對話過去（複製紀錄）或重新開始附上最近的對話摘錄。

function launchSummary(session, profiles) {
  const list = agentProfilesFor(profiles, session.agent_type);
  const p = list.find((x) => x.name === session.agent_profile);
  const parts = [];
  if (list.length > 0 || p) parts.push(p ? agentProfileLabel(p) : '伺服器預設登入');
  const dir = workDirGroupShortLabel(session.work_dir);
  if (dir && dir !== '（未設定工作目錄）') parts.push(dir);
  return parts.join(' · ');
}

function LaunchSettingsDialog({ session, onClose }) {
  const dialogRef = useRef(null);
  const titleId = React.useId();
  const initialProfile = sessionProfileValue(session.agent_profile);
  const [profile, setProfile] = useState(initialProfile);
  const [workDir, setWorkDir] = useState(session.work_dir || '');
  const [carry, setCarry] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const hasConversation = !!session.agent_session_id;
  const supportsCopy = ['claude', 'codex'].includes(session.agent_type);

  useLayoutEffect(() => { dialogRef.current?.showModal(); }, []);

  const submit = async (e) => {
    e.preventDefault();
    if (busy) return;
    setBusy(true); setError('');
    try {
      const res = await apiFetch(`/sessions/${encodeURIComponent(session.id)}/launch`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        // 沒動帳號就送空字串（不變），避免手上的會話資料過時時把帳號改回去
        body: JSON.stringify({ agent_profile: profile === initialProfile ? '' : profile, work_dir: workDir.trim(), carry: hasConversation && supportsCopy && carry }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || '沒有切換成功，請稍後再試');
      if (data.changed) {
        notifySessionLaunchChanged(session.id, data.agent_profile, data.work_dir);
        showToast(data.fresh ? '已切換，對話紀錄沒帶過去，下一則會附上最近的對話摘錄' : '已切換，下一則訊息開始生效');
      }
      dialogRef.current?.close();
    } catch (err) {
      setError(err.message || '沒有切換成功，請稍後再試');
      setBusy(false);
    }
  };

  return (
    <dialog ref={dialogRef} tabIndex={-1} aria-labelledby={titleId} onClose={onClose}
      className="ra-dialog ra-dialog-confirm overflow-hidden rounded-2xl border border-ra-line bg-ra-bg shadow-2xl shadow-black/50 focus:outline-none">
      <form className="px-5 py-4 space-y-3" onSubmit={submit}>
        <h2 id={titleId} className="text-sm font-semibold text-ra-t1">切換啟動設定</h2>
        <p className="text-xs leading-relaxed text-ra-t3">從下一則訊息開始生效。執行中、等授權或等回答時不能切換。</p>
        <AgentProfilePicker agentType={session.agent_type} value={profile} onChange={setProfile} disabled={busy} />
        {/* WorkDirPicker 自己帶「工作目錄」標題，這裡不要再加一個 */}
        <WorkDirPicker value={workDir} onChange={setWorkDir} />
        {hasConversation && supportsCopy && (
          <fieldset className="space-y-1.5" disabled={busy}>
            <legend className="text-[10px] uppercase tracking-wide text-gray-500 mb-1">對話</legend>
            <label className="flex items-center gap-2 text-xs text-ra-t2">
              <input type="radio" name="launch-carry" checked={carry} onChange={() => setCarry(true)} />
              帶著對話過去（複製對話紀錄，agent 記得前面的內容）
            </label>
            <label className="flex items-center gap-2 text-xs text-ra-t2">
              <input type="radio" name="launch-carry" checked={!carry} onChange={() => setCarry(false)} />
              重新開始，附上最近的對話摘錄
            </label>
            {carry && <p className="text-xs text-ra-t4">換帳號時，對話內容會複製到另一個帳號的目錄，之後由那個帳號送給模型。</p>}
          </fieldset>
        )}
        {error ? <div role="alert" className="text-xs text-red-300">{error}</div> : null}
        <div className="flex justify-end gap-2">
          <button type="button" autoFocus onClick={() => dialogRef.current?.close()} className="ra-btn ra-btn-quiet">取消</button>
          <button type="submit" disabled={busy} className="ra-btn ra-btn-primary">{busy ? '切換中…' : '切換'}</button>
        </div>
      </form>
    </dialog>
  );
}

/** 標題列上的啟動設定按鈕：顯示「帳號 · 目錄」，點開切換視窗。 */
function LaunchSettingsButton({ session, busy = false, className = '' }) {
  const { profiles } = useAgentProfiles();
  const [open, setOpen] = useState(false);
  if (!session || session.agent_type === 'telegram') return null;
  const label = launchSummary(session, profiles) || '啟動設定';
  return (
    <>
      <button type="button" onClick={() => setOpen(true)} disabled={busy}
        title={busy ? '這一回合結束後才能切換帳號或工作目錄' : `切換啟動設定（${session.work_dir || '未設定工作目錄'}）`}
        aria-label={`切換啟動設定：${label}`}
        className={`inline-flex items-center gap-1.5 rounded-[9px] border px-3 py-1.5 text-xs font-semibold transition-colors border-ra-line bg-ra-card text-ra-t4 hover:text-ra-t2 disabled:opacity-40 ${className}`}>
        {label}
      </button>
      {open && <LaunchSettingsDialog session={session} onClose={() => setOpen(false)} />}
    </>
  );
}
