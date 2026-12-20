// 設定 → MCP：開關、token、互問跳數與連線範例。改完立即生效，不必重啟。
// 開啟服務與產生 token 要輸入網頁密碼（伺服器也會驗）；完整 token 只在產生當下顯示一次。

async function readMCPError(res, fallback) {
  let data = {};
  try { data = await res.json(); } catch (_) { /* 非 JSON */ }
  const err = new Error(data.error || fallback);
  err.code = data.code;
  err.remaining = data.remaining;
  return err;
}

function mcpPasswordError(err, fallback) {
  if (err.code === 'app_lock_wrong_password') return `密碼錯誤，還可以再試 ${err.remaining} 次`;
  return err.message || fallback;
}

function MCPSettings() {
  const [data, setData] = useState(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [enabling, setEnabling] = useState(false);
  const [password, setPassword] = useState('');
  const [creating, setCreating] = useState(false);
  const [tokenName, setTokenName] = useState('');
  const [secret, setSecret] = useState(null); // { name, value }：剛產生的 token，關掉就看不到
  const [revoking, setRevoking] = useState(null);
  const [hopsDraft, setHopsDraft] = useState('');
  const [snippetKind, setSnippetKind] = useState('claude');

  const load = useCallback(async () => {
    try {
      const res = await apiFetch('/settings/mcp');
      if (!res.ok) throw await readMCPError(res, '讀不到 MCP 設定');
      setData(await res.json());
    } catch (err) { setError(err.message || '讀不到 MCP 設定'); }
  }, []);
  useEffect(() => { load(); }, [load]);
  useEffect(() => { if (data) setHopsDraft(String(data.maxHops)); }, [data?.maxHops]);

  if (!data) return <p role="status" className={settingsHintCls}>{error || '載入中…'}</p>;

  const send = async (method, path, body, fallback) => {
    setBusy(true); setError('');
    try {
      const res = await apiFetch(path, {
        method, headers: body ? { 'Content-Type': 'application/json' } : undefined, body: body ? JSON.stringify(body) : undefined,
      });
      if (!res.ok) throw await readMCPError(res, fallback);
      return res.status === 204 ? {} : await res.json();
    } finally { setBusy(false); }
  };

  const put = async (body, fallback) => {
    try {
      setData(await send('PUT', '/settings/mcp', body, fallback));
      return true;
    } catch (err) { setError(mcpPasswordError(err, fallback)); return false; }
  };

  const toggle = (checked) => {
    if (checked) { setEnabling(true); setPassword(''); return; }
    setEnabling(false);
    put({ enabled: false }, 'MCP 沒有關閉，請稍後重試');
  };

  const confirmEnable = async (event) => {
    event.preventDefault();
    if (!password) { setError('請輸入目前的網頁密碼'); return; }
    if (await put({ enabled: true, password }, 'MCP 沒有開啟，請稍後重試')) {
      setEnabling(false); setPassword('');
      showToast('MCP 已開啟');
    }
  };

  const createToken = async (event) => {
    event.preventDefault();
    const name = tokenName.trim();
    if (!name) { setError('請替 token 取個名字，例如 EVE'); return; }
    if (!password) { setError('請輸入目前的網頁密碼'); return; }
    try {
      const out = await send('POST', '/settings/mcp/tokens', { name, password }, 'token 沒有產生，請稍後重試');
      setSecret({ name: out.token.name, value: out.secret });
      setCreating(false); setTokenName(''); setPassword('');
      load();
    } catch (err) { setError(mcpPasswordError(err, 'token 沒有產生')); }
  };

  const revoke = async () => {
    const t = revoking;
    await send('DELETE', `/settings/mcp/tokens/${encodeURIComponent(t.id)}`, null, '沒有撤銷，請稍後重試');
    if (secret && secret.name === t.name) setSecret(null);
    showToast(`已撤銷「${t.name}」`);
    load();
  };

  const commitHops = () => {
    const decision = mcpHopsDecision(hopsDraft, data.maxHops, data.maxHopsMin, data.maxHopsMax);
    setHopsDraft(decision.draft);
    if (decision.put && !busy) put({ maxHops: decision.value }, '跳數上限沒有儲存');
  };

  const copy = async (text, label) => {
    const ok = await copyText(text);
    showToast(ok ? `已複製${label}` : '複製失敗，請手動選取', { error: !ok });
  };

  const url = mcpEndpointUrl(location.origin, data.path);
  const canConfirm = data.passwordAvailable;
  const preventImeEnter = (e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); };
  const passwordField = (id) => (
    <SettingRow stack htmlFor={id} name="目前的網頁密碼" hint="先確認是你本人。"
      control={<input id={id} type="password" autoComplete="current-password" value={password}
        onChange={(e) => { setPassword(e.target.value); setError(''); }} className={`${settingsControlCls} w-full min-w-0`} />} />
  );

  return (
    <div className="ra-set-body">
      <SettingsGroup title="服務">
        {!canConfirm && <p role="status" className={settingsHintCls}>{data.reason}</p>}
        <SettingRow htmlFor="mcp-enabled" name="開啟 MCP 服務" badge={<SettingBadge tone="danger">注意</SettingBadge>} hintId="mcp-enabled-hint"
          disabled={data.forcedByConfig || (!data.enabled && !canConfirm)}
          hint={data.forcedByConfig
            ? 'config.yaml 設了 mcp_token，服務一律開著；要關閉請從 config.yaml 拿掉後重啟。'
            : '讓其他 agent（例如 EVE）用 token 操作會話、讀紀錄。token 可從任何網路連線，不受內網 IP 限制，請只給信任的 agent。'}
          control={<SettingSwitch id="mcp-enabled" describedBy="mcp-enabled-hint" checked={data.enabled || enabling}
            disabled={busy || data.forcedByConfig || (!data.enabled && !canConfirm)} onChange={(e) => toggle(e.target.checked)} />} />
        {enabling && !data.enabled && (
          <form className="ra-set-confirm" aria-label="確認開啟 MCP" onSubmit={confirmEnable} onKeyDown={preventImeEnter}>
            {passwordField('mcp-enable-password')}
            <div className="flex flex-wrap gap-2">
              <button type="submit" className="ra-btn ra-btn-danger" disabled={busy}>{busy ? '開啟中…' : '開啟'}</button>
              <button type="button" className={settingsGhostCls} onClick={() => { setEnabling(false); setPassword(''); setError(''); }}>取消</button>
            </div>
          </form>
        )}
        <SettingRow name="端點" hint="給 agent 連線用的網址。"
          control={<span className="flex min-w-0 items-center gap-2">
            <code className="ra-mono min-w-0 select-text truncate text-sm text-ra-t2" title={url}>{url}</code>
            <button type="button" className={settingsBtnCls} onClick={() => copy(url, '網址')}>複製</button>
          </span>} />
      </SettingsGroup>

      <SettingsGroup title="Token">
        {secret && (
          <div className="ra-set-confirm" role="status">
            <p className="ra-set-name">「{secret.name}」的 token</p>
            <p className={settingsHintCls}>只會顯示這一次，關掉就看不到了。忘了的話撤銷再產生一把。</p>
            <code className="ra-mono block select-all break-all rounded-lg border border-ra-line bg-ra-bg px-3 py-2 text-sm text-ra-t1">{secret.value}</code>
            <div className="flex flex-wrap gap-2">
              <button type="button" className={settingsPrimaryCls} onClick={() => copy(secret.value, ' token')}>複製 token</button>
              <button type="button" className={settingsGhostCls} onClick={() => setSecret(null)}>我存好了</button>
            </div>
          </div>
        )}
        {data.tokens.length === 0 && <p className={settingsHintCls}>還沒有 token。</p>}
        {data.tokens.map((t) => (
          <SettingRow key={t.id} name={<>{t.name} <span className="ra-mono text-ra-t3">…{t.last4}</span></>}
            hint={t.source === 'config' ? '由 config.yaml 管理，網頁上不能撤銷。' : `最後使用：${mcpLastUsedText(t.lastUsedAt)}${t.lastUsedIp ? `（${t.lastUsedIp}）` : ''}`}
            control={t.source === 'config' ? null : <button type="button" className={settingsBtnCls} disabled={busy} onClick={() => setRevoking(t)}>撤銷</button>} />
        ))}
        {creating ? (
          <form className="ra-set-confirm" aria-label="產生 token" onSubmit={createToken} onKeyDown={preventImeEnter}>
            <SettingRow stack htmlFor="mcp-token-name" name="名稱" hint="寫給誰用，之後撤銷時認得出來，例如 EVE。"
              control={<input id="mcp-token-name" type="text" maxLength={40} value={tokenName} autoComplete="off"
                onChange={(e) => { setTokenName(e.target.value); setError(''); }} className={`${settingsControlCls} w-full min-w-0`} />} />
            {passwordField('mcp-token-password')}
            <div className="flex flex-wrap gap-2">
              <button type="submit" className={settingsPrimaryCls} disabled={busy}>{busy ? '產生中…' : '產生'}</button>
              <button type="button" className={settingsGhostCls} onClick={() => { setCreating(false); setPassword(''); setError(''); }}>取消</button>
            </div>
          </form>
        ) : (
          <div className="ra-set-actions"><button type="button" className={settingsBtnCls} disabled={!data.enabled || !canConfirm}
            onClick={() => { setCreating(true); setEnabling(false); setPassword(''); setError(''); }}>產生 token</button></div>
        )}
        {!data.enabled && <p className={settingsHintCls}>開啟服務後才能產生 token。</p>}
      </SettingsGroup>

      <SettingsGroup title="會話互問">
        <SettingRow htmlFor="mcp-max-hops" name="互問跳數上限" hintId="mcp-max-hops-hint"
          hint={`會話透過 MCP 互相轉問最多幾跳，擋住 A、B 互問燒額度。你直接輸入會把計數歸零。${data.maxHopsMin}–${data.maxHopsMax}。`}
          control={<input id="mcp-max-hops" type="number" inputMode="numeric" min={data.maxHopsMin} max={data.maxHopsMax} value={hopsDraft}
            aria-describedby="mcp-max-hops-hint" disabled={busy} onChange={(e) => setHopsDraft(e.target.value)} onBlur={commitHops}
            onKeyDown={(e) => { if (e.key === 'Enter') e.currentTarget.blur(); }} className={`${settingsControlCls} w-20`} />} />
        <SettingRow name="會話失效時自動交接" hint="自動交接要靠 MCP 讀舊會話，所以跟著服務開關。"
          control={<span className="text-sm text-ra-t2">{data.enabled ? '已啟用' : '已停用'}</span>} />
      </SettingsGroup>

      <SettingsGroup title="連線設定">
        {/* 範例分頁和「複製設定」排在同一行，程式碼在下面；按鈕不再單獨掛在區塊底下。 */}
        <div className="ra-set-actions justify-between">
          <div role="tablist" aria-label="連線設定範例" className="ra-set-seg w-fit">
            {MCP_SNIPPET_KINDS.map((k) => (
              <button key={k.id} type="button" role="tab" aria-selected={snippetKind === k.id} onClick={() => setSnippetKind(k.id)}>{k.label}</button>
            ))}
          </div>
          <button type="button" className={settingsBtnCls} onClick={() => copy(mcpConnectSnippet(snippetKind, url, secret?.value), '設定')}>複製設定</button>
        </div>
        <pre className="ra-mono mt-3 overflow-x-auto whitespace-pre rounded-lg border border-ra-line bg-ra-bg px-3 py-2 text-[13px] leading-5 text-ra-t2">{mcpConnectSnippet(snippetKind, url, secret?.value)}</pre>
      </SettingsGroup>

      <p role="status" aria-live="polite" className={error ? 'text-sm text-red-400' : settingsHintCls}>{error}</p>
      {revoking && (
        <ConfirmDialog title={`撤銷「${revoking.name}」？`} description="用這把 token 的 agent 會立刻連不上，無法復原。"
          confirmLabel="撤銷" busyLabel="撤銷中…" onConfirm={revoke} onClose={() => setRevoking(null)} />
      )}
    </div>
  );
}
