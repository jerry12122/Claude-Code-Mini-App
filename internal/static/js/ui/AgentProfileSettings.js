// 設定 → Agent 帳號：Claude、Codex 各自可以有多個登入（各用一個設定目錄）。
// 環境變數的值伺服器不回傳；已設定的變數只顯示名稱，要改就整個重填。寫在 config.yaml 的帳號唯讀。
const AGENT_PROFILE_AGENT_LABEL = { claude: 'Claude', codex: 'Codex' };
const AGENT_PROFILE_LOGIN_TEXT = { yes: '已登入', no: '尚未登入', unknown: '登入狀態不明' };

function agentProfileLoginCommand(agentType, dir) {
  const win = /^[A-Za-z]:[\\/]/.test(dir || '');
  if (agentType === 'codex') {
    return win ? `$env:CODEX_HOME="${dir}"; codex login` : `CODEX_HOME="${dir}" codex login`;
  }
  return win ? `$env:CLAUDE_CONFIG_DIR="${dir}"; claude   # 進去後輸入 /login` : `CLAUDE_CONFIG_DIR="${dir}" claude   # 進去後輸入 /login`;
}

async function readAgentProfileError(res, fallback) {
  try {
    const data = await res.json();
    return new Error(data.error || fallback);
  } catch {
    return new Error(fallback);
  }
}

// 預設設定目錄的來源說明（default_source）。
const AGENT_DEFAULT_DIR_SOURCE_TEXT = {
  settings: '在這裡指定的位置',
  config: 'config.yaml 指定的位置',
  env: '自動找到（伺服器的環境變數）',
  home: '自動找到（家目錄下的預設位置）',
};

/**
 * 沒選帳號時用的設定目錄：先自動找（伺服器環境變數 → ~/.claude、~/.codex），找到就從那裡讀登入與紀錄；
 * 找不到時可以指定位置。指定的資料夾必須已經存在。
 */
function AgentDefaultDirRow({ meta, isDefault = false, onSaved }) {
  const [editing, setEditing] = useState(false);
  const [value, setValue] = useState('');
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const agentType = meta.agent_type;
  const name = AGENT_PROFILE_AGENT_LABEL[agentType] || agentType;
  const id = `agent-default-dir-${agentType}`;
  const missing = !meta.default_exists;
  const showForm = editing || (missing && meta.default_source !== 'settings');

  // 桌面版直接開資料夾選擇視窗；選好後仍要按「使用這個位置」才會儲存。
  const startEditing = async () => {
    const current = meta.settings_dir || '';
    setEditing(true); setValue(current);
    if (!desktopFolderPickerReady()) return;
    const r = await pickDesktopFolder(current || meta.default_dir);
    if (r.status === 'picked' && r.path) setValue(r.path);
  };

  const submit = async (dir) => {
    if (saving) return;
    setSaving(true); setError('');
    try {
      const res = await apiFetch(`/agent-config-dirs/${encodeURIComponent(agentType)}`, {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ dir }),
      });
      if (!res.ok) throw await readAgentProfileError(res, '設定目錄未儲存');
      setAgentProfilesCache(await res.json());
      setEditing(false); setValue('');
      onSaved(dir ? '已改用指定的位置' : '已改回自動偵測');
    } catch (err) {
      setError(err.message || '設定目錄未儲存');
    } finally { setSaving(false); }
  };

  const status = missing ? '找不到這個資料夾' : (AGENT_PROFILE_LOGIN_TEXT[meta.default_login] || meta.default_login);
  return (
    <SettingRow stack name="伺服器預設登入"
      badge={<>{isDefault ? <> <SettingBadge tone="warn">預設</SettingBadge></> : null}{missing ? <> <SettingBadge tone="danger">找不到</SettingBadge></> : null}</>}
      hint={`${meta.default_dir || '—'} · ${AGENT_DEFAULT_DIR_SOURCE_TEXT[meta.default_source] || meta.default_source} · ${status}`}>
      {agentIdentityText(meta.default_identity) && (
        <p className={settingsHintCls}>登入的帳號：{agentIdentityText(meta.default_identity)}</p>
      )}
      {missing && (
        <p className={settingsHintCls}>
          {name} 的登入和對話紀錄讀不到。如果 {name} 裝在別的位置（例如 miniapp 用別的使用者身分執行），請在下面填它的設定資料夾。
        </p>
      )}
      {!missing && meta.default_login === 'no' && (
        <p className={settingsHintCls}>在伺服器上執行，登入後重新整理這頁：<code>{agentProfileLoginCommand(agentType, meta.default_dir)}</code></p>
      )}
      {showForm ? (
        <form className="flex flex-wrap items-center gap-3" aria-label={`指定 ${name} 設定目錄`}
          onSubmit={(e) => { e.preventDefault(); if (value.trim()) submit(value.trim()); }}>
          <div className="flex w-full min-w-0 items-stretch gap-2">
            <input id={id} value={value} spellCheck={false} autoComplete="off" aria-label={`${name} 設定目錄`}
              placeholder={meta.auto_dir || (agentType === 'codex' ? '~/.codex' : '~/.claude')}
              onChange={(e) => setValue(e.target.value)} className={`${settingsControlCls} min-w-0 flex-1`} />
            <FolderPickButton value={value || meta.default_dir} onPick={setValue} label={`${name} 設定目錄`} />
          </div>
          <button type="submit" disabled={saving || !value.trim()} className={settingsPrimaryCls}>{saving ? '儲存中…' : '使用這個位置'}</button>
          {editing && <button type="button" className={settingsGhostCls} onClick={() => { setEditing(false); setError(''); }}>取消</button>}
        </form>
      ) : (
        <div className="flex flex-wrap items-center gap-3">
          <button type="button" className={settingsBtnCls} onClick={startEditing}>指定其他位置</button>
          {meta.settings_dir && (
            <button type="button" className={settingsBtnCls} disabled={saving} onClick={() => submit('')}>
              {meta.config_yaml_dir ? '改回 config.yaml 的位置' : '改回自動偵測'}
            </button>
          )}
        </div>
      )}
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
    </SettingRow>
  );
}

function emptyAgentProfileDraft(agentType) {
  return { isNew: true, agentType, name: '', label: '', configDir: '', unset: '', isDefault: false, env: {}, keep: [] };
}

// 表單就地展開：新增的放在該 agent 帳號清單的最後（取代「＋ 新增」鈕），編輯的取代那一列。
// 展開時捲到表單並把焦點移到第一個欄位，否則按下的鈕消失後焦點會掉到 body。
function AgentProfileForm({ draft, setDraft, agents, saving, onSave, onCancel }) {
  const meta = agents.find((a) => a.agent_type === draft.agentType) || { allowed_env: [], config_dir_key: '', default_dir: '' };
  const extraKeys = (meta.allowed_env || []).filter((k) => k !== meta.config_dir_key);
  const set = (patch) => setDraft({ ...draft, ...patch });
  const idPrefix = `agent-profile-${draft.agentType}`;
  const formRef = useRef(null);
  useEffect(() => {
    const form = formRef.current;
    if (!form) return;
    form.scrollIntoView({ block: 'start' });
    form.querySelector('input')?.focus({ preventScroll: true });
  }, []);
  const title = draft.isNew ? `新增 ${AGENT_PROFILE_AGENT_LABEL[draft.agentType]} 帳號` : `編輯 ${draft.label || draft.name}`;
  return (
    <form ref={formRef} className="ra-set-panel" onSubmit={(e) => { e.preventDefault(); onSave(); }} aria-label={draft.isNew ? '新增帳號' : `編輯帳號 ${draft.name}`}
      onKeyDown={(e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); }}>
        <h5 className="ra-set-panel-title">{title}</h5>
        {draft.isNew && (
          <SettingRow stack htmlFor={`${idPrefix}-name`} name="名稱" hint="小寫英數、_、-，存進資料庫當代號，之後不能改。"
            control={<input id={`${idPrefix}-name`} value={draft.name} autoComplete="off" spellCheck={false}
              onChange={(e) => set({ name: e.target.value.trim().toLowerCase() })} className={`${settingsControlCls} w-full min-w-0`} />} />
        )}
        <SettingRow stack htmlFor={`${idPrefix}-label`} name="顯示名稱" hint="選填，例如「公司」。"
          control={<input id={`${idPrefix}-label`} value={draft.label} onChange={(e) => set({ label: e.target.value })}
            className={`${settingsControlCls} w-full min-w-0`} />} />
        <SettingRow stack htmlFor={`${idPrefix}-dir`} name={`設定目錄（${meta.config_dir_key}）`}
          hint={`登入就存在這裡，每個帳號用不同目錄。可以用 ~/ 開頭；留空＝伺服器預設登入的 ${meta.default_dir}。`}
          control={<div className="flex w-full min-w-0 items-stretch gap-2">
            <input id={`${idPrefix}-dir`} value={draft.configDir} spellCheck={false} placeholder="~/.claude-work"
              onChange={(e) => set({ configDir: e.target.value })} className={`${settingsControlCls} min-w-0 flex-1`} />
            <FolderPickButton value={draft.configDir} onPick={(dir) => set({ configDir: dir })} label="設定目錄" />
          </div>} />
        <SettingRow stack htmlFor={`${idPrefix}-unset`} name="要拿掉的伺服器變數" hint="以逗號分隔，例如 ANTHROPIC_API_KEY。伺服器設了 API key 時 CLI 會優先用它，蓋過這個帳號的登入。"
          control={<input id={`${idPrefix}-unset`} value={draft.unset} spellCheck={false}
            onChange={(e) => set({ unset: e.target.value })} className={`${settingsControlCls} w-full min-w-0`} />} />
        {extraKeys.map((k) => {
          const kept = draft.keep.includes(k);
          return (
            <SettingRow key={k} stack htmlFor={`${idPrefix}-env-${k}`} name={k}
              hint={kept ? '已設定。值不會顯示；要改就在這裡重填。' : '選填。'}
              control={<input id={`${idPrefix}-env-${k}`} type="password" autoComplete="off" value={draft.env[k] || ''}
                placeholder={kept ? '已設定' : ''}
                onChange={(e) => set({ env: { ...draft.env, [k]: e.target.value } })} className={`${settingsControlCls} w-full min-w-0`} />}>
              {kept && <button type="button" className={settingsGhostCls} onClick={() => set({ keep: draft.keep.filter((x) => x !== k) })}>清除</button>}
            </SettingRow>
          );
        })}
        <SettingRow htmlFor={`${idPrefix}-default`} name="設為預設帳號" hint="新會話沒選帳號時用這個；都沒設時用伺服器預設登入。"
          control={<SettingSwitch id={`${idPrefix}-default`} checked={draft.isDefault} onChange={(e) => set({ isDefault: e.target.checked })} />} />
        <div className="ra-set-actions">
          <button type="submit" disabled={saving} className={settingsPrimaryCls}>{saving ? '儲存中…' : '儲存帳號'}</button>
          <button type="button" className={settingsGhostCls} onClick={onCancel}>取消</button>
        </div>
    </form>
  );
}

function AgentProfileRow({ p, onEdit, onDelete, confirming }) {
  const fromConfig = p.source === 'config';
  return (
    <SettingRow stack name={<>{agentProfileLabel(p)}{p.label ? ` · ${p.name}` : ''}</>}
      badge={<>{p.default ? <> <SettingBadge tone="warn">預設</SettingBadge></> : null}{fromConfig ? <> <SettingBadge tone="warn">config.yaml</SettingBadge></> : null}</>}
      hint={p.error ? p.error : `${p.config_dir}${p.env_keys.length ? ` · 另設 ${p.env_keys.filter((k) => !/_(CONFIG_DIR|HOME)$/.test(k)).join('、') || '—'}` : ''}${p.unset.length ? ` · 拿掉 ${p.unset.join('、')}` : ''} · ${AGENT_PROFILE_LOGIN_TEXT[p.login] || p.login}${p.sessions_using ? ` · ${p.sessions_using} 個會話在用` : ''}`}>
      {agentIdentityText(p.identity) && (
        <p className={settingsHintCls}>登入的帳號：{agentIdentityText(p.identity)}</p>
      )}
      {p.login === 'no' && (
        <p className={settingsHintCls}>在伺服器上執行，登入後重新整理這頁：<code>{agentProfileLoginCommand(p.agent_type, p.config_dir)}</code></p>
      )}
      {!fromConfig && (
        <div className="flex flex-wrap items-center gap-3">
          <button type="button" className={settingsBtnCls} data-agent-profile-edit={`${p.agent_type}/${p.name}`} onClick={() => onEdit(p)}>編輯</button>
          <button type="button" className={settingsBtnCls} disabled={p.sessions_using > 0} onClick={() => onDelete(p)}
            title={p.sessions_using > 0 ? '還有會話在用，先切到別的帳號' : undefined}>
            {confirming ? '確定刪除' : '刪除'}
          </button>
        </div>
      )}
    </SettingRow>
  );
}

function AgentProfileSettings() {
  const { profiles, agents } = useAgentProfiles();
  const [draft, setDraft] = useState(null);
  const [saving, setSaving] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');
  const [confirmDelete, setConfirmDelete] = useState('');
  // 表單收起後把焦點還給開啟它的鈕（新增鈕或該帳號的「編輯」），不然會掉到 body。
  const bodyRef = useRef(null);
  const returnFocus = useRef('');

  useEffect(() => { notifyAgentProfilesChanged(); }, []);
  useEffect(() => {
    if (draft || !returnFocus.current) return;
    const target = bodyRef.current?.querySelector(returnFocus.current);
    returnFocus.current = '';
    target?.focus();
  }, [draft]);

  const closeDraft = () => {
    if (draft) {
      returnFocus.current = draft.isNew
        ? `[data-agent-profile-add="${draft.agentType}"]`
        : `[data-agent-profile-edit="${draft.agentType}/${draft.name}"]`;
    }
    setDraft(null);
  };

  const startEdit = (p) => {
    const dirKey = (agents.find((a) => a.agent_type === p.agent_type) || {}).config_dir_key;
    setDraft({
      isNew: false, agentType: p.agent_type, name: p.name, label: p.label || '',
      configDir: p.env_keys.includes(dirKey) ? p.config_dir : '', unset: p.unset.join(', '), isDefault: !!p.default,
      env: {}, keep: p.env_keys.filter((k) => k !== dirKey),
    });
    setMessage(''); setError('');
  };

  const save = async () => {
    if (saving || !draft) return;
    if (!draft.name) { setError('請填名稱'); return; }
    setSaving(true); setError(''); setMessage('');
    const env = {};
    Object.entries(draft.env).forEach(([k, v]) => { if (v.trim()) env[k] = v.trim(); });
    const body = {
      label: draft.label.trim(), config_dir: draft.configDir.trim(), default: draft.isDefault,
      unset: draft.unset.split(',').map((s) => s.trim()).filter(Boolean), env, keep_env: draft.keep.filter((k) => !env[k]),
    };
    try {
      const res = await apiFetch(`/agent-profiles/${encodeURIComponent(draft.agentType)}/${encodeURIComponent(draft.name)}`, {
        method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
      });
      if (!res.ok) throw await readAgentProfileError(res, '帳號未儲存');
      setAgentProfilesCache(await res.json());
      closeDraft();
      setMessage('已儲存');
    } catch (err) {
      setError(err.message || '帳號未儲存');
    } finally { setSaving(false); }
  };

  const remove = async (p) => {
    const key = `${p.agent_type}/${p.name}`;
    if (confirmDelete !== key) { setConfirmDelete(key); return; }
    setConfirmDelete(''); setError(''); setMessage('');
    try {
      const res = await apiFetch(`/agent-profiles/${encodeURIComponent(p.agent_type)}/${encodeURIComponent(p.name)}`, { method: 'DELETE' });
      if (!res.ok) throw await readAgentProfileError(res, '帳號未刪除');
      setAgentProfilesCache(await res.json());
      setMessage('已刪除');
    } catch (err) { setError(err.message || '帳號未刪除'); }
  };

  const formProps = { draft, setDraft, agents, saving, onSave: save, onCancel: closeDraft };

  return (
    <div className="ra-set-body" ref={bodyRef}>
      <p className={settingsHintCls}>
        同一台伺服器上的 Claude、Codex 可以用不同帳號。每個帳號用一個設定目錄存登入，建立會話時選帳號；不同帳號的對話紀錄不相通，會話建立後不能換帳號。
        沒有帳號設為預設時，新會話用伺服器預設登入：先自動找伺服器的 CLAUDE_CONFIG_DIR／CODEX_HOME，再找 ~/.claude、~/.codex，找不到時可以指定位置。
      </p>
      {(agents.length ? agents : [{ agent_type: 'claude' }, { agent_type: 'codex' }]).map((a) => {
        const list = agentProfilesFor(profiles, a.agent_type);
        return (
          <SettingsGroup key={a.agent_type} title={AGENT_PROFILE_AGENT_LABEL[a.agent_type] || a.agent_type}>
            {a.default_source && <AgentDefaultDirRow meta={a} isDefault={!list.some((p) => p.default)} onSaved={(msg) => { setError(''); setMessage(msg); }} />}
            {list.map((p) => (draft && !draft.isNew && draft.agentType === p.agent_type && draft.name === p.name
              ? <AgentProfileForm key={p.name} {...formProps} />
              : <AgentProfileRow key={p.name} p={p} onEdit={startEdit} onDelete={remove}
                  confirming={confirmDelete === `${p.agent_type}/${p.name}`} />))}
            {draft && draft.isNew && draft.agentType === a.agent_type && <AgentProfileForm key="new" {...formProps} />}
            {!draft && (
              <div className="ra-set-actions">
                {list.length === 0 && <p className={`${settingsHintCls} min-w-0 flex-1`}>還沒有帳號，會用伺服器預設登入。</p>}
                <button type="button" className={settingsBtnCls} data-agent-profile-add={a.agent_type}
                  onClick={() => { setDraft(emptyAgentProfileDraft(a.agent_type)); setMessage(''); setError(''); }}>
                  ＋ 新增 {AGENT_PROFILE_AGENT_LABEL[a.agent_type]} 帳號
                </button>
              </div>
            )}
          </SettingsGroup>
        );
      })}
      <p role="status" aria-live="polite" className={error ? 'text-sm text-red-400' : settingsHintCls}>{error || message}</p>
    </div>
  );
}
