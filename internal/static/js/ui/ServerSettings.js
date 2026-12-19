// 設定 → 伺服器：只讀顯示 config.yaml 裡會開放伺服器權限、或改錯會把自己鎖在外面的設定。
// 要改請改 config.yaml 並重開 miniapp。另外有兩個動作：檢查 agent CLI、重新載入環境變數（Windows）。

function formatBytes(n) {
  if (!n) return '—';
  if (n >= 1 << 20) return `${Math.round(n / (1 << 20))} MB`;
  if (n >= 1 << 10) return `${Math.round(n / (1 << 10))} KB`;
  return `${n} bytes`;
}

function ServerValue({ children }) {
  return <span className="ra-mono min-w-0 select-text break-all text-sm text-ra-t2">{children}</span>;
}

function ServerSettings() {
  const [data, setData] = useState(null);
  const [error, setError] = useState('');
  const [tools, setTools] = useState(null);
  const [checking, setChecking] = useState(false);
  const [reloading, setReloading] = useState(false);
  const [reloadNote, setReloadNote] = useState('');

  useEffect(() => {
    let alive = true;
    apiFetch('/settings/server').then(async (res) => {
      if (!res.ok) throw new Error('讀不到伺服器設定');
      const json = await res.json();
      if (alive) setData(json);
    }).catch((err) => { if (alive) setError(err.message || '讀不到伺服器設定'); });
    return () => { alive = false; };
  }, []);

  if (!data) return <p role="status" className={settingsHintCls}>{error || '載入中…'}</p>;

  const checkCLI = async () => {
    setChecking(true);
    try {
      const res = await apiFetch('/settings/server/cli', { timeoutMs: 30000 });
      if (!res.ok) throw new Error();
      setTools((await res.json()).tools || []);
    } catch (_) { showToast('檢查 CLI 失敗', { error: true }); } finally { setChecking(false); }
  };

  const reloadEnv = async () => {
    setReloading(true); setReloadNote('');
    try {
      const res = await apiFetch('/settings/server/reload-env', { method: 'POST' });
      const json = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(json.error || '重新載入失敗');
      const changed = json.changed || [];
      setReloadNote(changed.length ? `更新了 ${changed.length} 個：${changed.join('、')}。下一則訊息起生效。` : '沒有變動。');
    } catch (err) { setReloadNote(err.message || '重新載入失敗'); } finally { setReloading(false); }
  };

  const list = (items) => (items.length ? items.join('、') : '（沒有）');

  return (
    <div className="ra-set-body">
      {data.noAuth && (
        <p role="alert" className="rounded-lg border border-red-500/40 px-3 py-2 text-sm text-red-400">
          no_auth 開著：任何連得到這台伺服器的人都能操作。只適合已隔離的本機開發，不要接公開網路。
        </p>
      )}
      <p className={settingsHintCls}>這一頁只顯示目前的值。要改請改 config.yaml，再重開 miniapp。</p>

      <SettingsGroup title="存取">
        <SettingRow name="允許網頁密碼登入的 IP" hint="不在範圍內的來源只能用 Telegram 或分享連結。"
          control={<ServerValue>{list(data.allowedCidrs)}</ServerValue>} />
        <SettingRow name="你現在的 IP" hint="伺服器看到的你。改 IP 範圍前先確認這個 IP 在範圍內。"
          control={<ServerValue>{data.yourIp}</ServerValue>} />
        <SettingRow name="信任的代理" hint="只有這些來源送來的轉發標頭會被採信。"
          control={<ServerValue>{list(data.trustedProxies)}</ServerValue>} />
      </SettingsGroup>

      <SettingsGroup title="Telegram">
        <SettingRow name="Bot token" control={<ServerValue>{data.botConfigured ? '已設定' : '未設定'}</ServerValue>} />
        <SettingRow name="個人帳號客戶端" control={<ServerValue>{data.telegramClientEnabled ? '已啟用' : '未啟用'}</ServerValue>} />
      </SettingsGroup>

      <SettingsGroup title="Shell">
        <SettingRow name="直連 Shell" badge={data.shell.enabled ? <SettingBadge tone="danger">開啟</SettingBadge> : null}
          hint="等於在伺服器上執行任意指令，所以只能在 config.yaml 開。"
          control={<ServerValue>{data.shell.enabled ? '開啟' : '關閉'}</ServerValue>} />
        {data.shell.enabled && <>
          <SettingRow sub name="免確認的指令" control={<ServerValue>{list(data.shell.allowedCommands)}</ServerValue>} />
          <SettingRow sub name="逾時" control={<ServerValue>{data.shell.timeout || '—'}</ServerValue>} />
          <SettingRow sub name="輸出上限" control={<ServerValue>{formatBytes(data.shell.maxOutputBytes)}</ServerValue>} />
        </>}
        <SettingRow name="單則訊息上限" control={<ServerValue>{formatBytes(data.maxMessageBytes)}</ServerValue>} />
      </SettingsGroup>

      <SettingsGroup title="Agent CLI">
        <SettingRow name="工作室 PM 的 skill" hint={data.pmSkillFound ? null : '這個資料夾裡找不到 references/pm-core.md。'}
          control={<ServerValue>{data.pmSkillDir || '—'}</ServerValue>} />
        <SettingRow name="各 CLI 的實際路徑" hint="會執行各 CLI 的 --version，數秒內回來。"
          control={<button type="button" className={settingsBtnCls} onClick={checkCLI} disabled={checking}>{checking ? '檢查中…' : '檢查'}</button>} />
        {tools && tools.map((t) => (
          <SettingRow key={t.agent_type} sub name={t.label}
            hint={t.found ? (t.version || '讀不到版本') : `找不到 ${t.command}`}
            control={<ServerValue>{t.found ? t.path : '—'}</ServerValue>} />
        ))}
      </SettingsGroup>

      <SettingsGroup title="環境變數">
        <SettingRow name="重新載入環境變數"
          hint={data.envReloadSupported
            ? '改了系統或使用者的環境變數（例如 MCP 需要的 API key、新裝的 npx）後按這裡，下一則訊息起 agent 就讀得到，不必重開 miniapp。'
            : '這個平台要重開 miniapp 才會讀到新的環境變數。改 MCP 或 skill 的設定檔則不用，下一則訊息就會讀到。'}
          control={data.envReloadSupported
            ? <button type="button" className={settingsBtnCls} onClick={reloadEnv} disabled={reloading}>{reloading ? '載入中…' : '重新載入'}</button>
            : null} />
        {reloadNote && <p role="status" aria-live="polite" className={settingsHintCls}>{reloadNote}</p>}
      </SettingsGroup>
    </div>
  );
}
