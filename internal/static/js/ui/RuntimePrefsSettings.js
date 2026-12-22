// 設定 → 通知（part="notify"）：Telegram 任務通知、網頁登入時通知誰。
// 設定 → 登入與鎖定（part="login"）：登入有效期。兩頁讀寫同一個 /settings/runtime。
// 這些原本只在 config.yaml；設定頁存過以後以設定頁為準，改了立即生效。

const NOTIFY_ERROR_LEN_OPTIONS = [200, 800, 2000];
const NOTIFY_PROMPT_LEN_OPTIONS = [60, 120, 300];

function ttlLabel(hours) {
  if (hours % 24 === 0) return `${hours / 24} 天`;
  return `${hours} 小時`;
}

/** 下拉選項：固定選項加上目前值（config 可能是別的數字）。 */
function withCurrent(options, current) {
  return options.includes(current) ? options : [...options, current].sort((a, b) => a - b);
}

function RuntimePrefsSettings({ part = 'notify' } = {}) {
  const [data, setData] = useState(null);
  const [error, setError] = useState('');
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let alive = true;
    apiFetch('/settings/runtime').then(async (res) => {
      if (!res.ok) throw new Error('讀不到通知設定');
      const json = await res.json();
      if (alive) setData(json);
    }).catch((err) => { if (alive) setError(err.message || '讀不到通知設定'); });
    return () => { alive = false; };
  }, []);

  if (!data) return error ? <p role="alert" className="text-sm text-red-400">{error}</p> : null;

  const save = async (patch) => {
    const previous = data;
    setSaving(true); setError('');
    setData({ ...data, ...patch, notify: patch.notify || data.notify });
    try {
      const res = await apiFetch('/settings/runtime', {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(patch),
      });
      const json = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(json.error || '沒有儲存，請稍後重試');
      setData(json);
    } catch (err) {
      setData(previous);
      setError(err.message || '沒有儲存');
    } finally { setSaving(false); }
  };
  const setNotify = (patch) => save({ notify: { ...data.notify, ...patch } });
  const n = data.notify;
  const off = !data.botConfigured;
  const sw = (id, key, name, hint) => (
    <SettingRow htmlFor={id} name={name} hint={hint} hintId={`${id}-hint`} disabled={off}
      control={<SettingSwitch id={id} describedBy={`${id}-hint`} checked={!!n[key]} disabled={off || saving}
        onChange={(e) => setNotify({ [key]: e.target.checked })} />} />
  );
  const select = (id, name, value, options, onChange, format = (v) => `${v} 字`, disabled = off) => (
    <SettingRow htmlFor={id} name={name} disabled={disabled} sub
      control={<select id={id} value={value} disabled={disabled || saving} onChange={(e) => onChange(Number(e.target.value))}
        className={`${settingsControlCls} min-w-0`}>
        {withCurrent(options, value).map((v) => <option key={v} value={v}>{format(v)}</option>)}
      </select>} />
  );

  const errorNote = error && <p role="alert" className="text-sm text-red-400">{error}</p>;
  if (part === 'login') return (
    <div className="ra-set-body">
      <SettingsGroup title="登入">
        <SettingRow htmlFor="session-ttl" name="登入有效期"
          hint="網頁、桌面版與 Telegram Mini App 多久沒用就要重新登入。套用到之後的登入；想更快鎖住畫面請用上面的鎖定。"
          control={<select id="session-ttl" value={data.sessionTtlHours} disabled={saving}
            onChange={(e) => save({ sessionTtlHours: Number(e.target.value) })} className={`${settingsControlCls} min-w-0`}>
            {withCurrent(data.sessionTtlChoices, data.sessionTtlHours).map((h) => <option key={h} value={h}>{ttlLabel(h)}</option>)}
          </select>} />
      </SettingsGroup>
      {errorNote}
    </div>
  );

  return (
    <div className="ra-set-body">
      <SettingsGroup title="Telegram 通知">
        {off && <p role="status" className={settingsHintCls}>config.yaml 沒有設定 bot_token，所以不會發 Telegram 通知。</p>}
        {sw('notify-on-error', 'onError', '任務出錯時通知', 'agent 回合失敗時發通知，內容附錯誤訊息。')}
        {select('notify-error-len', '錯誤內容最多', n.errorPreviewLen, NOTIFY_ERROR_LEN_OPTIONS, (v) => setNotify({ errorPreviewLen: v }))}
        {sw('notify-on-cancel', 'onCancel', '任務被中斷時通知', '你或別人按了中斷時也發通知。')}
        {sw('notify-on-shell-error', 'onShellError', 'Shell 指令出錯時通知', '直連 Shell 的指令結束碼不是 0 時發通知。')}
        {sw('notify-include-prompt', 'includePrompt', '通知附上你的提示', '方便認出是哪一輪；不想讓提示出現在 Telegram 就關掉。')}
        {select('notify-prompt-len', '提示最多', n.promptPreviewLen, NOTIFY_PROMPT_LEN_OPTIONS, (v) => setNotify({ promptPreviewLen: v }), undefined, off || !n.includePrompt)}
        <SettingRow htmlFor="notify-default-tg" name="網頁登入時通知誰"
          hint="用網頁或桌面版登入時，通知發給這位白名單使用者。只有一人時自動選他。下次登入起生效。"
          control={<select id="notify-default-tg" value={data.defaultNotifyTgId} disabled={saving || data.users.length === 0}
            onChange={(e) => save({ defaultNotifyTgId: Number(e.target.value) })} className={`${settingsControlCls} min-w-0`}>
            <option value={0}>{data.users.length === 1 ? `自動（${data.users[0]}）` : '自動'}</option>
            {data.users.map((id) => <option key={id} value={id}>{id}</option>)}
          </select>} />
      </SettingsGroup>
      {errorNote}
    </div>
  );
}
