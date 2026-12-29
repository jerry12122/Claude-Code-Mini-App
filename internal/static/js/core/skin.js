// 介面風格（每裝置 localStorage；不進伺服器）。只換 index.html 裡 html[data-skin] 的變數，深淺色仍由主題決定。
const SKIN_KEY = 'cc_skin_v1';

/** 目前的風格；index.html 的 head 已在 React 前設好 data-skin。 */
function readSkin() {
  return document.documentElement.dataset.skin === 'apple' ? 'apple' : 'default';
}

function setSkin(skin) {
  const root = document.documentElement;
  if (skin === 'apple') root.dataset.skin = 'apple';
  else delete root.dataset.skin;
  try {
    localStorage.setItem(SKIN_KEY, skin);
  } catch (_) {}
  syncTelegramChrome(); // 底色變了，Telegram 標題列要跟上
}
