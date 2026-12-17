// Telegram 深淺色與標題列顏色。core.js 的 applyTheme 會用到這裡的函式，所以這支要排在 core.js 前面。

/** Telegram 目前的深淺色（'dark' | 'light'），不在 Telegram 裡就回 null。 */
function telegramColorScheme() {
  try {
    const scheme = window.Telegram?.WebApp?.colorScheme;
    return scheme === 'dark' || scheme === 'light' ? scheme : null;
  } catch (_) {
    return null;
  }
}

/** Telegram 上方標題列與背景色換成 App 目前的底色，不會一條白一塊黑。 */
function syncTelegramChrome() {
  const tg = window.Telegram?.WebApp;
  if (!tg || typeof tg.setHeaderColor !== 'function' || typeof document.createElement !== 'function') return;
  try {
    const body = document.body;
    if (!body || typeof getComputedStyle !== 'function') return;
    const css = getComputedStyle(body).backgroundColor;
    if (!css) return;
    // 底色可能是 oklch()；畫到 1x1 canvas 讀回 RGB，轉成 Telegram 要的 #rrggbb。
    const canvas = document.createElement('canvas');
    canvas.width = 1;
    canvas.height = 1;
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    ctx.fillStyle = '#000';
    ctx.fillStyle = css;
    ctx.fillRect(0, 0, 1, 1);
    const [r, g, b, a] = ctx.getImageData(0, 0, 1, 1).data;
    if (a === 0) return;
    const hex = '#' + [r, g, b].map((n) => n.toString(16).padStart(2, '0')).join('');
    tg.setHeaderColor(hex);
    tg.setBackgroundColor?.(hex);
    tg.setBottomBarColor?.(hex);
  } catch (_) {}
}

try {
  // Telegram 切換深淺色時，「跟隨系統」也跟著換，標題列顏色也重新對齊（applyTheme 在 core.js）。
  window.Telegram?.WebApp?.onEvent?.('themeChanged', () => applyTheme());
  if (typeof document !== 'undefined' && document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', syncTelegramChrome, { once: true });
  }
} catch (_) {}
