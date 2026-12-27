// 純 DOM 的使用者回饋工具（toast／複製／觸覺）。不含 React，放在 core 讓 hooks 與呈現層都能向下依賴。
// 原本在 ui/ui-atoms.js，依 docs/spec/frontend-architecture.md 第 2 節移出。

/**
 * 以 document.execCommand('copy') 複製純文字（相容非安全上下文，不使用 navigator.clipboard）。
 */
function copyTextExecCommand(text) {
  const t = text == null ? '' : String(text);
  if (!t) return false;
  const focused = document.activeElement;
  let ta;
  try {
    ta = document.createElement('textarea');
    ta.value = t;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.left = '-9999px';
    ta.style.top = '0';
    // 16px 避免 iOS 聚焦時自動放大；iOS 的 select() 對 textarea 不一定生效，需再補 setSelectionRange。
    ta.style.fontSize = '16px';
    // modal 開著時，它以外的內容是 inert，放在 body 的 textarea 拿不到焦點；execCommand 卻仍回傳 true，什麼都沒複製。
    const hosts = [...document.querySelectorAll('dialog:modal')].reverse().concat(document.body);
    if (!hosts.some((host) => {
      host.appendChild(ta);
      ta.focus({ preventScroll: true });
      return document.activeElement === ta;
    })) return false;
    ta.select();
    ta.setSelectionRange(0, t.length);
    return document.execCommand('copy');
  } catch (e) {
    return false;
  } finally {
    // 在對話框裡複製後把焦點還給按鈕，鍵盤操作才不會掉出原位；頁面上維持原行為，免得手機鍵盤又彈出來。
    const inModal = ta && ta.parentNode && ta.parentNode !== document.body;
    if (ta && ta.parentNode) ta.parentNode.removeChild(ta);
    if (inModal && focused) focused.focus({ preventScroll: true });
  }
}

/**
 * 複製純文字：安全環境（HTTPS／Telegram）優先用 Clipboard API，失敗再退回 execCommand。
 * 回傳 Promise<boolean>。
 */
async function copyText(text) {
  const t = text == null ? '' : String(text);
  if (!t) return false;
  if (navigator.clipboard && window.isSecureContext) {
    try {
      await navigator.clipboard.writeText(t);
      return true;
    } catch (_) { /* 權限被拒或失去手勢，改走 fallback */ }
  }
  return copyTextExecCommand(t);
}

// 畫面上同時存在的 toast，最新的在最後。每則仍是獨立的 popover 元素，只是位置一起排：
// 最新的貼在輸入框上方，舊的往上疊，不會疊在同一個位置。
const liveToasts = [];
const TOAST_GAP = 8;

/** toast 最下緣的位置：聊天輸入框上方 12px；沒有輸入框（會話列表等）時維持原本的 88px 加底部安全區域。 */
function toastBaseBottom() {
  const input = document.querySelector('[data-chat-focused="true"] textarea[data-chat-input]') || document.querySelector('textarea[data-chat-input]');
  const rect = input && input.getClientRects().length ? input.getBoundingClientRect() : null;
  if (!rect || rect.top <= 0 || rect.top >= window.innerHeight) return '88px + env(safe-area-inset-bottom)';
  return `${Math.max(16, Math.round(window.innerHeight - rect.top + 12))}px`;
}

function layoutToasts() {
  const base = toastBaseBottom();
  let stacked = 0;
  for (let i = liveToasts.length - 1; i >= 0; i--) {
    const el = liveToasts[i];
    el.style.bottom = `calc(${base} + ${stacked}px)`;
    stacked += el.offsetHeight + TOAST_GAP;
  }
}

/** 輕量 Toast（不需 Provider）：輸入框上方浮出一行字，預設約 1.6 秒後淡出；連續幾則時往上疊。
 *  action={label,onClick} 會多一顆可點的按鈕（如「復原」），此時 duration 通常要拉長。 */
function showToast(message, { error = false, action = null, duration = 1600 } = {}) {
  const el = document.createElement('div');
  el.setAttribute('role', 'status');
  const reduceMotion = !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  const text = document.createElement('span');
  text.textContent = message;
  el.appendChild(text);
  const dismiss = () => {
    const at = liveToasts.indexOf(el);
    if (at < 0) return;
    liveToasts.splice(at, 1);
    el.style.opacity = '0';
    if (!reduceMotion) el.style.transform = 'translateX(-50%) translateY(8px)';
    layoutToasts();
    setTimeout(() => { if (el.parentNode) el.parentNode.removeChild(el); }, 220);
  };
  if (action) {
    const btn = document.createElement('button');
    btn.type = 'button';
    btn.textContent = action.label;
    Object.assign(btn.style, { marginLeft: '12px', fontWeight: '600', color: 'oklch(0.8 0.12 275)', cursor: 'pointer' });
    btn.onclick = () => { dismiss(); action.onClick(); };
    el.appendChild(btn);
  }
  Object.assign(el.style, {
    position: 'fixed',
    // popover 的 UA 樣式是 inset:0 + margin:auto（置中），要先清掉；bottom 由 layoutToasts() 依疊放順序決定
    inset: 'auto auto auto 50%',
    margin: '0',
    // 出現時從下方 8px 淡入上移（減少動畫時只淡入）
    transform: reduceMotion ? 'translateX(-50%)' : 'translateX(-50%) translateY(8px)',
    maxWidth: '80vw',
    padding: '8px 14px',
    borderRadius: '12px',
    fontSize: '13px',
    lineHeight: '1.3',
    color: error ? 'oklch(0.9 0.08 25)' : 'oklch(0.95 0.01 264)',
    background: error ? 'oklch(0.3 0.1 25 / 0.95)' : 'oklch(0.28 0.02 264 / 0.95)',
    border: '1px solid oklch(0.38 0.02 264)',
    boxShadow: '0 4px 16px rgba(0,0,0,0.4)',
    pointerEvents: action ? 'auto' : 'none',
    opacity: '0',
    transition: reduceMotion ? 'opacity 0.18s' : 'opacity 0.18s, bottom 0.18s, transform 0.18s cubic-bezier(.22, 1, .36, 1)',
  });
  // popover="manual" 讓 toast 進入 top layer，蓋在原生 modal 之上（modern-web-guidance「persistent-toast-notifications」）。
  // 兩個實測過的限制：
  // 1. 必須掛在最上層 modal 底下。掛在 body 時雖然也在 top layer，但 body 已被 modal 設成 inert，動作鈕按不到。
  // 2. 不能只用一般的 fixed 子元素：<dialog> 會成為它的包含區塊並裁切它，toast 落在對話框外就被切掉。
  // modal 關閉時把 toast 移回 body；移動節點會關掉 popover，所以要重新 showPopover()。
  // ponytail: 指南建議 modal 開著時不要顯示 toast；這裡的 toast 多是 modal 內動作的回饋（「已複製連結」），所以仍顯示。
  el.setAttribute('popover', 'manual');
  const show = () => { try { el.showPopover(); } catch (_) { /* 已卸載或不支援 popover：退回一般 fixed 元素 */ } };
  const modals = document.querySelectorAll('dialog:modal');
  const host = modals[modals.length - 1];
  if (host) {
    host.appendChild(el);
    host.addEventListener('close', () => { if (el.parentNode) { document.body.appendChild(el); show(); } }, { once: true });
  } else {
    document.body.appendChild(el);
  }
  show();
  liveToasts.push(el);
  layoutToasts();
  requestAnimationFrame(() => { el.style.opacity = '1'; el.style.transform = 'translateX(-50%)'; });
  setTimeout(dismiss, duration);
}

/** 觸覺回饋：Telegram 內用原生 Haptic，其餘退回 vibrate（iOS Safari 不支援則無動作）。 */
function hapticTap() {
  try {
    const h = window.Telegram?.WebApp?.HapticFeedback;
    if (h && typeof h.impactOccurred === 'function') { h.impactOccurred('medium'); return; }
    if (navigator.vibrate) navigator.vibrate(15);
  } catch (_) { /* 無觸覺裝置，忽略 */ }
}

/** 將垂直滑鼠滾輪轉換為橫向捲動（觸控板原生橫移維持不變）。 */
function handleHorizontalWheelScroll(e, el) {
  if (!el || e.ctrlKey || el.scrollWidth <= el.clientWidth) return false;
  if (Math.abs(e.deltaX) >= Math.abs(e.deltaY)) return false;
  const delta = e.deltaMode === 1 ? e.deltaY * 32 : e.deltaMode === 2 ? e.deltaY * el.clientWidth : e.deltaY;
  el.scrollLeft += delta;
  e.preventDefault();
  return true;
}
