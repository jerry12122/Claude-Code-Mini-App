// 手機版（窄螢幕）的「上一層」：瀏覽器／手機的返回鍵和 Telegram 左上角的返回鍵，
// 在對話、工作室、新增 Session 畫面都回到上一層，而不是直接離開 App。
//
// 做法：進到清單以外的畫面時推一筆 history（state 帶 miniappNav）；返回鍵把它彈掉時改成回上一層。
// 從畫面上的返回按鈕回到清單時，自己把那筆 history 吃掉，下一次返回才會照常離開。
// 輸入框工具面板（ComposerTools）有自己的 history 與 BackButton 處理，它的 <dialog> 帶 data-own-back，這裡不碰。

let mobileBackPending = false;
let mobileBackPendingTimer = 0;

function consumeMobileBackEntry() {
  mobileBackPending = true;
  clearTimeout(mobileBackPendingTimer);
  // 保險：萬一 popstate 沒來（例如已在第一筆），不要讓旗標卡住。
  mobileBackPendingTimer = setTimeout(() => { mobileBackPending = false; }, 1000);
  history.back();
}

function topOpenDialog() {
  const open = document.querySelectorAll('dialog[open]');
  return open.length ? open[open.length - 1] : null;
}

/** 像按 Esc 一樣關掉對話框（先 cancel，沒被擋才 close）。自己處理返回鍵的對話框不碰。 */
function dismissDialogLikeEscape(dialog) {
  if (!dialog || dialog.hasAttribute('data-own-back')) return;
  if (typeof dialog.requestClose === 'function') {
    dialog.requestClose();
    return;
  }
  const cancel = new Event('cancel', { cancelable: true });
  if (dialog.dispatchEvent(cancel)) dialog.close();
}

/**
 * screen：'list' | 'chat' | 'room' | 'composer'；goUp：各畫面回上一層的函式 { chat, room, composer }；
 * enabled：只在窄螢幕版面啟用。
 */
function useMobileBackNav(screen, goUp, enabled) {
  const screenRef = useRef(screen);
  screenRef.current = screen;
  const goUpRef = useRef(null);
  goUpRef.current = () => goUp?.[screenRef.current]?.();
  const inside = !!enabled && screen !== 'list';

  useEffect(() => {
    if (!enabled) return;
    if (inside) {
      if (!history.state?.miniappNav) {
        history.pushState({ ...(history.state || {}), miniappNav: true }, '', location.href);
      }
    } else if (history.state?.miniappNav && !mobileBackPending) {
      consumeMobileBackEntry();
    }
  }, [enabled, inside, screen]);

  useEffect(() => {
    if (!enabled) return undefined;
    const onPop = () => {
      if (mobileBackPending) {
        mobileBackPending = false;
        clearTimeout(mobileBackPendingTimer);
        return;
      }
      if (history.state?.miniappNav) return; // 還在 App 的某一層裡（例如工具面板自己彈掉的那筆）
      if (screenRef.current === 'list') return;
      const dialog = topOpenDialog();
      if (dialog && !dialog.hasAttribute('data-own-back')) {
        // 有對話框開著：返回鍵先關對話框，畫面不動，把那筆 history 補回來。
        dismissDialogLikeEscape(dialog);
        history.pushState({ ...(history.state || {}), miniappNav: true }, '', location.href);
        return;
      }
      goUpRef.current();
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, [enabled]);

  useEffect(() => {
    const tg = window.Telegram?.WebApp;
    const button = tg?.isVersionAtLeast?.('6.1') ? tg.BackButton : null;
    if (!button || !inside) return undefined;
    const onClick = () => {
      const dialog = topOpenDialog();
      if (dialog) {
        dismissDialogLikeEscape(dialog); // 工具面板（data-own-back）由它自己的 BackButton 處理
        return;
      }
      goUpRef.current();
    };
    button.show();
    button.onClick(onClick);
    return () => {
      button.offClick(onClick);
      button.hide();
    };
  }, [inside]);
}
