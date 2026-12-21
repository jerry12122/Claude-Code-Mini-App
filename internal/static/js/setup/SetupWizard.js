// 首次設定精靈。表單規則在 setupForm.js；這裡只畫步驟與呼叫 API。

const SETUP_AGENT_LABEL = { claude: 'Claude', codex: 'Codex' };
const SETUP_LOGIN_TEXT = { yes: '已登入', no: '尚未登入', unknown: '登入狀態不明' };

/**
 * Claude、Codex 的設定資料夾（登入與對話紀錄存的地方）：自動找到就從那裡讀；
 * 找不到時可以指定位置，寫進 config.yaml 的 agent_config_dirs。
 */
function SetupConfigDirs({ dirs, form, errors, onChange }) {
  if (!dirs.length) return null;
  return (
    <div className="space-y-2">
      <p className="text-gray-300 text-sm">設定資料夾（登入與對話紀錄存的地方）：</p>
      <ul className="space-y-2 text-sm text-gray-300">
        {dirs.map((d) => {
          const name = SETUP_AGENT_LABEL[d.agent_type] || d.agent_type;
          const id = `setup-config-dir-${d.agent_type}`;
          const error = errors['agent_config_dirs.' + d.agent_type];
          return (
            <li key={d.agent_type}>
              <span className="inline-flex items-center gap-1.5">
                {d.found
                  ? <RaIcon name="check" className="w-4 h-4 text-emerald-400" label="已找到" />
                  : <RaIcon name="close" className="w-4 h-4 text-gray-500" label="找不到" />}
                {name}
                <span className="text-gray-500 ra-mono text-xs break-all">{d.dir}</span>
              </span>
              <span className="block text-gray-500 text-xs">
                {d.found ? (SETUP_LOGIN_TEXT[d.login] || d.login) : `找不到。${name} 裝在別的位置時，請填它的設定資料夾；沒用 ${name} 可以留空。`}
              </span>
              {!d.found && (
                <>
                  <div className="mt-1 flex items-stretch gap-2">
                    <input id={id} type="text" spellCheck={false} autoComplete="off" aria-label={`${name} 設定資料夾`}
                      aria-invalid={!!error} aria-describedby={`${id}-error`} placeholder={d.agent_type === 'codex' ? '例如 D:\\codex 或 ~/.codex' : '例如 D:\\claude 或 ~/.claude'}
                      value={(form.agent_config_dirs || {})[d.agent_type] || ''} onChange={(e) => onChange(d.agent_type, e.target.value)}
                      className="min-w-0 flex-1 bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" />
                    <FolderPickButton value={(form.agent_config_dirs || {})[d.agent_type] || ''} onPick={(dir) => onChange(d.agent_type, dir)} label={`${name} 設定資料夾`} />
                  </div>
                  <div id={`${id}-error`} className="text-red-400 text-xs" aria-live="polite">{error || ''}</div>
                </>
              )}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

function SetupGate({ guest }) {
  const [state, setState] = useState({ pending: true });
  const load = () => {
    setState({ pending: true });
    fetchWithTimeout(resolveApiUrl('/setup/status'))
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error('status ' + res.status))))
      .then((status) => setState({ pending: false, status }))
      .catch((error) => setState({ pending: false, error }));
  };
  useEffect(load, []);
  const view = setupBootView(state);
  if (view === 'pending') {
    return <div className="flex items-center justify-center h-app text-gray-400 text-sm">正在確認是否需要首次設定…</div>;
  }
  if (view === 'error') {
    return (
      <div className="flex items-center justify-center h-app">
        <div className="w-80 space-y-3 text-center">
          <div className="text-gray-300 text-sm">無法確認設定狀態，沒有進入首次設定。</div>
          <button type="button" onClick={load} className="px-4 py-2 bg-violet-600 hover:bg-violet-500 text-white rounded-lg text-sm">重試</button>
        </div>
      </div>
    );
  }
  if (view === 'wizard') return <SetupWizard status={state.status} />;
  return guest ? <GuestApp /> : <App />;
}

function SetupWizard({ status }) {
  const steps = setupWizardSteps();
  const [step, setStep] = useState(0);
  const [form, setForm] = useState(() => defaultSetupForm(status && status.port ? status.port : 8080));
  const [token, setToken] = useState('');
  const [tools, setTools] = useState([]);
  const [configDirs, setConfigDirs] = useState([]);
  const [mcpTargets, setMcpTargets] = useState([]);
  const [mcpNote, setMcpNote] = useState('');
  const [cliNote, setCliNote] = useState('');
  const [saving, setSaving] = useState(false);
  const [outcome, setOutcome] = useState(null);
  const [showPassword, setShowPassword] = useState(false);
  // 密碼還沒輸入、也還沒離開過欄位時不顯示「不可為空」，一進這一步就看到紅字很像出錯。
  const [passwordTouched, setPasswordTouched] = useState(false);

  useEffect(() => {
    const found = readSetupToken(location.search);
    setToken(found);
    if (found) history.replaceState(null, '', stripSetupToken(location.href));
  }, []);

  useEffect(() => {
    if (!token) return undefined;
    let cancel = false;
    fetchWithTimeout(resolveApiUrl('/setup/cli-check'), { headers: { 'X-Setup-Token': token } })
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error('cli'))))
      .then((data) => { if (!cancel) { setTools(data.tools || []); setConfigDirs(data.config_dirs || []); } })
      .catch(() => { if (!cancel) setCliNote('無法檢查本機的代理程式，仍可繼續設定。'); });
    return () => { cancel = true; };
  }, [token]);

  useEffect(() => {
    if (!token) return undefined;
    let cancel = false;
    fetchWithTimeout(resolveApiUrl('/setup/mcp-targets'), { headers: { 'X-Setup-Token': token } })
      .then((res) => (res.ok ? res.json() : Promise.reject(new Error('mcp'))))
      .then((data) => { if (!cancel) setMcpTargets(data.targets || []); })
      .catch(() => { if (!cancel) setMcpNote('讀不到各 agent 的設定檔位置，這一步可以先跳過，之後到 設定 → MCP 複製連線設定。'); });
    return () => { cancel = true; };
  }, [token]);

  const name = steps[step];
  const advisory = setupCliAdvisory(tools);
  const errors = validateSetupForm(form).errors;
  const locked = outcome && outcome.resend === false;
  const setField = (patch) => setForm((prev) => Object.assign({}, prev, patch));
  const setConfigDir = (agentType, value) => setForm((prev) => Object.assign({}, prev, { agent_config_dirs: Object.assign({}, prev.agent_config_dirs, { [agentType]: value }) }));
  const pickedDirs = setupConfigDirEntries(form);
  const setMini = (patch) => setForm((prev) => Object.assign({}, prev, { miniapp: Object.assign({}, prev.miniapp, patch) }));

  const ready = (name === 'welcome' && setupWelcomeReady(form)) || (name === 'account' && setupAccountReady(form)) || (name === 'miniapp' && (!form.miniapp.enabled || (!errors['miniapp.bot_token'] && !errors['miniapp.whitelist_tg_ids']))) || (name === 'mcp' && !errors['mcp.agents']) || (name === 'review' && setupCanSave(form) && !!token && !locked);

  const save = async () => {
    if (!setupCanSave(form) || !token || saving || locked) return;
    setSaving(true);
    try {
      const res = await fetchWithTimeout(resolveApiUrl('/setup/save'), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', 'X-Setup-Token': token },
        body: JSON.stringify(buildSetupPayload(form)),
      });
      const body = await res.json().catch(() => ({}));
      const out = setupSaveOutcome(res.status, body);
      // 有 MCP 安裝結果時先留在這頁讓使用者看完，再自己按進入。
      if (out.kind === 'switched' && out.mcp.length === 0) {
        location.assign(out.url || '/');
        return;
      }
      setOutcome(out);
    } catch (_) {
      setOutcome({ kind: 'error', error: '連線失敗', resend: true });
    } finally {
      setSaving(false);
    }
  };

  return (
    // 內容比畫面高時要能捲動：外層負責捲動，內層用 my-auto 置中（不夠高時自然貼頂）。
    <div className="flex flex-col items-center h-app overflow-y-auto p-4">
      <div className="w-full max-w-md space-y-4 my-auto">
        <div className="text-center">
          <div className="ra-display text-2xl" style={{ color: 'oklch(var(--ra-t1))' }}>首次設定</div>
          <div className="text-gray-500 text-sm">{step + 1} / {steps.length}</div>
        </div>
        {name === 'welcome' && (
          <div className="space-y-3">
            <p className="text-gray-300 text-sm">歡迎。下面是這台電腦上的代理程式，只供參考，不影響儲存。</p>
            {!token && <p className="text-amber-300 text-sm">{setupTokenHint('')}</p>}
            {cliNote && <p className="text-gray-400 text-sm">{cliNote}</p>}
            {advisory.recommend && <p className="text-gray-300 text-sm">{advisory.message}</p>}
            <ul className="space-y-2 text-sm text-gray-300">
              {tools.map((tool) => (
                <li key={tool.agent_type || tool.command}>
                  <span className="inline-flex items-center gap-1.5">
                    {tool.found
                      ? <RaIcon name="check" className="w-4 h-4 text-emerald-400" label="已找到" />
                      : <RaIcon name="close" className="w-4 h-4 text-gray-500" label="未安裝" />}
                    {tool.label || tool.command}
                    {tool.found && tool.version ? <span className="text-gray-500 ra-mono text-xs">{tool.version}</span> : null}
                  </span>
                  {tool.install_url && <a className="ml-2 text-violet-400 underline" href={tool.install_url} target="_blank" rel="noreferrer">安裝說明</a>}
                  {tool.note && <span className="block text-gray-500 text-xs">{tool.note}</span>}
                </li>
              ))}
            </ul>
            <SetupConfigDirs dirs={configDirs} form={form} errors={errors} onChange={setConfigDir} />
          </div>
        )}
        {name === 'account' && (
          <div className="space-y-3">
            <label className="block text-sm text-gray-400">登入密碼
              <input id="setup-password" name="password" type={showPassword ? 'text' : 'password'} autoComplete="new-password" autoCapitalize="none" autoCorrect="off" spellCheck={false} required minLength={8} aria-describedby="setup-password-help setup-password-error" aria-invalid={(!!form.password || passwordTouched) && !!errors.password} value={form.password} onBlur={() => setPasswordTouched(true)} onChange={(e) => setField({ password: e.target.value })} className="mt-1 w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" />
            </label>
            <div id="setup-password-help" className="text-gray-400 text-xs">至少 8 個字元，最多 72 個 UTF-8 位元組；可用符號及空白。</div>
            <div id="setup-password-error" className="text-red-400 text-xs" aria-live="polite">{(form.password || passwordTouched) ? (errors.password || '') : ''}</div>
            <button type="button" aria-controls="setup-password" aria-pressed={showPassword} onClick={() => setShowPassword((prev) => !prev)} style={{ minHeight: 48, marginRight: 12 }} className="text-sm text-violet-400">{showPassword ? '隱藏密碼' : '顯示密碼'}</button>
            <button type="button" onClick={() => setForm(setupApplyGeneratedPassword(form))} className="text-sm text-violet-400">產生隨機密碼</button>
            <label className="block text-sm text-gray-400">連接埠
              <input type="number" value={form.port} onChange={(e) => setField({ port: e.target.value === '' ? '' : Number(e.target.value) })} className="mt-1 w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" />
            </label>
            {errors.port && <div className="text-red-400 text-xs">{errors.port}</div>}
            <label className="block text-sm text-gray-400">資料庫路徑
              <input type="text" value={form.db_path} onChange={(e) => setField({ db_path: e.target.value })} className="mt-1 w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" />
            </label>
            {errors.db_path && <div className="text-red-400 text-xs">{errors.db_path}</div>}
            <label className="flex items-center gap-2 text-sm text-gray-300">
              <input type="checkbox" checked={form.allow_lan === true} onChange={(e) => setField({ allow_lan: e.target.checked })} />
              允許區網裝置登入
            </label>
          </div>
        )}
        {name === 'miniapp' && (
          <div className="space-y-3">
            <label className="flex items-center gap-2 text-sm text-gray-300">
              <input type="checkbox" checked={form.miniapp.enabled === true} onChange={(e) => setMini({ enabled: e.target.checked })} />
              啟用 Telegram Mini App
            </label>
            {form.miniapp.enabled && (
              <div className="space-y-3">
                <p className="text-gray-400 text-sm">Bot 需要一個從外部打得到的 HTTPS 網址（例如隧道）。這個精靈不會建立它。</p>
                <label className="block text-sm text-gray-400">Bot token
                  <input type="text" value={form.miniapp.bot_token} onChange={(e) => setMini({ bot_token: e.target.value })} className="mt-1 w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" />
                </label>
                {errors['miniapp.bot_token'] && <div className="text-red-400 text-xs">{errors['miniapp.bot_token']}</div>}
                <label className="block text-sm text-gray-400">白名單 Telegram ID（逗號或換行）
                  <textarea value={form.miniapp.whitelist_text} onChange={(e) => setMini({ whitelist_text: e.target.value })} className="mt-1 w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200" rows={3} />
                </label>
                {errors['miniapp.whitelist_tg_ids'] && <div className="text-red-400 text-xs">{errors['miniapp.whitelist_tg_ids']}</div>}
              </div>
            )}
          </div>
        )}
        {name === 'mcp' && (
          <div className="space-y-3">
            <p className="text-gray-300 text-sm">要不要讓這台電腦上的 agent 也能操作 miniapp？裝好後，agent 可以透過 MCP 列出會話、送訊息、讀紀錄。</p>
            {!token && <p className="text-amber-300 text-sm">{setupTokenHint('')}</p>}
            {mcpNote && <p className="text-gray-400 text-sm">{mcpNote}</p>}
            <label className="flex items-center gap-2 text-sm text-gray-300">
              <input type="checkbox" checked={form.mcp.install === true} disabled={mcpTargets.length === 0} onChange={(e) => setForm((prev) => setupMcpSetInstall(prev, e.target.checked, mcpTargets, tools))} />
              安裝 miniapp MCP
            </label>
            {form.mcp.install && (
              <div className="space-y-3">
                <p className="text-gray-400 text-sm">選要裝到哪些 agent。每個 agent 各給一把 token，寫進它自己的設定檔，之後可在 設定 → MCP 個別撤銷。原檔會先備份成 .miniapp-bak。</p>
                <ul className="space-y-2 text-sm text-gray-300">
                  {mcpTargets.map((row) => {
                    const tool = tools.find((t) => t.agent_type === row.agent);
                    const view = setupMcpTargetView(row, form);
                    const id = 'setup-mcp-' + row.agent;
                    return (
                      <li key={row.agent}>
                        <label htmlFor={id} className="flex items-center gap-2">
                          <input id={id} type="checkbox" disabled={!!view.error} checked={form.mcp.agents.includes(row.agent)} onChange={(e) => setForm((prev) => setupMcpToggleAgent(prev, row.agent, e.target.checked, mcpTargets))} />
                          {row.label}
                          {tool && !tool.found && <span className="text-gray-500 text-xs">未找到 CLI</span>}
                        </label>
                        <span className="block text-gray-500 ra-mono text-xs break-all">{view.path}</span>
                        {view.picked && <span className="block text-gray-500 text-xs">用第一頁指定的設定資料夾。</span>}
                        {view.installed && !view.error && <span className="block text-amber-300 text-xs">已經有 miniapp 這一筆，安裝會取代它。</span>}
                        {view.error && <span className="block text-red-400 text-xs">{view.error}</span>}
                      </li>
                    );
                  })}
                </ul>
                {errors['mcp.agents'] && <div className="text-red-400 text-xs">{errors['mcp.agents']}</div>}
              </div>
            )}
            {!form.mcp.install && <p className="text-gray-400 text-sm">不裝也可以，之後到 設定 → MCP 開啟服務並複製連線設定。</p>}
          </div>
        )}
        {name === 'review' && (
          <div className="space-y-2 text-sm text-gray-300">
            <div>連接埠 {form.port}</div>
            <div>資料庫 {String(form.db_path).trim()}</div>
            <div>區網登入 {form.allow_lan ? '開' : '關'}</div>
            <div>Mini App {form.miniapp.enabled ? '開' : '關'}</div>
            {Object.keys(pickedDirs).map((k) => (
              <div key={k}>{SETUP_AGENT_LABEL[k] || k} 設定資料夾 <span className="ra-mono text-xs break-all">{pickedDirs[k]}</span></div>
            ))}
            <div>MCP {form.mcp.install ? '安裝到 ' + setupMcpLabels(form.mcp.agents, mcpTargets).join('、') : '不安裝'}</div>
            {!token && <p className="text-amber-300">{setupTokenHint('')}</p>}
            {outcome && outcome.kind === 'switched' && <p className="text-emerald-400">設定完成。</p>}
            {outcome && outcome.kind === 'restart' && <p className="text-amber-300">連接埠已改，請重新啟動程式後開啟 {outcome.url}</p>}
            {outcome && outcome.mcp && outcome.mcp.length > 0 && (
              <ul className="space-y-1 text-xs" aria-label="MCP 安裝結果">
                {outcome.mcp.map((r) => (
                  <li key={r.agent} className={r.ok ? 'text-gray-300 break-all' : 'text-red-400 break-all'}>{setupMcpOutcomeText(r)}</li>
                ))}
              </ul>
            )}
            {outcome && outcome.kind === 'start_failed' && <p className="text-red-400">設定已寫入，但沒有切換成功：{outcome.error}。請修正 config.yaml 後重新啟動，不要再送一次。</p>}
            {outcome && outcome.kind === 'invalid' && <p className="text-red-400">{outcome.error}</p>}
            {outcome && outcome.kind === 'forbidden' && <p className="text-red-400">{outcome.error || setupTokenHint('')}</p>}
            {outcome && outcome.kind === 'exists' && <p className="text-amber-300">{outcome.error}。請重新啟動。</p>}
            {outcome && (outcome.kind === 'write_failed' || outcome.kind === 'error') && <p className="text-red-400">{outcome.error}</p>}
          </div>
        )}
        <div className="flex gap-2">
          {step > 0 && <button type="button" disabled={saving || locked} onClick={() => setStep(step - 1)} className="flex-1 py-2.5 border border-gray-700 disabled:opacity-40 text-gray-300 rounded-lg text-sm">上一步</button>}
          {name !== 'review'
            ? <button type="button" disabled={!ready} onClick={() => ready && setStep(step + 1)} className="flex-1 py-2.5 bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white rounded-lg text-sm">下一步</button>
            : outcome && outcome.kind === 'switched'
              ? <button type="button" onClick={() => location.assign(outcome.url || '/')} className="flex-1 py-2.5 bg-violet-600 hover:bg-violet-500 text-white rounded-lg text-sm">進入 miniapp</button>
              : <button type="button" disabled={!ready || saving} onClick={save} className="flex-1 py-2.5 bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white rounded-lg text-sm">{saving ? '儲存中…' : '儲存'}</button>}
        </div>
      </div>
    </div>
  );
}
