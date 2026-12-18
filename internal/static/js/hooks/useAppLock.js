// App 鎖定（用原本的 web 密碼解鎖）。真正的擋是伺服器：鎖住時擁有者 API 回 423、WebSocket 斷線；
// 這裡只負責回報「人的操作」、本機閒置計時、切到背景回來時上鎖，以及把鎖定畫面蓋上。
const APP_LOCK_ACTIVITY_THROTTLE_MS = 30 * 1000;
const APP_LOCK_HIDE_GRACE_MS = 30 * 1000;
const APP_LOCK_POLL_MS = 30 * 1000;
const APP_LOCK_CHANGED_EVENT = 'app-lock-changed';

// 切到背景超過寬限期回來時要不要鎖。policy：telegram（只鎖 Mini App）、all、never。
function appLockShouldLockAfterHide(policy, inTelegram, hiddenMs) {
  if (!(hiddenMs > APP_LOCK_HIDE_GRACE_MS)) return false;
  if (policy === 'all') return true;
  if (policy === 'telegram') return !!inTelegram;
  return false;
}

// 本機閒置是否已到時間。
function appLockIdleExpired(lastActivityAt, idleMinutes, now) {
  return idleMinutes > 0 && now - lastActivityAt > idleMinutes * 60 * 1000;
}

// 設定頁改完鎖定設定或按「立即鎖定」後通知 App 重新讀狀態。
function notifyAppLockChanged() {
  try { window.dispatchEvent(new Event(APP_LOCK_CHANGED_EVENT)); } catch (_) {}
}

async function readAppLockError(res, fallback) {
  const data = await res.json().catch(() => ({}));
  const error = new Error(data.error || fallback);
  error.code = data.code;
  error.remaining = data.remaining;
  error.blockedUntil = data.blockedUntil;
  return error;
}

function useAppLock(authed) {
  const [locked, setLocked] = useState(false);
  const [status, setStatus] = useState(null);
  const lastActivity = useRef(Date.now());
  const lastSent = useRef(0);
  const hiddenAt = useRef(0);

  useEffect(() => {
    registerAppLockedHandler(() => setLocked(true));
    return () => registerAppLockedHandler(null);
  }, []);

  const refresh = useCallback(async () => {
    try {
      const res = await apiFetch('/auth/lock-status');
      if (!res.ok) return;
      const data = await res.json();
      setStatus(data);
      setLocked(!!data.locked);
      if (!data.locked) lastActivity.current = Date.now();
    } catch (_) {}
  }, []);

  useEffect(() => {
    if (!authed) { setLocked(false); setStatus(null); return undefined; }
    refresh();
    window.addEventListener(APP_LOCK_CHANGED_EVENT, refresh);
    return () => window.removeEventListener(APP_LOCK_CHANGED_EVENT, refresh);
  }, [authed, refresh]);

  const lockNow = useCallback(async () => {
    setLocked(true);
    try { await apiFetch('/auth/lock', { method: 'POST' }); } catch (_) {}
  }, []);

  const unlock = useCallback(async (password) => {
    const res = await apiFetch('/auth/unlock', {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ password }),
    });
    if (!res.ok) throw await readAppLockError(res, '解鎖失敗，請稍後重試');
    lastActivity.current = Date.now();
    lastSent.current = Date.now();
    setLocked(false);
    refresh();
  }, [refresh]);

  const enabled = !!(authed && status && status.enabled);
  const idleMinutes = status ? status.idleMinutes : 0;
  const policy = status ? status.lockOnHide : 'never';

  // 開啟時：回報操作、本機閒置計時、背景回來檢查、定期跟伺服器對狀態（其他裝置按了「全部鎖定」）。
  useEffect(() => {
    if (!enabled || locked) return undefined;
    lastActivity.current = Date.now();
    const onActivity = () => {
      const now = Date.now();
      lastActivity.current = now;
      if (now - lastSent.current < APP_LOCK_ACTIVITY_THROTTLE_MS) return;
      lastSent.current = now;
      apiFetch('/auth/activity', { method: 'POST' }).catch(() => {});
    };
    const checkIdle = () => {
      if (appLockIdleExpired(lastActivity.current, idleMinutes, Date.now())) lockNow();
    };
    const onHidden = () => { hiddenAt.current = Date.now(); };
    const onVisible = () => {
      const away = hiddenAt.current ? Date.now() - hiddenAt.current : 0;
      hiddenAt.current = 0;
      if (appLockShouldLockAfterHide(policy, isTelegram, away)) { lockNow(); return; }
      checkIdle();
      if (!locked) refresh();
    };
    const onVisibility = () => (document.visibilityState === 'hidden' ? onHidden() : onVisible());
    const events = ['pointerdown', 'keydown', 'wheel', 'touchstart'];
    events.forEach((e) => window.addEventListener(e, onActivity, { passive: true, capture: true }));
    document.addEventListener('visibilitychange', onVisibility);
    tgApp?.onEvent?.('deactivated', onHidden);
    tgApp?.onEvent?.('activated', onVisible);
    const idleTimer = setInterval(checkIdle, 15 * 1000);
    const pollTimer = setInterval(() => { if (document.visibilityState !== 'hidden') refresh(); }, APP_LOCK_POLL_MS);
    return () => {
      events.forEach((e) => window.removeEventListener(e, onActivity, { capture: true }));
      document.removeEventListener('visibilitychange', onVisibility);
      tgApp?.offEvent?.('deactivated', onHidden);
      tgApp?.offEvent?.('activated', onVisible);
      clearInterval(idleTimer);
      clearInterval(pollTimer);
    };
  }, [enabled, locked, idleMinutes, policy, lockNow, refresh]);

  return { locked, status, unlock, lockNow, refresh };
}
