// 設定 → 鎖定：開關、閒置時間、切到背景時鎖不鎖。改設定一律要輸入目前的網頁密碼（伺服器也會驗）。
const APP_LOCK_HIDE_OPTIONS = [
  { value: 'telegram', label: '只有 Telegram Mini App 切到背景時鎖' },
  { value: 'all', label: '所有裝置切到背景時都鎖' },
  { value: 'never', label: '切到背景不鎖，只看閒置時間' },
];

function AppLockSettings() {
  const [loaded, setLoaded] = useState(null);
  const [draft, setDraft] = useState(null);
  const [password, setPassword] = useState('');
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    try {
      const res = await apiFetch('/settings/app-lock');
      if (!res.ok) throw await readAppLockError(res, '讀不到鎖定設定');
      const data = await res.json();
      setLoaded(data);
      setDraft({ enabled: !!data.enabled, idleMinutes: data.idleMinutes || 5, lockOnHide: data.lockOnHide || 'telegram' });
    } catch (err) {
      setError(err.message || '讀不到鎖定設定');
    }
  }, []);
  useEffect(() => { load(); }, [load]);

  if (!draft) return <p role="status" className={settingsHintCls}>{error || '載入中…'}</p>;

  const available = loaded?.available !== false;
  const changed = draft.enabled !== !!loaded.enabled || draft.idleMinutes !== loaded.idleMinutes || draft.lockOnHide !== loaded.lockOnHide;
  const set = (patch) => { setDraft({ ...draft, ...patch }); setMessage(''); setError(''); };

  const save = async (event) => {
    event.preventDefault();
    if (saving || !changed) return;
    if (!password) { setError('請輸入目前的網頁密碼'); return; }
    setSaving(true); setError(''); setMessage('');
    try {
      const res = await apiFetch('/settings/app-lock', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ...draft, password }),
      });
      if (!res.ok) throw await readAppLockError(res, '鎖定設定未儲存，請稍後重試');
      const data = await res.json();
      setLoaded({ ...loaded, ...data });
      setPassword('');
      setMessage('已儲存');
      notifyAppLockChanged();
    } catch (err) {
      setError(err.code === 'app_lock_wrong_password' ? `密碼錯誤，還可以再試 ${err.remaining} 次` : (err.message || '鎖定設定未儲存'));
    } finally { setSaving(false); }
  };

  const post = async (path, fallback) => {
    setError('');
    try {
      const res = await apiFetch(path, { method: 'POST' });
      if (!res.ok && res.status !== 423) throw await readAppLockError(res, fallback);
      notifyAppLockChanged();
    } catch (err) { setError(err.message || fallback); }
  };

  return (
    <form className="ra-set-body" onSubmit={save} aria-label="App 鎖定"
      onKeyDown={(e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); }}>
      <SettingsGroup title="鎖定">
        {!available && <p role="status" className={settingsHintCls}>{loaded.reason}</p>}
        <SettingRow htmlFor="app-lock-enabled" name="開啟鎖定" hintId="app-lock-enabled-hint" disabled={!available}
          hint="閒置一段時間或切到背景後鎖住，要輸入網頁密碼才能繼續用。鎖住時 agent 與佇列照常跑，只是看不到內容；Telegram Mini App 關掉超過 1 分鐘再開也要解鎖。"
          control={<SettingSwitch id="app-lock-enabled" describedBy="app-lock-enabled-hint" checked={draft.enabled} disabled={!available || saving}
            onChange={(e) => set({ enabled: e.target.checked })} />} />
        <SettingRow sub htmlFor="app-lock-idle" name="閒置多久後鎖" disabled={!draft.enabled}
          control={<select id="app-lock-idle" value={draft.idleMinutes} disabled={!draft.enabled || saving}
            onChange={(e) => set({ idleMinutes: Number(e.target.value) })} className={`${settingsControlCls} min-w-0`}>
            {[1, 5, 15, 30].map((n) => <option key={n} value={n}>{n} 分鐘</option>)}
          </select>} />
        <SettingRow sub htmlFor="app-lock-hide" name="切到背景時" disabled={!draft.enabled}
          hint="切走超過 30 秒回來才鎖。"
          control={<select id="app-lock-hide" value={draft.lockOnHide} disabled={!draft.enabled || saving}
            onChange={(e) => set({ lockOnHide: e.target.value })} className={`${settingsControlCls} min-w-0`}>
            {APP_LOCK_HIDE_OPTIONS.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
          </select>} />
        {changed && <SettingRow stack htmlFor="app-lock-password" name="目前的網頁密碼" hint="改鎖定設定要先確認是你本人。"
          control={<input id="app-lock-password" type="password" autoComplete="current-password" value={password}
            onChange={(e) => { setPassword(e.target.value); setError(''); }} className={`${settingsControlCls} w-full min-w-0`} />} />}
        <p role="status" aria-live="polite" className={error ? 'text-sm text-red-400' : settingsHintCls}>{error || message}</p>
        <div className="flex flex-wrap items-center gap-3">
          {changed && <button type="submit" disabled={saving} className={settingsPrimaryCls}>{saving ? '儲存中…' : '儲存鎖定設定'}</button>}
          {loaded.enabled && !changed && <button type="button" className={settingsGhostCls} onClick={() => post('/auth/lock', '無法上鎖')}>立即鎖定</button>}
          {loaded.enabled && !changed && <button type="button" className={settingsGhostCls} onClick={() => post('/auth/lock-all', '無法鎖定所有裝置')}>鎖定所有裝置</button>}
        </div>
      </SettingsGroup>
    </form>
  );
}
