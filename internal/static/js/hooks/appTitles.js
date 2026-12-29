// 左上角名稱與瀏覽器分頁標題（設定 → 外觀）。分頁標題＝未讀等提示＋標題，只在這裡組合，兩邊才不會互相蓋掉。
const APP_NAME_DEFAULT = 'MiniApp';
const APP_TITLE_MAX = 60; // 與 internal/db/settings.go 的 maxTitleLen 一致

/** 名稱留空用 MiniApp，分頁標題留空跟名稱一樣；只有空白也算留空。 */
function appTitles(appearance = readStoredAppearance()) {
  const name = String(appearance.appName || '').trim() || APP_NAME_DEFAULT;
  return { name, tab: String(appearance.tabTitle || '').trim() || name };
}

let tabBadge = '';
function renderTabTitle() { document.title = tabBadge + appTitles().tab; }
function setTabBadge(text) { tabBadge = text; renderTabTitle(); }

/** 外觀設定存檔或從伺服器載入後重新執行 onChange。 */
function useAppearanceChanged(onChange) {
  useEffect(() => {
    onChange();
    window.addEventListener(APPEARANCE_CHANGED_EVENT, onChange);
    return () => window.removeEventListener(APPEARANCE_CHANGED_EVENT, onChange);
  }, []);
}

function useAppName() {
  const [name, setName] = useState(() => appTitles().name);
  useAppearanceChanged(() => setName(appTitles().name));
  return name;
}
