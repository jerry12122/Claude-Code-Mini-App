// 設定 → 排程：定時對既有會話送一段指令。時間由伺服器判定（用伺服器電腦的時區）。
const SCHEDULE_KINDS = [
  { value: 'daily', label: '每天' },
  { value: 'weekly', label: '每週指定幾天' },
  { value: 'interval', label: '每隔幾分鐘' },
  { value: 'once', label: '只跑一次' },
];
const SCHEDULE_WEEKDAYS = ['日', '一', '二', '三', '四', '五', '六'];
const SCHEDULE_BLANK = { session_id: '', prompt: '', kind: 'daily', run_at: '', time_of_day: '09:00', weekdays: [1, 2, 3, 4, 5], interval_minutes: 60, fresh_context: false };

function scheduleRuleText(s) {
  if (s.kind === 'daily') return `每天 ${s.time_of_day}`;
  if (s.kind === 'weekly') return `每週${s.weekdays.map((d) => SCHEDULE_WEEKDAYS[d]).join('、')} ${s.time_of_day}`;
  if (s.kind === 'interval') return `每 ${s.interval_minutes} 分鐘`;
  return `單次 ${new Date(s.run_at).toLocaleString()}`;
}

/** 表單只送這個類型用得到的時間欄位；單次時間沒改就不重送，避免時區換算改到原值。 */
function schedulePayload(draft) {
  const { session_id, prompt, kind, fresh_context } = draft;
  const body = { session_id, prompt, kind, fresh_context };
  if (kind === 'daily' || kind === 'weekly') body.time_of_day = draft.time_of_day;
  if (kind === 'weekly') body.weekdays = draft.weekdays;
  if (kind === 'interval') body.interval_minutes = Number(draft.interval_minutes);
  if (kind === 'once') body.run_at = draft.run_at;
  return body;
}

async function scheduleRequest(path, method, body) {
  const res = await apiFetch(path, body ? { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : { method });
  if (!res.ok) {
    const data = await res.json().catch(() => ({}));
    throw new Error(data.error || '操作失敗');
  }
  return res.status === 204 ? null : res.json();
}

function ScheduleForm({ initial, sessions, busy, onCancel, onSubmit }) {
  const [draft, setDraft] = useState(initial);
  const set = (patch) => setDraft((d) => ({ ...d, ...patch }));
  const session = sessions.find((s) => s.id === draft.session_id);
  return (
    <form className="flex flex-col gap-3 p-3" aria-label="排程內容" onSubmit={(e) => { e.preventDefault(); onSubmit(draft); }}>
      <label className="flex flex-col gap-1 text-sm">會話
        <select className="ra-set-input w-full" required value={draft.session_id} onChange={(e) => set({ session_id: e.target.value })}>
          <option value="">請選擇</option>
          {sessions.map((s) => <option key={s.id} value={s.id}>{s.name || '未命名'}</option>)}
        </select>
      </label>
      {session && session.permission_mode === 'default'
        ? <p className={settingsHintCls}>這個會話是「預設」權限：遇到寫入或執行會停下來等你授權。</p> : null}
      <p className={settingsHintCls}>定期工作建議開專用會話，紀錄和上下文不會混在一起。</p>
      <label className="flex flex-col gap-1 text-sm">指令
        <textarea className="ra-set-input w-full" rows={3} required value={draft.prompt} onChange={(e) => set({ prompt: e.target.value })} />
      </label>
      <label className="flex flex-col gap-1 text-sm">重複
        <select className="ra-set-input w-full" value={draft.kind} onChange={(e) => set({ kind: e.target.value })}>
          {SCHEDULE_KINDS.map((k) => <option key={k.value} value={k.value}>{k.label}</option>)}
        </select>
      </label>
      {draft.kind === 'weekly' ? (
        <fieldset className="flex flex-wrap gap-3 text-sm">
          <legend className="sr-only">星期</legend>
          {SCHEDULE_WEEKDAYS.map((name, day) => (
            <label key={name} className="flex min-h-11 items-center gap-1">
              <input type="checkbox" checked={draft.weekdays.includes(day)}
                onChange={(e) => set({ weekdays: e.target.checked ? [...draft.weekdays, day].sort() : draft.weekdays.filter((d) => d !== day) })} />
              {name}
            </label>
          ))}
        </fieldset>
      ) : null}
      {draft.kind === 'daily' || draft.kind === 'weekly' ? (
        <label className="flex flex-col gap-1 text-sm">時間
          <input type="time" className="ra-set-input w-full" required value={draft.time_of_day} onChange={(e) => set({ time_of_day: e.target.value })} />
        </label>
      ) : null}
      {draft.kind === 'interval' ? (
        <label className="flex flex-col gap-1 text-sm">間隔分鐘（至少 15）
          <input type="number" min="15" className="ra-set-input w-full" required value={draft.interval_minutes} onChange={(e) => set({ interval_minutes: e.target.value })} />
        </label>
      ) : null}
      {draft.kind === 'once' ? (
        <label className="flex flex-col gap-1 text-sm">日期與時間
          <input type="datetime-local" className="ra-set-input w-full" required={!initial.id} value={draft.run_at} onChange={(e) => set({ run_at: e.target.value })} />
        </label>
      ) : null}
      <label className="flex min-h-11 items-center gap-2 text-sm">
        <input type="checkbox" checked={draft.fresh_context} onChange={(e) => set({ fresh_context: e.target.checked })} />
        每次重新開始（不帶先前對話的上下文，紀錄保留）
      </label>
      <div className="flex justify-end gap-2">
        <button type="button" className={settingsBtnCls} onClick={onCancel}>取消</button>
        <button type="submit" className="ra-btn ra-btn-primary" disabled={busy}>儲存</button>
      </div>
    </form>
  );
}

function ScheduleSettings() {
  const [list, setList] = useState(null);
  const [sessions, setSessions] = useState([]);
  const [editing, setEditing] = useState(null);
  const [confirmID, setConfirmID] = useState(0);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      const [schedules, all] = await Promise.all([scheduleRequest('/schedules', 'GET'), scheduleRequest('/sessions', 'GET')]);
      setList(schedules);
      setSessions((all || []).filter((s) => s.input_mode !== 'shell' && s.agent_type !== 'telegram' && s.codex_mode !== 'questions'));
    } catch (err) { setError(err.message); }
  }, []);
  useEffect(() => { load(); }, [load]);

  const run = async (action) => {
    setBusy(true); setError('');
    try {
      await action();
      await load();
      return true;
    } catch (err) {
      setError(err.message);
      return false;
    } finally { setBusy(false); }
  };
  const save = async (draft) => {
    const body = schedulePayload(draft);
    if (draft.id && draft.kind === 'once' && !draft.run_at) delete body.run_at;
    if (await run(() => scheduleRequest(draft.id ? `/schedules/${draft.id}` : '/schedules', draft.id ? 'PATCH' : 'POST', body))) setEditing(null);
  };
  const nameOf = (id) => sessions.find((s) => s.id === id)?.name || '（會話）';

  if (!list) return <p role="status" className={settingsHintCls}>{error || '載入中…'}</p>;

  return (
    <div className="ra-set-body">
      <SettingsGroup title="排程">
        <p className={`${settingsHintCls} p-3`}>伺服器或桌面版開著才會執行；沒開時錯過的，啟動後最多補跑一次。時間以伺服器電腦的時區為準。</p>
        {error ? <p role="alert" className="px-3 text-sm text-red-400">{error}</p> : null}
        {list.map((s) => (
          <div key={s.id} className="flex flex-col gap-2 border-t border-ra-line-soft p-3">
            <div className="flex items-center gap-2">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm text-ra-t1">{s.prompt}</p>
                <p className={settingsHintCls}>{nameOf(s.session_id)} · {scheduleRuleText(s)}{s.fresh_context ? ' · 每次重新開始' : ''}</p>
                <p className={settingsHintCls}>
                  {s.enabled && s.next_run_at ? `下次 ${new Date(s.next_run_at).toLocaleString()}` : '已停用'}
                  {s.last_result ? ` · 上次：${s.last_result}` : ''}
                </p>
              </div>
              <SettingSwitch id={`schedule-${s.id}`} checked={s.enabled} disabled={busy}
                onChange={(e) => run(() => scheduleRequest(`/schedules/${s.id}`, 'PATCH', { enabled: e.target.checked }))} />
              <label htmlFor={`schedule-${s.id}`} className="sr-only">啟用「{s.prompt}」</label>
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" className={settingsBtnCls} onClick={() => setEditing({ ...SCHEDULE_BLANK, ...s, run_at: '', time_of_day: s.time_of_day || '09:00', interval_minutes: s.interval_minutes || 60 })}>編輯</button>
              <button type="button" className={confirmID === s.id ? 'ra-btn ra-btn-danger' : settingsBtnCls} disabled={busy}
                onClick={() => (confirmID === s.id ? run(() => scheduleRequest(`/schedules/${s.id}`, 'DELETE')) : setConfirmID(s.id))}>
                {confirmID === s.id ? '確定刪除' : '刪除'}
              </button>
            </div>
          </div>
        ))}
        {editing
          ? <ScheduleForm key={editing.id || 'new'} initial={editing} sessions={sessions} busy={busy} onCancel={() => { setEditing(null); setError(''); }} onSubmit={save} />
          : (
            <div className="flex justify-end border-t border-ra-line-soft p-3">
              <button type="button" className={settingsBtnCls} onClick={() => setEditing({ ...SCHEDULE_BLANK })}>新增排程</button>
            </div>
          )}
      </SettingsGroup>
    </div>
  );
}
