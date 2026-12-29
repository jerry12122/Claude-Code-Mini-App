/**
 * 桌面版自製標題列。視窗沒有系統外框（cmd/desktop 的 Frameless），最小化、最大化、關閉與縮放都由這裡通知 Go 端。
 * 不放進 React：畫面還沒載入、停在登入頁或前端出錯時，視窗仍要能移動和關閉。
 * Telegram 桌面版同樣是 WebView2，所以不能只看 chrome.webview，要等 Go 端送來 desktop-frame 才啟用；
 * sessionStorage 記住結果，重新整理時不會先閃一下沒有標題列的畫面。
 */
(() => {
  const KEY = 'cc_desktop_frame';
  const EDGE = 5;
  const wv = window.chrome?.webview;
  if (window.top !== window || location.pathname !== '/' || typeof wv?.postMessage !== 'function') return;

  const ICONS = { minimise: 'M5 12h14', maximise: 'M6 6h12v12H6z', close: 'm6 6 12 12M18 6 6 18' };
  const RESTORE = 'M8 8V5h11v11h-3M5 8h11v11H5z';
  const LABELS = { minimise: '最小化', maximise: '最大化', close: '關閉' };
  let bar = null;

  const maximised = () => innerWidth >= screen.availWidth && innerHeight >= screen.availHeight;
  const sync = () => {
    document.documentElement.dataset.desktopFrame = maximised() ? 'max' : '';
    const b = bar?.querySelector('[data-win="maximise"]');
    if (!b) return;
    b.title = maximised() ? '還原' : LABELS.maximise;
    b.setAttribute('aria-label', b.title);
    b.querySelector('path').setAttribute('d', maximised() ? RESTORE : ICONS.maximise);
  };
  const edgeAt = (e) => {
    if (maximised()) return '';
    const v = e.clientY < EDGE ? 'n' : e.clientY >= innerHeight - EDGE ? 's' : '';
    const h = e.clientX < EDGE ? 'w' : e.clientX >= innerWidth - EDGE ? 'e' : '';
    return v + h;
  };
  // 開著對話框時，標題列的按鈕會被瀏覽器停用；用座標判斷，視窗仍可最小化和關閉。
  const buttonAt = (e) => (e.detail === 0 ? e.target.closest?.('[data-win]') : [...bar.querySelectorAll('[data-win]')].find((b) => {
    const r = b.getBoundingClientRect();
    return e.clientX >= r.left && e.clientX < r.right && e.clientY >= r.top && e.clientY < r.bottom;
  }));
  // 哪裡可以拖曳寫在 CSS 的 app-region，但拖曳由這裡發動：WebView2 內建的處理偶爾漏接，實測約四次有一次拉不動。
  const draggable = (el) => {
    for (; el instanceof Element; el = el.parentElement) {
      const region = getComputedStyle(el).getPropertyValue('app-region');
      if (region === 'drag' || region === 'no-drag') return region === 'drag';
    }
    return false;
  };
  const stop = (e) => { e.preventDefault(); e.stopImmediatePropagation(); };

  function start() {
    if (bar || !document.body) return;
    bar = document.createElement('div');
    bar.className = 'ra-frame';
    bar.innerHTML = '<div class="ra-frame-drag"></div><div class="ra-frame-edge"></div><div class="ra-frame-buttons">' + Object.keys(ICONS).map((k) =>
      `<button type="button" data-win="${k}" title="${LABELS[k]}" aria-label="${LABELS[k]}"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${ICONS[k]}"/></svg></button>`).join('') + '</div>';
    document.body.append(bar);
    sync();
    window.addEventListener('resize', sync);
    window.addEventListener('click', (e) => {
      const b = buttonAt(e);
      if (!b) return;
      stop(e);
      wv.postMessage('window:' + b.dataset.win);
    }, true);
    let cursor = '';
    let armed = null; // 按下後真的移動才開始拖，只點一下不會讓視窗黏在游標上
    window.addEventListener('mousemove', (e) => {
      if (armed && !(e.buttons & 1)) armed = null;
      if (armed && (e.screenX !== armed[0] || e.screenY !== armed[1])) { armed = null; stop(e); wv.postMessage('wails:drag'); return; }
      const next = e.buttons ? cursor : edgeAt(e);
      if (next === cursor) return;
      cursor = next;
      if (next) document.documentElement.dataset.resizeEdge = next; else delete document.documentElement.dataset.resizeEdge;
    }, true);
    window.addEventListener('mousedown', (e) => {
      if (e.button !== 0) return;
      const edge = edgeAt(e);
      if (edge) { stop(e); wv.postMessage(`wails:resize:${edge}-resize`); return; }
      if (!draggable(e.target)) return;
      if (e.detail === 2) { stop(e); wv.postMessage('window:maximise'); } else armed = [e.screenX, e.screenY];
    }, true);
  }
  const enable = () => {
    try { sessionStorage.setItem(KEY, '1'); } catch { /* 只是少了重新整理時的記憶 */ }
    if (document.body) start(); else document.addEventListener('DOMContentLoaded', start, { once: true });
  };
  window.addEventListener('desktop-frame', enable);
  try { if (sessionStorage.getItem(KEY)) enable(); } catch { /* 同上 */ }
})();
