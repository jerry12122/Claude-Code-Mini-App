// 介面風格（每裝置 localStorage；不進伺服器）。樣式在 js/skins.css 的 html[data-skin]，深淺色仍由主題決定。
const SKIN_KEY = 'cc_skin_v1';
const SKIN_CHANGED_EVENT = 'miniapp:skin-changed';
const SKINS = new Set(['apple', 'glass']);

/** 目前的風格；index.html 的 head 已在 React 前設好 data-skin。 */
function readSkin() {
  return document.documentElement.dataset.skin || 'default';
}

function setSkin(skin) {
  const root = document.documentElement;
  if (SKINS.has(skin)) root.dataset.skin = skin;
  else delete root.dataset.skin;
  try {
    localStorage.setItem(SKIN_KEY, skin);
  } catch (_) {}
  try { window.dispatchEvent(new Event(SKIN_CHANGED_EVENT)); } catch (_) {}
  syncTelegramChrome(); // 底色變了，Telegram 標題列要跟上
}
