const { useState, useEffect, useLayoutEffect, useRef, useCallback, useMemo } = React;

// ── Telegram WebApp 初始化 ────────────────────────────────────────────────────
const tgApp = window.Telegram?.WebApp;
// 判斷是否在 Telegram WebView 裡（即使 initData 暫時為空也算）
const isTMA = !!(tgApp);
const initData = isTMA ? (tgApp.initData || '') : '';
// 有 initData 才走 TG 驗證，否則 fallback 到密碼驗證
const isTelegram = isTMA && initData !== '';

if (isTMA) {
  tgApp.ready();
  tgApp.expand();
  tgApp.disableVerticalSwipes?.();
  const updateContentSafeArea = () => {
    const top = tgApp.contentSafeAreaInset?.top ?? 0;
    document.documentElement.style.setProperty('--tg-content-safe-top', `${top}px`);
  };
  updateContentSafeArea();
  tgApp.onEvent('contentSafeAreaChanged', updateContentSafeArea);
  const updateDesktopFullscreen = () => {
    // ponytail: CSS handles width/input changes; only Telegram desktop fullscreen opts in.
    document.documentElement.dataset.tgDesktopFullscreen = String(
      tgApp.isFullscreen === true && ['tdesktop', 'macos', 'web', 'weba', 'webk'].includes(tgApp.platform)
    );
  };
  updateDesktopFullscreen();
  tgApp.onEvent('fullscreenChanged', updateDesktopFullscreen);
}

/** Web 登入 session token（localStorage；後端仍驗證於伺服器端 store） */
const WEB_SESSION_STORAGE_KEY = 'cc_web_session_token';

// ── 分享（訪客）模式 ──────────────────────────────────────────────────────────
// 網址為 /share/<token> 時進入訪客模式：不走 TG / 密碼登入，只帶 join 後取得的 guest token（X-Share-Token）。
// guest token 存 sessionStorage（關閉分頁即失效），以分享 token 為 key，避免同分頁開不同分享互相覆蓋。
const SHARE_TOKEN_FROM_URL = (() => {
  const m = (window.location.pathname || '').match(/\/share\/([^/]+)\/?$/);
  return m ? decodeURIComponent(m[1]) : '';
})();
const isGuestMode = SHARE_TOKEN_FROM_URL !== '';
const GUEST_STORAGE_KEY = `cc_guest_v1:${SHARE_TOKEN_FROM_URL}`;

/** 取得已儲存的訪客資料 { guest_token, nickname, role, mode, ... }；沒有回 null。 */
function readGuestAuth() {
  try {
    const raw = sessionStorage.getItem(GUEST_STORAGE_KEY);
    const v = raw ? JSON.parse(raw) : null;
    return v && v.guest_token ? v : null;
  } catch (_) {
    return null;
  }
}
function saveGuestAuth(payload) {
  try { sessionStorage.setItem(GUEST_STORAGE_KEY, JSON.stringify(payload)); } catch (_) {}
}
function clearGuestAuth() {
  try { sessionStorage.removeItem(GUEST_STORAGE_KEY); } catch (_) {}
}
function guestTokenValue() {
  const a = readGuestAuth();
  return a ? a.guest_token : '';
}

/** 訪客的分享已結束（401）時通知 GuestApp 切到「分享已結束」畫面。 */
let onGuestEnded = null;
const registerGuestEndedHandler = (fn) => { onGuestEnded = fn; };

/** 桌面版側欄寬度（localStorage，px；與原 max-w-[48vw] 上限一致） */
const SIDEBAR_WIDTH_STORAGE_KEY = 'cc_sidebar_width_px';
const SIDEBAR_WIDTH_DEFAULT = 280;
const SIDEBAR_WIDTH_MIN = 260;
/** 收合後的 icon rail 寬度（px） */
const SIDEBAR_RAIL_WIDTH = 56;

/**
 * 外觀設定（Settings 彈窗）：Markdown 顏色 + 自訂 CSS + 左上角名稱與分頁標題。
 * localStorage（cc_appearance_v1）當快取；伺服器 SQLite 為準（GET/PUT /settings/appearance）。
 */
const APPEARANCE_STORAGE_KEY = 'cc_appearance_v1';
const APPEARANCE_DEFAULTS = {
  headingColor: 'oklch(0.78 0.15 65)',
  boldColor: 'oklch(0.72 0.07 145)',
  codeColor: 'oklch(0.63 0.12 275)',
  customCss: '', appName: '', tabTitle: '', // 後兩個見 hooks/appTitles.js
};
const APPEARANCE_CHANGED_EVENT = 'miniapp:appearance-changed';
const APPEARANCE_CSS_VAR = {
  headingColor: '--md-heading-color',
  boldColor: '--md-bold-color',
  codeColor: '--md-code-color',
};

function appearanceFromPayload(data) {
  if (!data || typeof data !== 'object') return { ...APPEARANCE_DEFAULTS };
  const { stored: _stored, ...rest } = data;
  return { ...APPEARANCE_DEFAULTS, ...rest };
}

function hasLocalAppearance() {
  try {
    return localStorage.getItem(APPEARANCE_STORAGE_KEY) != null;
  } catch (_) {
    return false;
  }
}

function readStoredAppearance() {
  try {
    const raw = localStorage.getItem(APPEARANCE_STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw);
      if (parsed && typeof parsed === 'object') return { ...APPEARANCE_DEFAULTS, ...parsed };
    }
  } catch (_) {}
  return { ...APPEARANCE_DEFAULTS };
}

function saveStoredAppearance(appearance) {
  try {
    const { stored: _stored, ...rest } = appearance || {};
    localStorage.setItem(APPEARANCE_STORAGE_KEY, JSON.stringify({ ...APPEARANCE_DEFAULTS, ...rest }));
  } catch (_) {}
}

/** 主題偏好（每裝置 localStorage；不進伺服器）。 */
const THEME_KEY = 'cc_theme_v1';
const THEME_PREFS = new Set(['system', 'dark', 'light']);

function resolveTheme(pref, prefersDark) {
  if (pref === 'light') return 'light';
  if (pref === 'system' && prefersDark === false) return 'light';
  return 'dark';
}

function readThemePref() {
  try {
    const raw = localStorage.getItem(THEME_KEY);
    return THEME_PREFS.has(raw) ? raw : 'dark';
  } catch (_) {
    return 'dark';
  }
}

function getPrefersDark() {
  const tgScheme = telegramColorScheme(); // 在 Telegram 裡跟 Telegram 的深淺色走（見 telegramTheme.js）
  if (tgScheme) return tgScheme === 'dark';
  try {
    if (typeof window.matchMedia !== 'function') return null;
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  } catch (_) {
    return null;
  }
}

let lastEffectiveTheme = null;

function syncHighlightThemeStyles(theme) {
  const darkLink = document.getElementById('hljs-theme-dark');
  const lightLink = document.getElementById('hljs-theme-light');
  if (darkLink) darkLink.disabled = theme === 'light';
  if (lightLink) lightLink.disabled = theme === 'dark';
}

function applyTheme() {
  const root = typeof document !== 'undefined' ? document.documentElement : null;
  if (!root || !root.dataset) return;
  const pref = readThemePref();
  const theme = resolveTheme(pref, getPrefersDark());
  root.dataset.theme = theme;
  syncHighlightThemeStyles(theme);
  syncTelegramChrome();

  if (theme !== lastEffectiveTheme) {
    lastEffectiveTheme = theme;
    try {
      window.dispatchEvent(new CustomEvent('ra-theme-change', { detail: { theme } }));
    } catch (_) {}
  }
}

function setThemePref(pref) {
  const next = THEME_PREFS.has(pref) ? pref : 'dark';
  try {
    localStorage.setItem(THEME_KEY, next);
  } catch (_) {}
  applyTheme();
}

// head inline 已同步 data-theme；此處補 hljs、ra-theme-change 與 OS 跟隨（system）監聽。
try {
  if (typeof window !== 'undefined' && typeof window.matchMedia === 'function') {
    window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
      if (readThemePref() === 'system') applyTheme();
    });
  }
} catch (_) {}
if (typeof document !== 'undefined' && document.documentElement) {
  applyTheme();
}

/** 對話文字大小（px）：每個裝置各自的偏好，只存 localStorage、不進伺服器。 */
const CHAT_FS_KEY = 'cc_chat_fs_v1';
const CHAT_FS_DEFAULT = 14;
const CHAT_FS_MIN = 12;
const CHAT_FS_MAX = 22;

function readChatFontSize() {
  try {
    const n = parseInt(localStorage.getItem(CHAT_FS_KEY), 10);
    if (n >= CHAT_FS_MIN && n <= CHAT_FS_MAX) return n;
  } catch (_) {}
  return CHAT_FS_DEFAULT;
}

/** 套用並存檔；等於預設值時移除，回到「沒設定過」的狀態。 */
function setChatFontSize(px) {
  const n = Math.min(CHAT_FS_MAX, Math.max(CHAT_FS_MIN, Math.round(px)));
  const root = document.documentElement.style;
  try {
    if (n === CHAT_FS_DEFAULT) localStorage.removeItem(CHAT_FS_KEY);
    else localStorage.setItem(CHAT_FS_KEY, String(n));
  } catch (_) {}
  if (n === CHAT_FS_DEFAULT) root.removeProperty('--ra-chat-fs');
  else root.setProperty('--ra-chat-fs', n + 'px');
  return n;
}

/** 把外觀設定套到頁面：CSS 變數 + 自訂 CSS <style> 標籤內容。App mount 時與 Settings 儲存後都要呼叫。 */
function applyAppearance(appearance) {
  const a = { ...APPEARANCE_DEFAULTS, ...(appearance || {}) };
  const root = document.documentElement.style;
  for (const key of Object.keys(APPEARANCE_CSS_VAR)) {
    const cssVar = APPEARANCE_CSS_VAR[key];
    const val = a[key];
    const def = APPEARANCE_DEFAULTS[key];
    if (val != null && val !== '' && val !== def) {
      root.setProperty(cssVar, val);
    } else {
      root.removeProperty(cssVar);
    }
  }
  const styleEl = document.getElementById('ra-custom-css');
  if (styleEl) styleEl.textContent = a.customCss || '';
  window.dispatchEvent(new Event(APPEARANCE_CHANGED_EVENT));
}

/** PUT /settings/appearance；成功回 appearance 物件，失敗 throw Error。 */
async function putAppearance(appearance) {
  const body = {
    headingColor: appearance.headingColor ?? APPEARANCE_DEFAULTS.headingColor,
    boldColor: appearance.boldColor ?? APPEARANCE_DEFAULTS.boldColor,
    codeColor: appearance.codeColor ?? APPEARANCE_DEFAULTS.codeColor,
    customCss: appearance.customCss ?? '',
    appName: (appearance.appName ?? '').trim(), tabTitle: (appearance.tabTitle ?? '').trim(),
  };
  const res = await apiFetch('/settings/appearance', {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) {
    let msg = '伺服器未存到';
    try {
      const j = await res.json();
      if (j && j.error) msg = j.error;
    } catch (_) {}
    throw new Error(msg);
  }
  return appearanceFromPayload(await res.json());
}

// 一般設定（設定彈窗 → 一般頁）：影響伺服器端行為，每次開設定頁直接 GET /settings/general；
// 不做 localStorage 快取（跟 appearance 不同，資料量小、不需離線快取）。
const GENERAL_DEFAULTS = {
  vscodeNoAdmin: false, claudeAutoAllowAsk: false, autoResumeOnQuota: false,
  quotaGuardEnabled: true, quotaGuardPercent: 90, queueDelivery: 'batch',
  replyOptionsDisabled: false, telegramPermissionButtons: false, taskGlobalLimit: 3, taskPerAgentLimit: 2,
};

async function getGeneralSettings() {
  try {
    const res = await apiFetch('/settings/general');
    if (!res.ok) return { ...GENERAL_DEFAULTS };
    const data = await res.json();
    return { ...GENERAL_DEFAULTS, ...(data || {}) };
  } catch (_) {
    return { ...GENERAL_DEFAULTS };
  }
}

/** PUT /settings/general；成功回設定物件，失敗 throw Error。 */
async function putGeneralSettings(general) {
  const payload = {
    vscodeNoAdmin: !!general.vscodeNoAdmin, claudeAutoAllowAsk: !!general.claudeAutoAllowAsk,
    autoResumeOnQuota: !!general.autoResumeOnQuota, quotaGuardEnabled: !!general.quotaGuardEnabled,
    quotaGuardPercent: Number(general.quotaGuardPercent),
    queueDelivery: general.queueDelivery === 'each' ? 'each' : 'batch',
    replyOptionsDisabled: !!general.replyOptionsDisabled,
    telegramPermissionButtons: !!general.telegramPermissionButtons,
  };
  // 只送有改的那個上限；沒在畫面改過的繼續跟 config.yaml，也不會被另一格的超範圍值拖累。
  if (general.saveTaskGlobalLimit) payload.taskGlobalLimit = Number(general.taskGlobalLimit);
  if (general.saveTaskPerAgentLimit) payload.taskPerAgentLimit = Number(general.taskPerAgentLimit);
  const res = await apiFetch('/settings/general', {
    method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload),
  });
  if (!res.ok) {
    let msg = '伺服器未存到';
    try {
      const j = await res.json();
      if (j && j.error) msg = j.error;
    } catch (_) {}
    throw new Error(msg);
  }
  return { ...GENERAL_DEFAULTS, ...(await res.json()) };
}

/**
 * 從伺服器 hydrate 外觀：已存過 → 套用並寫回本機；
 * 從未存過且本機有舊設定 → PUT 一次當種子；失敗維持本機。
 */
async function hydrateAppearanceFromServer() {
  try {
    const res = await apiFetch('/settings/appearance');
    if (!res.ok) return;
    const data = await res.json();
    if (data && data.stored) {
      const appearance = appearanceFromPayload(data);
      saveStoredAppearance(appearance);
      applyAppearance(appearance);
      return;
    }
    if (hasLocalAppearance()) {
      const local = readStoredAppearance();
      const saved = await putAppearance(local);
      saveStoredAppearance(saved);
      applyAppearance(saved);
    }
  } catch (_) {}
}

function readStoredSidebarWidthPx() {
  try {
    const raw = localStorage.getItem(SIDEBAR_WIDTH_STORAGE_KEY);
    const n = parseInt(raw, 10);
    if (Number.isFinite(n) && n > 0) return n;
  } catch (_) {}
  return SIDEBAR_WIDTH_DEFAULT;
}

/** Session 列表「依工作目錄分組」開關（localStorage） */
const SESSION_LIST_GROUP_BY_DIR_KEY = 'cc_session_list_group_by_dir';

function readStoredGroupByDir() {
  try {
    const raw = localStorage.getItem(SESSION_LIST_GROUP_BY_DIR_KEY);
    if (raw === '1' || raw === 'true') return true;
    if (raw === '0' || raw === 'false') return false;
  } catch (_) {}
  return true; /* RemoteAgent 設計預設依目錄分組 */
}

function clampSidebarWidthPx(w) {
  const max = Math.max(SIDEBAR_WIDTH_MIN, Math.floor(window.innerWidth * 0.48));
  return Math.min(Math.max(Math.round(w), SIDEBAR_WIDTH_MIN), max);
}

function sidebarWidthMaxPx() {
  return Math.max(SIDEBAR_WIDTH_MIN, Math.floor(window.innerWidth * 0.48));
}

/** 桌面版側欄收合狀態（localStorage） */
const SIDEBAR_COLLAPSED_KEY = 'cc_sidebar_collapsed';

function readStoredSidebarCollapsed() {
  try {
    return localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1';
  } catch (_) {
    return false;
  }
}

/**
 * 正規化 API base path：無結尾 /；根為 ''；一律以 / 開頭（非空時）。
 */
function normalizeApiBasePath(raw) {
  if (raw == null) return null;
  let b = String(raw).trim();
  if (b === '' || b === '/') return '';
  b = b.replace(/\/+$/, '');
  if (!b.startsWith('/')) b = `/${b}`;
  return b;
}

/**
 * 可選覆寫：反代若無法由網址自動對齊 API 節點時使用。
 * - <meta name="cc-api-base" content="/myapp">（需在 bundle 執行前存在於 DOM）
 * - 或於任何 script 以前：window.__CC_API_BASE__ = '/myapp'
 */
function readApiBaseOverride() {
  try {
    const el = document.querySelector('meta[name="cc-api-base"]');
    if (el) {
      const c = el.getAttribute('content');
      if (c != null && String(c).trim() !== '') {
        return normalizeApiBasePath(c);
      }
    }
  } catch (_) {}
  if (typeof window.__CC_API_BASE__ === 'string' && window.__CC_API_BASE__.trim() !== '') {
    return normalizeApiBasePath(window.__CC_API_BASE__);
  }
  return null;
}

/**
 * 與 Go Fiber 同掛一條反代前綴時：目前 index 所在目錄為 API 前綴。
 * 若在 …/Nexus/、…/Focus/、…/Enterprise/、…/RemoteAgent/、…/v1/ 測試主題底下，再剝除該目錄，與同層主介面共用前綴。
 */
function inferApiBaseFromPathname() {
  let p = window.location.pathname || '/';
  if (/\/[^/]+\.html$/i.test(p)) {
    p = p.replace(/\/[^/]+\.html$/i, '');
  }
  p = p.replace(/\/+$/, '');
  // 分享連結 /<前綴>/share/<token>：API 前綴是 /share/<token> 之前的部分。
  p = p.replace(/\/share\/[^/]+$/i, '');
  p = p.replace(/\/nexus$/i, '').replace(/\/focus$/i, '').replace(/\/enterprise$/i, '').replace(/\/remoteagent$/i, '').replace(/\/v1$/i, '');
  p = p.replace(/\/+$/, '');
  if (p === '' || p === '/') return '';
  return p;
}

function getSpaBasePath() {
  const over = readApiBaseOverride();
  if (over !== null) return over;
  return inferApiBaseFromPathname();
}

/** API 路徑（必須以 / 開頭）加上 base，供反代剝離前綴時瀏覽器仍打對外完整路徑。 */
function appPath(path) {
  const rel = path.startsWith('/') ? path : `/${path}`;
  const base = getSpaBasePath();
  if (!base) return rel;
  return `${base}${rel}`;
}

function resolveApiUrl(url) {
  if (/^https?:\/\//i.test(url)) return url;
  if (url.startsWith('/')) return appPath(url);
  return url;
}

console.log(
  '[init] isTMA:', isTMA,
  'isTelegram:', isTelegram,
  'initData len:', initData.length,
  'protocol:', location.protocol,
  'spaBase:', getSpaBasePath() || '(root)',
);

// Web session 過期時統一登出（僅 Web 密碼登入，TMA 不受影響）
let onSessionExpired = null;
const registerSessionExpiredHandler = (fn) => { onSessionExpired = fn; };
let onAppLocked = null; const registerAppLockedHandler = (fn) => { onAppLocked = fn; }; // App 鎖定：API 回 423 時蓋上鎖定畫面

const clearWebSession = () => {
  try {
    const t = localStorage.getItem(WEB_SESSION_STORAGE_KEY);
    localStorage.removeItem(WEB_SESSION_STORAGE_KEY);
    if (t) {
      fetch(resolveApiUrl('/auth/logout'), {
        method: 'POST',
        headers: { Authorization: `Bearer ${t}` },
      }).catch(() => {});
    }
  } catch (_) {}
  onSessionExpired?.();
};

const handleUnauthorized = (res) => {
  if (!isGuestMode && res.status === 423) { onAppLocked?.(); return true; }
  if (isGuestMode) {
    // 訪客：401 代表分享已結束／撤銷／到期。不可呼叫 clearWebSession（那是擁有者的登入）。
    if (res.status === 401) {
      onGuestEnded?.();
      return true;
    }
    return false;
  }
  if (!isTelegram && res.status === 401) {
    clearWebSession();
    return true;
  }
  return false;
};

// 逾時也涵蓋回應本文；不能在收到 headers 時就取消 timer。
function fetchWithTimeout(url, { timeoutMs = 15000, ...opts } = {}) {
  const controller = new AbortController();
  const abort = () => {
    clearTimeout(timer);
    cleanup();
    controller.abort(opts.signal.reason);
  };
  const cleanup = () => opts.signal?.removeEventListener('abort', abort);
  const timer = timeoutMs > 0 ? setTimeout(() => {
    controller.abort(new Error('連線逾時，請稍後再試'));
    cleanup();
  }, timeoutMs) : null;
  if (opts.signal?.aborted) abort();
  else opts.signal?.addEventListener('abort', abort, { once: true });
  return fetch(url, { ...opts, signal: controller.signal }).catch((err) => {
    clearTimeout(timer);
    cleanup();
    throw err;
  });
}

// Session storage also works inside Telegram Web's third-party iframe.
const TELEGRAM_SESSION_KEY = 'cc_tg_session:' + (tgApp?.initDataUnsafe?.user?.id || 'default');
let telegramSessionToken = (() => { try { return isTelegram ? sessionStorage.getItem(TELEGRAM_SESSION_KEY) || '' : ''; } catch { return ''; } })();
let telegramAuthPromise = null;
let telegramAuthEnded = false;
function ensureTelegramSession(invalidToken) {
  if (invalidToken && telegramSessionToken === invalidToken) {
    telegramSessionToken = '';
    try { sessionStorage.removeItem(TELEGRAM_SESSION_KEY); } catch {}
  }
  if (telegramSessionToken) return Promise.resolve(telegramSessionToken);
  if (telegramAuthEnded) return Promise.reject(new Error('登入已失效，請重新開啟 Mini App；草稿會保留'));
  if (!telegramAuthPromise) {
    telegramAuthPromise = fetchWithTimeout(resolveApiUrl('/auth/telegram'), {
      method: 'POST', headers: { 'X-Telegram-Init-Data': initData },
    }).then(async res => {
      if (res.status === 401 || res.status === 403) {
        telegramAuthEnded = true;
        onSessionExpired?.();
        throw new Error('登入已失效，請重新開啟 Mini App；草稿會保留');
      }
      if (!res.ok) throw new Error('暫時無法連線，請稍後重試');
      const data = await res.json();
      if (!data.token) throw new Error('無法建立登入，請稍後重試');
      telegramSessionToken = data.token; if (data.locked) queueMicrotask(() => onAppLocked?.());
      try { sessionStorage.setItem(TELEGRAM_SESSION_KEY, data.token); } catch {}
      return data.token;
    }).finally(() => { telegramAuthPromise = null; });
  }
  return telegramAuthPromise;
}

// 統一 fetch：TMA 帶 initData；Web 帶 Bearer（localStorage），舊版仍相容後端 Cookie
const apiFetch = async (url, opts = {}) => {
  const headers = { ...(opts.headers || {}) };
  if (isGuestMode) {
    // 訪客只帶 guest token，不帶 TG initData 或擁有者的 Bearer。
    const gt = guestTokenValue();
    if (gt) headers['X-Share-Token'] = gt;
  } else if (isTelegram) {
    headers['Authorization'] = 'Bearer ' + await ensureTelegramSession();
  } else {
    try {
      const t = localStorage.getItem(WEB_SESSION_STORAGE_KEY);
      if (t) headers['Authorization'] = `Bearer ${t}`;
    } catch (_) {}
  }
  let res = await fetchWithTimeout(resolveApiUrl(url), { ...opts, headers });
  if (isTelegram && !isGuestMode && res.status === 401) {
    const oldToken = headers.Authorization.slice(7);
    headers.Authorization = 'Bearer ' + await ensureTelegramSession(oldToken);
    res = await fetchWithTimeout(resolveApiUrl(url), { ...opts, headers });
  }
  handleUnauthorized(res);
  return res;
};

// 只有成功持久化才清登入；403 的錯目前密碼可留在表單重試。
async function changeWebPassword(current, next) {
  const res = await apiFetch('/auth/password', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ current_password: current, new_password: next }),
  });
  const data = await res.json();
  if (!res.ok) {
    const error = new Error(data.error || '密碼未儲存，請稍後重試');
    error.code = data.code;
    throw error;
  }
  clearWebSession();
}

// WebSocket：同源 ws/wss；TMA 用 query initData；Web 用 query token（瀏覽器無法自訂 WS Header）
const wsBaseURL = (path) => {
  const proto = location.protocol === 'https:' ? 'wss' : 'ws';
  let url = `${proto}://${location.host}${appPath(path)}`;
  const sep = (u) => (u.includes('?') ? '&' : '?');
  if (isGuestMode) {
    const gt = guestTokenValue();
    return gt ? `${url}${sep(url)}share=${encodeURIComponent(gt)}` : url;
  }
  if (isTelegram) {
    return `${url}${sep(url)}token=${encodeURIComponent(telegramSessionToken)}`;
  }
  try {
    const t = localStorage.getItem(WEB_SESSION_STORAGE_KEY);
    if (t) return `${url}${sep(url)}token=${encodeURIComponent(t)}`;
  } catch (_) {}
  return url;
};
let socketMessageLimit = 16 * 1024 * 1024;
function socketPayloadError(obj) {
  const json = JSON.stringify(obj);
  if (json.length * 3 <= socketMessageLimit || new TextEncoder().encode(json).byteLength <= socketMessageLimit) return '';
  return `訊息超過 ${Math.round(socketMessageLimit / 1024 / 1024)} MiB，請分段或改用附件；草稿已保留`;
}
const wsURL = (sessionId, { historyLimit = 100, syncMessages = true } = {}) => {
  const query = syncMessages ? `history_limit=${historyLimit}` : 'sync_messages=0';
  return wsBaseURL(`/sessions/${sessionId}/ws?${query}`);
};
/** 全域事件頻道：session 列表有變動時伺服器會推 sessions_changed */
const eventsWsURL = () => wsBaseURL('/events');

// marked v5+ 已移除同步 `highlight` option（改走 extension/後處理），此 setOptions 的 highlight
// 已對新版 CDN marked 無效果；改在 parseMarkdown 輸出後手動跑 hljs（見下方）。
marked.setOptions({
  breaks: true,
});

// agent 回覆的連結一律新分頁開啟，避免點擊後導離聊天室；rel 防止 tab-nabbing。
marked.use({
  renderer: {
    link({ href, title, tokens }) {
      const text = this.parser.parseInline(tokens);
      const titleAttr = title ? ` title="${title}"` : '';
      return `<a href="${href}"${titleAttr} target="_blank" rel="noopener noreferrer">${text}</a>`;
    },
  },
});

// Cache independently sanitized blocks, never unfinished HTML fragments.
const markdownBlocks = new Map();
let markdownCacheBytes = 0;
let markdownLinks = "";
function parseMarkdown(text, options) {
  const isStreaming = Boolean(options?.streaming || options === true);
  const taskMarkers = Boolean(options?.taskMarkers);
  const withTaskMarkers = (html) => taskMarkers ? html.replace(/<input (checked="" )?disabled="" type="checkbox">/g,
    (_, checked) => checked ? '<span title="已完成">☑</span>' : '<span title="待完成">☐</span>') : html;
  if (!marked.lexer || !marked.parser) return renderMarkdownHTML(withTaskMarkers(marked.parse(text)), isStreaming);
  const tokens = marked.lexer(text);
  const links = JSON.stringify(tokens.links || {});
  if (links !== markdownLinks) { markdownBlocks.clear(); markdownCacheBytes = 0; markdownLinks = links; }
  return tokens.map(token => {
    if (token.type === 'space' || token.type === 'def') return '';
    const key = String(isStreaming) + String(taskMarkers) + token.type + '\0' + token.raw;
    if (markdownBlocks.has(key)) return markdownBlocks.get(key);
    const block = [token]; block.links = tokens.links;
    let rendered;
    if (token.type === 'code') {
      const lang = /^[\w+-]+$/.test(token.lang || '') ? token.lang : 'text';
      const escaped = token.text.replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
      rendered = renderMarkdownHTML(`<pre><code class="language-${lang}">${escaped}</code></pre>`, isStreaming, true);
    } else {
      const html = withTaskMarkers(marked.parser(block));
      rendered = /<style\b|<svg\b|\sstyle\s*=/i.test(html)
        ? `<ra-html data-html-b64="${btoa(unescape(encodeURIComponent(html)))}"></ra-html>`
        : renderMarkdownHTML(html, isStreaming);
    }
    const bytes = (key.length + rendered.length) * 2;
    if (bytes < 4 * 1024 * 1024) {
      while (markdownBlocks.size && (markdownCacheBytes + bytes > 4 * 1024 * 1024 || markdownBlocks.size >= 10000)) {
        const [oldKey, value] = markdownBlocks.entries().next().value;
        markdownCacheBytes -= (oldKey.length + value.length) * 2;
        markdownBlocks.delete(oldKey);
      }
      markdownBlocks.set(key, rendered); markdownCacheBytes += bytes;
    }
    return rendered;
  }).join('');
}

function renderMarkdownHTML(html, isStreaming, trustedCode = false) {
  const rendered = html
    .replace(/<table>/g, '<div class="table-wrap"><table>')
    .replace(/<\/table>/g, '</table></div>')
    // <pre><code class="language-xxx">raw text</code></pre> → 用 hljs 上色 + 提升 data-lang 到 <pre> + 加複製按鈕。
    .replace(/<pre><code class="language-([\w+-]+)">([\s\S]*?)<\/code><\/pre>/g, (m, lang, inner) => {
      const raw = inner.replace(/&amp;/g, '&').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&#39;/g, "'");
      if (lang === 'mermaid') {
        const b64 = btoa(unescape(encodeURIComponent(raw)));
        return `<ra-mermaid data-code-b64="${b64}" data-streaming="${isStreaming ? 'true' : 'false'}"></ra-mermaid>`;
      }
      let out = inner;
      try {
        if (!isStreaming) out = hljs.getLanguage(lang) ? hljs.highlight(raw, { language: lang }).value : hljs.highlightAuto(raw).value;
      } catch (_) {
        out = inner; // 高亮失敗時保留原輸出，不讓整段訊息渲染中斷。
      }
      // 原始文字以 base64 存進 data 屬性，避免複製鍵讀取時再度處理 HTML entity escape。
      const b64 = btoa(unescape(encodeURIComponent(raw)));
      const copyBtn = `<button type="button" class="code-copy-btn" data-copy-b64="${b64}" aria-label="複製程式碼" title="複製">`
        + `<svg class="icon-copy" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/></svg>`
        + `<svg class="icon-check" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" stroke-width="2" style="display:none"><path d="M20 6 9 17l-5-5"/></svg>`
        + `</button>`;
      return `<pre data-lang="${lang}">${copyBtn}<code class="language-${lang} hljs">${out}</code></pre>`;
    })
    // agent 傳回的圖片（如截圖）先縮成縮圖，點擊由 ChatView 的 handleProseClick 開燈箱放大。
    .replace(/<img /g, '<img class="chat-img" loading="lazy" ');
  if (trustedCode && isStreaming) return rendered; // Only escaped code and our own literal controls.
  return DOMPurify.sanitize(rendered, {
    USE_PROFILES: { html: true, svg: true },
    FORBID_TAGS: ['style', 'form', 'input', 'textarea', 'select'],
    FORBID_ATTR: ['style'],
    ADD_ATTR: ['target'],
    CUSTOM_ELEMENT_HANDLING: { tagNameCheck: /^ra-(?:mermaid|html)$/ },
  });
}

/** 顯示用：permission_mode 值 → 中文標籤。包含 Claude/Cursor 與 Gemini 兩套值。 */
const PERM_MODE_LABEL = {
  default: '預設',
  acceptEdits: '自動編輯',
  auto: '自動審查',
  bypassPermissions: '⚠️ 跳過授權',
  auto_edit: '自動編輯',
  yolo: '⚠️ YOLO（全自動）',
  plan: '規劃模式',
};

const AGENT_LABEL = { claude: 'Claude', cursor: 'Cursor', codex: 'Codex', antigravity: 'Antigravity', kiro: 'Kiro', kiroacp: 'Kiro ACP', telegram: 'Telegram' };

/** 聊天室頂欄狀態角標：中文短標（避免與權限列搶注意力） */
const SESSION_STATE_LABEL = {
  IDLE: '待命',
  THINKING: '思考中',
  STREAMING: '輸出中',
  AWAITING_CONFIRM: '待授權',
  AWAITING_INPUT: '待回答',
  SHELL_IDLE: '待命',
  SHELL_AWAITING_APPROVAL: '等待確認',
  SHELL_RUNNING: '執行中',
  AWAITING_SHELL_CONFIRM: '待確認 Shell',
  SHELL_EXEC: 'Shell 執行中',
};

function useMediaQuery(query) {
  const [matches, setMatches] = useState(() =>
    typeof window !== 'undefined' ? window.matchMedia(query).matches : false
  );
  useEffect(() => {
    if (typeof window === 'undefined') return undefined;
    const mq = window.matchMedia(query);
    const onChange = () => setMatches(mq.matches);
    mq.addEventListener('change', onChange);
    onChange();
    return () => mq.removeEventListener('change', onChange);
  }, [query]);
  return matches;
}

/**
 * 伺服器全域設定（GET /config）：包含 shell_enabled 與建置版本、Git SHA。
 * 模組層快取單一 promise，避免每個用到的元件各 fetch 一次。
 */
let _serverConfigPromise = null;
function fetchServerConfig() {
  if (!_serverConfigPromise) {
    // 訪客沒有 /config 的存取權（也不該看到伺服器本機功能）。
    if (isGuestMode) return Promise.resolve({});
    _serverConfigPromise = apiFetch('/config')
      .then((res) => (res.ok ? res.json() : {}))
      .catch(() => ({}));
  }
  return _serverConfigPromise;
}

function formatKiroCreditUsed(displayText) {
  const pct = String(displayText).match(/Credits\s+([\d.]+)\s*%/);
  const frac = String(displayText).match(/\(([\d.]+)\s*\/\s*([\d.]+)\)/);
  if (!pct && !frac) return '';
  const fmt = (n) => (Math.abs(n - Math.round(n)) < 0.05 ? String(Math.round(n)) : n.toFixed(1));
  if (pct && frac) return pct[1] + '% (' + fmt(parseFloat(frac[1])) + '/' + fmt(parseFloat(frac[2])) + ')';
  if (pct) return pct[1] + '%';
  return fmt(parseFloat(frac[1])) + '/' + fmt(parseFloat(frac[2]));
}

function formatQuotaCompact(displayText, agentType) {
  if (!displayText || displayText === '—') return '';
  if (['antigravity', 'gemini'].includes(String(agentType || '').toLowerCase())) {
    // ponytail: 精簡徽章顯示最高使用率，各組明細沿用展開頂欄與 tooltip。
    const percents = String(displayText).match(/\d+(?:\.\d+)?\s*%/g);
    if (percents) return Math.max(...percents.map((pct) => parseFloat(pct))) + '%';
  }
  if (String(agentType || '').toLowerCase() === 'kiro' || String(agentType || '').toLowerCase() === 'kiroacp') {
    const kiro = formatKiroCreditUsed(displayText);
    if (kiro) return kiro;
  }
  const first = String(displayText).split(' · ')[0].trim();
  if (first.length <= 11) return first;
  const m = first.match(/(\d+(?:\.\d+)?)\s*%/);
  return m ? m[0] : first.slice(0, 10) + '…';
}

function permModeLabelFor(agentType, value) {
  const hit = permModeOptionsFor(agentType).find((o) => o.value === value);
  return hit ? hit.label : value;
}

function permModeIsDanger(value) {
  return value === 'bypassPermissions' || value === 'yolo';
}

function sessionStateChipClass(state) {
  // 與 session 列表下方方塊 badge 同構：無邊框、軟底色
  if (state === 'IDLE' || state === 'SHELL_IDLE') return 'bg-[oklch(0.7_0.15_155_/16%)] text-ra-ok';
  if (state === 'THINKING') return 'bg-violet-500/20 text-violet-300';
  if (state === 'STREAMING') return 'bg-sky-500/20 text-sky-200';
  if (state === 'SHELL_EXEC' || state === 'SHELL_RUNNING') return 'bg-amber-500/20 text-ra-warn';
  if (state === 'AWAITING_SHELL_CONFIRM' || state === 'SHELL_AWAITING_APPROVAL' || state === 'AWAITING_CONFIRM' || state === 'AWAITING_INPUT') return 'bg-orange-500/20 text-orange-200';
  return 'bg-amber-500/20 text-ra-warn';
}

/**
 * 將選取的純文字格式化為 Markdown 引用區塊（> ...\n\n）。
 * 空白文字回傳空字串；多行文字每一行前綴 `> `（空行則為 `>`）。
 */
function formatMarkdownQuote(text) {
  if (!text || typeof text !== 'string') return '';
  const trimmed = text.trim();
  if (!trimmed) return '';
  const lines = trimmed.split(/\r?\n/);
  const quoted = lines.map((line) => (line.length > 0 ? `> ${line}` : '>')).join('\n');
  return `${quoted}\n\n`;
}

/**
 * 將格式化好的引言文字注入現有草稿：
 * 若現有草稿為空，直接回傳引言；若已有草稿，以換行連接後附加引言。
 */
function injectMarkdownQuote(existingDraft, quoteText) {
  const q = formatMarkdownQuote(quoteText);
  if (!q) return existingDraft || '';
  const draft = typeof existingDraft === 'string' ? existingDraft : '';
  if (!draft.trim()) return q;
  const separator = draft.endsWith('\n\n') ? '' : draft.endsWith('\n') ? '\n' : '\n\n';
  return `${draft}${separator}${q}`;
}

