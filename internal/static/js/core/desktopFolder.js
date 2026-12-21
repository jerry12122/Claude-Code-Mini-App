// ── 桌面版：系統資料夾選擇視窗 ────────────────────────────────────────────────
// 桌面視窗（WebView2）的首頁會被注入 window.__desktopFolderPicker（見 internal/folderpick），
// 一般瀏覽器、Telegram 與分享頁沒有，目錄欄位維持手動輸入。

/** 目前頁面能不能開系統的資料夾選擇視窗。 */
function desktopFolderPickerReady() {
  const b = typeof window !== 'undefined' ? window.__desktopFolderPicker : null;
  return !!(b && typeof b.pick === 'function');
}

/**
 * 開系統的資料夾選擇視窗。dir 是視窗一開始停留的位置（不存在時由系統決定）。
 * 回傳 { status: 'picked'|'cancelled'|'busy'|'error'|'unavailable', path }。
 */
function pickDesktopFolder(dir) {
  if (!desktopFolderPickerReady()) return Promise.resolve({ status: 'unavailable', path: '' });
  return Promise.resolve(window.__desktopFolderPicker.pick(typeof dir === 'string' ? dir.trim() : ''))
    .then((r) => ({ status: (r && r.status) || 'error', path: (r && typeof r.path === 'string') ? r.path : '' }))
    .catch(() => ({ status: 'error', path: '' }));
}
