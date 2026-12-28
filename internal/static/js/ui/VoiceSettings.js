// 設定 → 外掛 → 語音輸入：選辨識服務、填各服務的欄位、試錄。規格見 docs/spec/plugins.md。

/** 模型選單；拿不到清單時改成手動輸入（Antigravity 除外，只保留目前的值）。 */
function VoiceModelField({ provider, value, onChange, inputProps }) {
  const [models, setModels] = useState(null); // null＝載入中或拿不到
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    let cancelled = false;
    setModels(null); setFailed(false);
    const load = async () => {
      const res = await apiFetch(provider === 'openrouter' ? '/settings/voice/models' : '/model-options/antigravity');
      if (!res.ok) throw new Error();
      const body = await res.json();
      return provider === 'openrouter'
        ? body.models.map((m) => ({ id: m.id, label: m.name || m.id }))
        : body.filter((m) => m.model_id.startsWith('gemini-')).map((m) => ({ id: m.model_id, label: m.label || m.model_id }));
    };
    load().then((list) => { if (!cancelled) setModels(list); }, () => { if (!cancelled) setFailed(true); });
    return () => { cancelled = true; };
  }, [provider]);
  const list = models || [];
  const manual = failed && provider === 'openrouter';
  return (
    <SettingRow stack htmlFor={inputProps.id} name="模型" hintId={`${inputProps.id}-hint`}
      hint={manual ? '拿不到 OpenRouter 的模型清單，可以直接輸入模型代號。' : failed ? '拿不到模型清單，先沿用目前的模型。' : null}
      control={manual
        ? <input {...inputProps} type="text" value={value} onChange={(e) => onChange(e.target.value)} />
        : <select {...inputProps} value={value} onChange={(e) => onChange(e.target.value)}>
            {!list.some((m) => m.id === value) && <option value={value}>{value}</option>}
            {list.map((m) => <option key={m.id} value={m.id}>{m.label}</option>)}
          </select>} />
  );
}

/** 用已儲存的設定錄一小段，看文字與等待時間；不碰任何會話的草稿。 */
function VoiceTest({ settings, dirty }) {
  const [result, setResult] = useState(null);
  const [rec] = useState(() => createVoiceRecorder((text, ms) => setResult({ text, ms })));
  const voice = useVoiceRecorder(rec);
  useEffect(() => rec.cancel, [rec]);
  const block = voiceTestBlock({ settings, dirty, secure: window.isSecureContext, recordable: voiceRecordable() });
  return (
    <SettingsGroup title="試錄">
      <SettingRow name="錄一小段看看結果" hintId="voice-test-hint" hint={block || '使用已儲存的設定，不會影響任何會話的草稿。'}
        control={<button type="button" className={settingsBtnCls} aria-describedby="voice-test-hint"
          disabled={!!block || voiceActive(voice.state)} onClick={() => { setResult(null); voice.start(); }}>開始試錄</button>} />
      {voiceActive(voice.state) && <div className="rounded-3xl border border-ra-line bg-ra-card p-2"><VoiceBar voice={voice} /></div>}
      <VoiceStatus voice={voice} />
      {result && (
        <div className="ra-acct" role="status">
          <p className="select-text whitespace-pre-wrap text-[15px] leading-6 text-ra-t1 [overflow-wrap:anywhere]">{result.text}</p>
          <p className="ra-acct-meta">等待 {(result.ms / 1000).toFixed(1)} 秒</p>
        </div>
      )}
    </SettingsGroup>
  );
}

function VoiceSettings({ settings, onBack }) {
  const [draft, setDraft] = useState(() => voiceDraft(settings));
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [error, setError] = useState(null); // { message, field }
  const headingRef = useRef(null);
  useEffect(() => { headingRef.current?.focus(); }, []);
  useEffect(() => { if (error?.field) document.getElementById(`voice-${error.field.replace('.', '-')}`)?.focus(); }, [error]);

  const id = draft.provider;
  const provider = voiceProvider(id);
  const dirty = voiceDirty(settings, draft);
  const secure = window.isSecureContext;
  const edit = (patch) => { setDraft((d) => ({ ...d, ...patch })); setSaved(false); setError(null); };
  const editProvider = (patch) => edit({ [id]: { ...draft[id], ...patch } });
  // 欄位共用的屬性；伺服器用「服務.欄位」指出哪一欄不合格。
  const props = (field, extra = '') => ({
    id: `voice-${field.replace('.', '-')}`, 'aria-describedby': `voice-${field.replace('.', '-')}-hint`,
    'aria-invalid': error?.field === field || undefined, className: `${settingsControlCls} w-full min-w-0 ${extra}`,
    autoCorrect: 'off', autoCapitalize: 'none', spellCheck: false,
  });

  const back = async () => {
    if (dirty && !(await askConfirm({ title: '放棄未儲存的變更？', description: '語音輸入的設定還沒儲存，返回後這次的修改會消失。', confirmLabel: '放棄變更', danger: true }))) return;
    onBack();
  };
  const save = async (event) => {
    event.preventDefault();
    if (saving) return;
    setSaving(true); setSaved(false); setError(null);
    try {
      setDraft(voiceDraft(await requestVoiceSettings(voicePatch(draft))));
      setSaved(true);
    } catch (err) {
      // 不合格的欄位可能屬於沒顯示的服務，要說出是哪一個。
      const owner = VOICE_PROVIDERS.find((p) => p.id !== id && err.field?.startsWith(`${p.id}.`));
      setError({ message: owner ? `${owner.name}：${err.message}` : err.message, field: err.field });
    } finally { setSaving(false); }
  };
  const removeKey = async () => {
    if (!(await askConfirm({ title: `移除 ${provider.name} 的 API key？`, description: '移除後要重新輸入才能使用這個服務。', confirmLabel: '移除', danger: true }))) return;
    try { await requestVoiceSettings({ [id]: { clearKey: true } }); }
    catch (err) { setError({ message: err.message }); }
  };

  const keyField = (where) => (
    <SettingRow stack htmlFor={`voice-${id}-apiKey`} name="API key" hintId={`voice-${id}-apiKey-hint`}
      hint={!secure ? '這個網址不是 HTTPS，不能在這裡輸入 key。'
        : settings[id].keySet ? `已設定${settings[id].keyLast4 ? `，末 4 碼 ${settings[id].keyLast4}` : ''}。留空代表沿用。`
          : `還沒設定。到 ${where} 建立。`}
      control={<span className="flex min-w-0 items-stretch gap-2">
        <input {...props(`${id}.apiKey`)} type="password" autoComplete="off" disabled={!secure} value={draft[id].apiKey}
          onChange={(e) => editProvider({ apiKey: e.target.value })} />
        {settings[id].keySet && <button type="button" className={settingsBtnCls} onClick={removeKey}>移除</button>}
      </span>} />
  );
  const languageField = (
    <SettingRow stack htmlFor={`voice-${id}-language`} name="語言" hintId={`voice-${id}-language-hint`} hint="例如 zh 或 zh-TW，留空代表自動偵測。"
      control={<input {...props(`${id}.language`)} type="text" value={draft[id].language ?? ''} onChange={(e) => editProvider({ language: e.target.value })} />} />
  );

  return (
    <form className="ra-set-body" aria-labelledby="voice-settings-title" onSubmit={save}
      onKeyDown={(e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); }}>
      <button type="button" className={settingsBtnCls} onClick={back}><RaIcon name="back" className="h-4 w-4" />返回外掛</button>
      <div className="mt-4">
        <h4 id="voice-settings-title" ref={headingRef} tabIndex={-1} className="text-lg font-medium text-ra-t1 !outline-none">語音輸入</h4>
        <p className="ra-set-intro">在會話輸入框按麥克風說話，辨識出的文字會放進輸入框，由你看過再送出。</p>
        {!secure && <p className="mt-2 rounded-lg border border-amber-700/50 px-3 py-2 text-[13px] leading-5 text-ra-t2">這個網址不是 HTTPS，瀏覽器不開放麥克風，也不能在這裡輸入 API key。請改用 HTTPS 網址，或在主機上用桌面版或 localhost 開啟 MINIAPP。</p>}
      </div>

      <fieldset className="mt-5 min-w-0">
        <legend className="ra-set-group-title">辨識服務</legend>
        <div className="mt-2 flex flex-col gap-2">
          {VOICE_PROVIDERS.map((p) => (
            <label key={p.id} className={`flex cursor-pointer items-start gap-3 rounded-xl border p-3 ${p.id === id ? 'border-ra-accent-text bg-ra-card' : 'border-ra-line'}`}>
              <input type="radio" name="voice-provider" value={p.id} checked={p.id === id} className="mt-1 h-4 w-4 shrink-0"
                onChange={() => edit({ provider: p.id })} />
              <span className="min-w-0">
                <span className="ra-set-name">{p.name}<SettingBadge tone={p.tone}>{p.tag}</SettingBadge></span>
                <span className="ra-set-hint">{p.when}</span>
              </span>
            </label>
          ))}
        </div>
        <p id="voice-destination" role="status" className="mt-3 text-[13px] leading-5 text-ra-t3">{provider.privacy}</p>
      </fieldset>

      <SettingsGroup title={provider.name}>
        {id === 'antigravity' && !settings.antigravity.installed && (
          <div className="ra-acct">
            <p className="ra-set-name">伺服器上找不到 agy</p>
            <p className="ra-set-hint">先在伺服器安裝 Antigravity CLI，執行 agy 並登入，再回來重新開啟這一頁。</p>
          </div>
        )}
        {id === 'antigravity' && <p className="ra-set-intro">免費方案也能用，但有每週上限，官方沒有公布數字。</p>}
        {id === 'gemini'
          ? <SettingRow stack htmlFor="voice-gemini-model" name="模型" hintId="voice-gemini-model-hint" hint="預設的 gemini-transcribe-1 免費版每天可以辨識 300 次。"
              control={<input {...props('gemini.model')} type="text" value={draft.gemini.model} onChange={(e) => editProvider({ model: e.target.value })} />} />
          : <VoiceModelField key={id} provider={id} value={draft[id].model} inputProps={props(`${id}.model`)} onChange={(model) => editProvider({ model })} />}
        {id === 'gemini' && keyField('aistudio.google.com')}
        {id === 'openrouter' && keyField('openrouter.ai')}
        {id !== 'antigravity' && languageField}
        {id === 'openrouter' && (
          <SettingRow stack htmlFor="voice-openrouter-context" name="情境句" hintId="voice-openrouter-context-hint" hint="用平常說話的句子描述你在做什麼，幫助辨識。不是每個模型都有用，最多 1000 字。"
            control={<textarea {...props('openrouter.context', 'py-2 leading-6')} rows={4} value={draft.openrouter.context} onChange={(e) => editProvider({ context: e.target.value })} />} />
        )}
      </SettingsGroup>

      <SettingsGroup title="文字">
        <SettingRow stack htmlFor="voice-vocabulary" name="專有名詞" hintId="voice-vocabulary-hint" hint="容易聽錯的詞，一行一個，最多 200 個。會跟錄音一起送給辨識服務。"
          control={<textarea {...props('vocabulary', 'py-2 leading-6')} rows={6} value={draft.vocabulary} onChange={(e) => edit({ vocabulary: e.target.value })} />} />
        <SettingRow htmlFor="voice-taiwan" name="轉成台灣正體" hintId="voice-taiwan-hint" hint="只轉字形，不改用詞。說日文等其他使用漢字的語言時請關閉。"
          control={<SettingSwitch id="voice-taiwan" describedBy="voice-taiwan-hint" checked={draft.taiwan} onChange={(e) => edit({ taiwan: e.target.checked })} />} />
      </SettingsGroup>

      <div className="ra-set-actions">
        <button type="submit" className={settingsPrimaryCls} disabled={saving}>{saving ? '儲存中…' : '儲存'}</button>
        <span role="status" className="ra-set-saved">{saved && !dirty ? '已儲存' : ''}</span>
        {error && <span role="alert" className="text-[13px] leading-5 text-red-400">{error.message}</span>}
      </div>

      <div className="mt-8"><VoiceTest settings={settings} dirty={dirty} /></div>
    </form>
  );
}
