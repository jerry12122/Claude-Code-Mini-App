// ── 桌面開機自動啟動：狀態 → 設定頁文字 ────────────────────────────────────
// 純函式，不含 React。測試：scripts/desktop-autostart.test.cjs。

const DESKTOP_AUTOSTART_HINT = '登入 Windows 後在背景啟動，縮在系統匣。';

/** 404 表示主機不是桌面版，整列不顯示。 */
function desktopAutostartHidden(httpStatus) {
  return httpStatus === 404;
}

/** 讀取失敗時不要假裝是關。 */
function desktopAutostartLoadErrorText() {
  return '無法讀取開機自動啟動設定';
}

function desktopAutostartView(status) {
  const state = status && status.state ? String(status.state) : 'off';
  const enabled = !!(status && status.enabled);
  let hint = DESKTOP_AUTOSTART_HINT;
  if (state === 'stale') {
    hint = '開機項目指向的程式已移動或不是這一份。再按一次開關會改成目前這一份。';
  } else if (state === 'disabled_by_windows') {
    hint = '已在 Windows 啟動應用程式中停用';
  }
  return {
    state,
    enabled,
    hint,
    name: '開機時自動啟動',
  };
}

/**
 * 開關下一步要送出的 enabled。
 * 路徑失效時開關顯示開，再按一次是改寫成目前這份，不是關掉。
 */
function desktopAutostartNextEnabled(view, checked) {
  if (view && view.state === 'stale') return true;
  return !!checked;
}
