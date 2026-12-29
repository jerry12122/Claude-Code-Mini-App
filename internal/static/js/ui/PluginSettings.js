// 設定 → 外掛：內建的語音輸入，以及伺服器 plugins/ 資料夾裡的外掛，逐一開關。格式見 docs/spec/plugins.md。

/** 內建外掛的程式在 MINIAPP 裡，不靠外掛資料夾，資料夾讀不到時也能用。 */
function BuiltinPlugins({ voice, onOpen, focusOpen }) {
  const [pending, setPending] = useState(null); // 儲存中先顯示新狀態
  const [error, setError] = useState('');
  const openRef = useRef(null);
  const { settings } = voice;
  useEffect(() => { if (focusOpen) openRef.current?.focus(); }, []);
  const toggle = async (enabled) => {
    if (pending !== null) return;
    setPending(enabled); setError('');
    try { await requestVoiceSettings({ enabled }); }
    catch (err) { setError(err.message); }
    finally { setPending(null); }
  };
  const provider = settings && voiceProvider(settings.provider);
  const enabled = pending ?? settings?.enabled;
  return (
    <SettingsGroup title="內建外掛">
      {!settings && <p role="status" className={settingsHintCls}>{voice.error || '載入中…'}</p>}
      {!settings && voice.error && <button type="button" className={`${settingsBtnCls} mt-2`} onClick={voice.load}>重試</button>}
      {settings && <>
        <SettingRow htmlFor="plugin-builtin-voice" name="語音輸入" hintId="plugin-builtin-voice-hint"
          badge={enabled && !settings.ready ? <SettingBadge>還沒設定好</SettingBadge> : null}
          hint="在會話輸入框按麥克風說話，轉成文字後由你確認再送出。"
          control={<SettingSwitch id="plugin-builtin-voice" describedBy="plugin-builtin-voice-hint" checked={enabled} onChange={(e) => toggle(e.target.checked)} />} />
        <SettingRow sub hint={`辨識服務：${provider.name}，錄音會送到 ${provider.sentTo}。`}
          control={<button type="button" ref={openRef} className={settingsBtnCls} onClick={onOpen}>設定</button>} />
      </>}
      {error && <p role="alert" className="text-[13px] leading-5 text-red-400">{error}</p>}
    </SettingsGroup>
  );
}

function PluginSettings() {
  const voice = useVoiceSettings();
  const [page, setPage] = useState(''); // ''、'voice'、'back'（剛從語音設定回來，焦點還給「設定」）
  if (page === 'voice') return <VoiceSettings settings={voice.settings} onBack={() => setPage('back')} />;
  return (
    <div className="ra-set-body">
      <BuiltinPlugins voice={voice} onOpen={() => setPage('voice')} focusOpen={page === 'back'} />
      <FolderPlugins />
    </div>
  );
}

function FolderPlugins() {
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

  if (!data) {
    return (
      <SettingsGroup title="已放入的外掛"><p role="status" className={settingsHintCls}>{error || '載入中…'}</p></SettingsGroup>
    );
  }
  return (
    <>
      <SettingsGroup title="已放入的外掛">
        {error && <p role="alert" className="text-[13px] leading-5 text-red-400">{error}</p>}
        <p className="ra-set-intro">你送出訊息後，外掛會在背景執行，結果顯示在輸入框上方。訊息會照常送出，外掛不能擋下或修改。</p>
        <p className="ra-set-intro">外掛擁有伺服器帳號的權限，也看得到你送出的每則訊息。只開啟你信任的外掛。</p>
        {data.plugins.length === 0 && (
          <div className="ra-acct">
            <p className="ra-set-name">還沒有外掛</p>
            <p className="ra-set-hint">把外掛資料夾放進下面的位置，再按「重新讀取」。</p>
          </div>
        )}
        {data.plugins.map((p) => {
          const id = `plugin-${p.name}`;
          const themeOnly = p.themes > 0 && !p.runnable && !p.enabled; // 主題不執行程式，沒有開關
          return (
            <SettingRow key={p.name} htmlFor={themeOnly ? undefined : id} name={p.name} hintId={`${id}-hint`}
              badge={themeOnly ? <SettingBadge tone="neutral">主題</SettingBadge> : p.runnable ? null : <SettingBadge>無法執行</SettingBadge>}
              hint={(p.description || p.themes > 0 || p.unsupported.length > 0) && <>
                {p.description}
                {p.themes > 0 && <span className="block">到「外觀」的「風格」選用。</span>}
                {p.unsupported.length > 0 && <span className="block">不支援：{p.unsupported.join('、')}</span>}
              </>}
              control={themeOnly ? null : <SettingSwitch id={id} describedBy={`${id}-hint`}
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
    </>
  );
}
