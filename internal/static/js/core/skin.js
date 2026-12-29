// 介面風格（每裝置 localStorage；不進伺服器）。樣式在 js/skins.css 的 html[data-skin]，深淺色仍由主題決定。
const SKIN_KEY = 'cc_skin_v1';
const SKIN_CHANGED_EVENT = 'miniapp:skin-changed';
const SKINS = new Set(['apple', 'glass']);

/** 目前的風格；index.html 的 head 已在 React 前設好 data-skin。 */
function readSkin() {
  return document.documentElement.dataset.skin || 'default';
}

// 自製主題（plugins/<名稱>/themes/*.json）：以某個風格為底，再蓋上伺服器算好的顏色。
// 整份 CSS 存在本機，index.html 的 head 才能在 React 前先套，不會先閃一下原本的顏色。
const PACK_KEY = 'cc_theme_pack_v1';

function readThemePack() {
  try {
    return JSON.parse(localStorage.getItem(PACK_KEY)) || null;
  } catch (_) {
    return null;
  }
}

/** 設定頁顯示用：正在用自製主題就回它的 id，否則回風格名稱。 */
function readSkinChoice() {
  return readThemePack()?.id || readSkin();
}

function applySkin(skin, pack) {
  const root = document.documentElement;
  if (SKINS.has(skin)) root.dataset.skin = skin;
  else delete root.dataset.skin;
  if (pack) root.dataset.pack = pack.radius ? 'radius' : 'color';
  else delete root.dataset.pack;
  const style = document.getElementById?.('ra-pack-css');
  if (style) style.textContent = pack ? pack.css : '';
  try {
    localStorage.setItem(SKIN_KEY, skin);
    if (pack) localStorage.setItem(PACK_KEY, JSON.stringify(pack));
    else localStorage.removeItem(PACK_KEY);
  } catch (_) {}
  try { window.dispatchEvent(new Event(SKIN_CHANGED_EVENT)); } catch (_) {}
  syncTelegramChrome(); // 底色變了，Telegram 標題列要跟上
}

function setSkin(skin) { applySkin(skin, null); }

function setThemePack({ id, base, radius, css }) { applySkin(base, { id, base, radius, css }); }

/** 讀伺服器上的自製主題。正在用的那個改過就重新套用，被移除就退回它底下的風格；只是檔案寫壞時維持原樣。 */
async function loadThemePacks() {
  const res = await apiFetch('/settings/themes');
  const body = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(body.error || '讀不到自製主題');
  const current = readThemePack();
  if (current) {
    const next = body.themes.find((t) => t.id === current.id);
    if (!next) setSkin(current.base);
    else if (!next.error && (next.css !== current.css || next.base !== current.base)) setThemePack(next);
  }
  return body.themes;
}

// 登入後會從伺服器載入外觀設定，趁這時候順便檢查一次；沒有用自製主題就不多發請求。
try {
  window.addEventListener(APPEARANCE_CHANGED_EVENT, () => {
    if (readThemePack()) loadThemePacks().catch(() => {}); // 離線或沒有權限：先用本機存的
  }, { once: true });
} catch (_) {}
