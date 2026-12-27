// 設定 → 外掛：列出伺服器 plugins/ 資料夾裡的外掛，逐一開關。格式見 docs/spec/plugins.md。
function PluginSettings() {
  const [data, setData] = useState(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [pending, setPending] = useState(null); // 儲存中的開關先顯示新狀態，不必等伺服器

  const request = async (path, options, fallback) => {
    setBusy(true); setError('');
    try {
      const res = await apiFetch(path, options);
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(body.error || fallback);
      setData(body);
    } catch (err) {
      setError(err.message || fallback);
    } finally { setBusy(false); setPending(null); }
  };
  const load = () => request('/settings/plugins', undefined, '讀不到外掛');
  useEffect(() => { load(); }, []);

  const toggle = (name, enabled) => {
    if (busy) return;
    setPending({ name, enabled });
    request(`/settings/plugins/${encodeURIComponent(name)}`, {
      method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled }),
    }, '外掛設定沒有儲存');
  };
  const copyDir = async () => {
    const ok = await copyText(data.dir);
    showToast(ok ? '已複製位置' : '複製失敗，請手動選取', { error: !ok });
  };

  if (!data) return <p role="status" className={settingsHintCls}>{error || '載入中…'}</p>;
  return (
    <div className="ra-set-body">
      {error && <p role="alert" className="text-[13px] leading-5 text-red-400">{error}</p>}
      <p className="ra-set-intro">你送出訊息後，外掛會在背景執行，結果顯示在輸入框上方。訊息會照常送出，外掛不能擋下或修改。</p>
      <SettingsGroup title="已放入的外掛">
        <p className="ra-set-intro">外掛擁有伺服器帳號的權限，也看得到你送出的每則訊息。只開啟你信任的外掛。</p>
        {data.plugins.length === 0 && (
          <div className="ra-acct">
            <p className="ra-set-name">還沒有外掛</p>
            <p className="ra-set-hint">把外掛資料夾放進下面的位置，再按「重新讀取」。</p>
          </div>
        )}
        {data.plugins.map((p) => {
          const id = `plugin-${p.name}`;
          return (
            <SettingRow key={p.name} htmlFor={id} name={p.name} hintId={`${id}-hint`}
              badge={p.runnable ? null : <SettingBadge>無法執行</SettingBadge>}
              hint={(p.description || p.unsupported.length > 0) && <>
                {p.description}
                {p.unsupported.length > 0 && <span className="block">不支援：{p.unsupported.join('、')}</span>}
              </>}
              control={<SettingSwitch id={id} describedBy={`${id}-hint`}
                checked={pending?.name === p.name ? pending.enabled : p.enabled}
                disabled={!p.runnable && !p.enabled} onChange={(e) => toggle(p.name, e.target.checked)} />} />
          );
        })}
      </SettingsGroup>
      <SettingsGroup title="外掛資料夾">
        <SettingRow stack name="位置" hint="每個外掛一個資料夾，格式與 Claude Code 的 plugin 相同。"
          control={<span className="flex min-w-0 items-stretch gap-2">
            <code className="ra-mono flex min-w-0 flex-1 select-text items-center rounded-lg border border-ra-line bg-ra-sunken px-3 py-2 text-[13px] leading-5 text-ra-t2">{data.dir}</code>
            <button type="button" className={settingsBtnCls} onClick={copyDir}>複製</button>
          </span>} />
        <SettingRow name="更新清單" hint="放入或移除外掛後按一下。改外掛的內容不用按，下一則訊息就會生效。"
          control={<button type="button" className={settingsBtnCls} disabled={busy} onClick={load}>重新讀取</button>} />
      </SettingsGroup>
    </div>
  );
}
