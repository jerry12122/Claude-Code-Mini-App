// 設定 → 一般：Windows 桌面版開機自動啟動。404 不顯示；讀取失敗顯示錯誤，不假裝是關。
// 必須在 GeneralSettings.js 之前載入。

function DesktopAutostartRow() {
  const [view, setView] = useState(null);
  const [hidden, setHidden] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(true);

  const applyStatus = (status) => {
    setView(desktopAutostartView(status));
    setError('');
  };

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const res = await apiFetch('/desktop-autostart', { cache: 'no-store' });
        if (!alive) return;
        if (desktopAutostartHidden(res.status)) {
          setHidden(true);
          return;
        }
        if (!res.ok) throw new Error(desktopAutostartLoadErrorText());
        applyStatus(await res.json());
      } catch (err) {
        if (alive) setError((err && err.message) || desktopAutostartLoadErrorText());
      } finally {
        if (alive) setBusy(false);
      }
    })();
    return () => { alive = false; };
  }, []);

  const toggle = async (checked) => {
    if (!view || busy) return;
    const enabled = desktopAutostartNextEnabled(view, checked);
    setBusy(true);
    setError('');
    try {
      const res = await apiFetch('/desktop-autostart', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ enabled }),
      });
      const body = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(body.error || '無法更新開機自動啟動');
      applyStatus(body);
    } catch (err) {
      setError((err && err.message) || '無法更新開機自動啟動');
    } finally {
      setBusy(false);
    }
  };

  if (hidden) return null;
  if (error && !view) {
    return (
      <SettingsGroup title="啟動">
        <SettingRow name="開機時自動啟動" hint={error} />
      </SettingsGroup>
    );
  }
  if (!view) return null;

  return (
    <SettingsGroup title="啟動">
      <SettingRow htmlFor="desktop-autostart" name={view.name} hintId="desktop-autostart-hint"
        hint={error || view.hint}
        control={<SettingSwitch id="desktop-autostart" describedBy="desktop-autostart-hint"
          checked={!!view.enabled} disabled={busy}
          onChange={(e) => toggle(e.target.checked)} />} />
    </SettingsGroup>
  );
}
