/**
 * 過場動畫的共用接線（樣式在 index.html 的「過場動畫」段落，全部包在 prefers-reduced-motion: no-preference 裡）。
 *
 * 1. 對話框關閉動畫：多數對話框關閉後立刻被 React 卸載，CSS 來不及播退場。
 *    這裡讓 .ra-dialog／.ra-quick-switcher 的 close() 先加 data-closing 播 120ms 退場，再真的關閉；
 *    Esc 走 cancel 事件，同樣改走這條路。使用者要求減少動畫時直接關閉，行為與原生相同。
 * 2. 第一次互動前不播換頁滑入，避免一開啟 App 畫面就在滑動。
 *    啟用時機是 click／keydown，不是 pointerdown：若按下當下就加上 class，
 *    清單會立刻滑入，按鈕在 pointerup 前移開，這一次 click 落不到按鈕上。
 */
const RA_DIALOG_MOTION_SELECTOR = '.ra-dialog, .ra-quick-switcher';
const RA_DIALOG_EXIT_MS = 120;

function raPrefersReducedMotion() {
  return !!window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
}

function raInstallDialogExitMotion() {
  const proto = typeof HTMLDialogElement !== 'undefined' ? HTMLDialogElement.prototype : null;
  if (!proto || proto.__raExitMotion) return;
  const nativeClose = proto.close;
  proto.__raExitMotion = true;
  proto.close = function close(...args) {
    if (!this.matches(RA_DIALOG_MOTION_SELECTOR)) return nativeClose.apply(this, args);
    if (!this.open || raPrefersReducedMotion() || !this.isConnected) {
      this.removeAttribute('data-closing');
      return nativeClose.apply(this, args);
    }
    if (this.hasAttribute('data-closing')) return undefined;
    this.setAttribute('data-closing', '');
    setTimeout(() => {
      if (!this.hasAttribute('data-closing')) return;
      this.removeAttribute('data-closing');
      nativeClose.apply(this, args);
    }, RA_DIALOG_EXIT_MS);
    return undefined;
  };
  // 退場中又被打開：取消這次退場，讓對話框保持開啟。
  for (const name of ['showModal', 'show']) {
    const native = proto[name];
    proto[name] = function reopen(...args) {
      if (this.matches(RA_DIALOG_MOTION_SELECTOR) && this.hasAttribute('data-closing')) {
        this.removeAttribute('data-closing');
        if (this.open) return undefined;
      }
      return native.apply(this, args);
    };
  }
  // Esc：等對話框自己的 cancel 處理跑完（例如設定頁手機版「返回分類」會 preventDefault），
  // 沒人攔下時才把原生的立即關閉改走上面的退場；已在退場中的再按一次不重複處理。
  document.addEventListener('cancel', (event) => {
    const dialog = event.target;
    if (!(dialog instanceof HTMLDialogElement) || !dialog.matches(RA_DIALOG_MOTION_SELECTOR) || raPrefersReducedMotion()) return;
    dialog.addEventListener('cancel', (e) => {
      if (e.defaultPrevented) return;
      e.preventDefault();
      dialog.close();
    }, { once: true });
  }, true);
}

function raInstallMotionReady() {
  const root = document.documentElement;
  const ready = () => root.classList.add('ra-motion-ready');
  // click 在 pointerup 之後才發生，這一次點擊已經打在原本的按鈕上；之後換頁才播滑入。
  for (const type of ['click', 'keydown']) document.addEventListener(type, ready, { once: true, capture: true });
}

if (typeof document !== 'undefined') {
  raInstallDialogExitMotion();
  raInstallMotionReady();
}
