/**
 * 「選擇資料夾」按鈕：只在桌面版的視窗出現，按下去開系統的資料夾選擇視窗，選好後交給 onPick。
 * 一般瀏覽器與 Telegram 沒有 bridge，不顯示（欄位維持手動輸入）。
 * bridge 在頁面載入完成後才注入，所以掛載時沒有也會等 desktop-folder-bridge 事件再出現。
 */
function FolderPickButton({ value, onPick, label, className = 'ra-btn', disabled = false }) {
  const [ready, setReady] = useState(desktopFolderPickerReady);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (ready) return undefined;
    const check = () => setReady(desktopFolderPickerReady());
    window.addEventListener('desktop-folder-bridge', check);
    check();
    return () => window.removeEventListener('desktop-folder-bridge', check);
  }, [ready]);

  if (!ready) return null;

  const pick = async () => {
    setBusy(true);
    try {
      const r = await pickDesktopFolder(value);
      if (r.status === 'picked' && r.path) onPick(r.path);
      else if (r.status === 'error') showToast('資料夾選擇視窗打不開，請直接輸入路徑', { error: true, duration: 3000 });
    } finally {
      setBusy(false);
    }
  };

  return (
    <button type="button" onClick={pick} disabled={disabled || busy} className={`${className} shrink-0`}
      aria-label={label ? `${label}：選擇資料夾` : '選擇資料夾'} title="開啟資料夾選擇視窗">
      <RaIcon name="folder" className="w-4 h-4" />
      <span>瀏覽…</span>
    </button>
  );
}
