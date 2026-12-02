// ── 工作室畫面的資料 hook（無 JSX）──────────────────────────────────────────
// useRoomDetail：成員清單（狀態點、額度）；useRoomTimeline：合併時間軸。兩者都只在畫面存在、
// 且頁籤可見時每 ROOM_POLL_MS 輪詢一次（排程見 hooks/roomPoller.js），卸載即停。
// 工作室被編輯時，RoomsSection 會發出 miniapp:rooms-changed。

const ROOMS_CHANGED_EVENT = 'miniapp:rooms-changed';

function roomQueuePageHint(page) {
  if (!page || typeof page.batch_ready !== 'boolean') return null;
  return page.batch_ready;
}

function roomQueueKeepHint(kept, page, firstPage) {
  return firstPage ? roomQueuePageHint(page) : kept;
}

function roomQueueHintForScope(snapshot, scope) {
  if (!snapshot || snapshot.scope !== scope || snapshot.ready !== true) return null;
  return typeof snapshot.batchReady === 'boolean' ? snapshot.batchReady : null;
}

// pendingToken 是使用者按下重新同步的世代。較舊的回應不覆蓋；失敗留下 token，讓隨後成功的那次清掉舊錯誤。
function roomQueueManualOutcome(pendingToken, mine, ok) {
  const pending = pendingToken || 0;
  if (!pending || mine < pending) return { synced: false, clearError: false, pending, refreshing: pending > mine };
  if (!ok) return { synced: false, clearError: false, pending, refreshing: false };
  return { synced: true, clearError: true, pending: 0, refreshing: false };
}

function useRoomQueue(roomId, pmId, { onManualSynced } = {}) {
  const scope = roomId + ':' + pmId;
  const current = useRef(scope); current.current = scope;
  const generation = useRef(0);
  const requestRef = useRef(null);
  const handoffNotified = useRef('');
  const manualPending = useRef(0);
  const manualNotify = useRef(0);
  const mountedRef = useRef(false);
  const onManualSyncedRef = useRef(onManualSynced);
  onManualSyncedRef.current = onManualSynced;
  const [snapshot, setSnapshot] = useState({ scope, rows: [], error: '', ready: false, refreshing: false, syncSeq: 0 });
  useEffect(() => {
    mountedRef.current = true;
    return () => { mountedRef.current = false; };
  }, []);
  const refresh = useCallback(async (manual) => {
    if (!pmId) return;
    const mine = ++generation.current;
    manual = manual === true;
    if (manual) {
      manualPending.current = mine;
      manualNotify.current = mine;
    }
    requestRef.current?.abort();
    const controller = new AbortController(); requestRef.current = controller;
    if (manual) setSnapshot((s) => (s.scope === scope
      ? { ...s, refreshing: true }
      : { scope, rows: [], error: '', ready: false, batchReady: null, refreshing: true, syncSeq: 0 }));
    const apply = (ok, rows, hint, message) => {
      if (!mountedRef.current || controller.signal.aborted || current.current !== scope || mine !== generation.current) return null;
      const outcome = roomQueueManualOutcome(manualPending.current, mine, ok);
      manualPending.current = outcome.pending;
      const shouldToast = outcome.synced && manualNotify.current > 0 && mine >= manualNotify.current;
      if (outcome.synced || (!ok && manualNotify.current > 0 && mine >= manualNotify.current)) {
        manualNotify.current = 0;
      }
      if (ok) {
        setSnapshot((s) => ({
          scope, rows, error: '', ready: true, batchReady: hint, refreshing: outcome.refreshing,
          syncSeq: (s.scope === scope ? (s.syncSeq || 0) : 0) + (outcome.clearError ? 1 : 0),
        }));
      } else {
        setSnapshot((s) => ({
          scope, rows: s.scope === scope ? s.rows : [], error: message, ready: false, batchReady: null, refreshing: outcome.refreshing,
          syncSeq: s.scope === scope ? (s.syncSeq || 0) : 0,
        }));
      }
      if (shouldToast) onManualSyncedRef.current?.();
      return outcome;
    };
    try {
      let after = 0, rows = [], more, hint = null, firstPage = true;
      do {
        const res = await apiFetch(roomUrl(roomId) + '/queue?expected_pm_id=' + encodeURIComponent(pmId) + '&limit=100&after_id=' + after, { signal: controller.signal });
        if (!res.ok) {
          if (res.status === 409 && handoffNotified.current !== scope) { handoffNotified.current = scope; window.dispatchEvent(new Event(ROOMS_CHANGED_EVENT)); }
          throw new Error(await roomApiError(res, '無法載入佇列，請重新同步'));
        }
        const data = await res.json();
        if (current.current !== scope || mine !== generation.current) return;
        if (data.pm_id !== pmId) throw new Error('PM 已變更，請重新同步');
        hint = roomQueueKeepHint(hint, data, firstPage);
        firstPage = false;
        rows.push(...(data.queue || []).map(q => ({ ...q, pm_id: pmId })));
        more = data.has_more;
        if (more && !(data.next_after_id > after)) throw new Error('佇列分頁無法繼續，請重新同步');
        after = data.next_after_id;
      } while (more);
      return apply(true, rows, hint);
    } catch (err) {
      return apply(false, null, null, err.message || '無法載入佇列，請重新同步');
    }
  }, [roomId, pmId, scope]);
  useEffect(() => {
    manualPending.current = 0;
    manualNotify.current = 0;
    if (!pmId) {
      setSnapshot({ scope, rows: [], error: '', ready: false, batchReady: null, refreshing: false, syncSeq: 0 });
      return undefined;
    }
    refresh();
    const stop = startRoomPoller({ tick: refresh });
    window.addEventListener(ROOMS_CHANGED_EVENT, refresh);
    return () => { ++generation.current; requestRef.current?.abort(); stop(); window.removeEventListener(ROOMS_CHANGED_EVENT, refresh); };
  }, [refresh, pmId, scope]);
  const shown = snapshot.scope === scope ? snapshot : { rows: [], error: '', ready: false, refreshing: false, syncSeq: 0 };
  return { rows: shown.rows, error: shown.error, ready: shown.ready === true, refreshing: !!shown.refreshing, syncSeq: shown.syncSeq || 0, batchReady: roomQueueHintForScope(snapshot, scope), refresh };
}

async function roomApiError(res, fallback) {
  try {
    const body = await res.json();
    return body && body.error ? body.error : fallback;
  } catch (_) {
    return fallback;
  }
}

const ROOM_QUOTA_COOLDOWN_MS = 60000;
const roomQuotaAttempts = new Map();

function roomQuotaProvider(member) {
  const provider = member.quota?.provider || member.agent_type;
  if (provider === 'gemini') return 'antigravity';
  if (provider === 'kiroacp') return 'kiro';
  return Object.hasOwn(QUOTA_LAYOUTS, provider) ? provider : '';
}

async function refreshRoomQuota(provider, attempt) {
  attempt.pending = true;
  let cooling = false;
  try {
    const res = await apiFetch(`/quota/${provider}/refresh`, { method: 'POST', timeoutMs: 45000 });
    const q = await res.json();
    // 既有 API 在冷卻時仍回 200 與快照，交給下一輪重試。
    cooling = res.ok && q?.error === '請稍後再試（60 秒冷卻）';
    if (cooling) return;
    if (!res.ok || !q || q.error) throw new Error(q?.error || '無法刷新額度');
    attempt.error = '';
    attempt.misses = q.stale || q.fetching || !q.updated_at ? attempt.misses + 1 : 0;
  } catch (err) {
    attempt.error = err.message || '無法刷新額度';
    attempt.misses++;
  } finally {
    const delay = cooling ? ROOM_QUOTA_COOLDOWN_MS
      : Math.min(ROOM_QUOTA_COOLDOWN_MS * 2 ** attempt.misses, 900000);
    attempt.nextAt = Date.now() + delay;
    attempt.pending = false;
  }
}

function roomQuotaMembers(members) {
  const providers = new Map();
  for (const member of members) {
    const provider = roomQuotaProvider(member);
    if (!provider) continue;
    const q = member.quota;
    const prev = providers.get(provider);
    if (!prev || q?.fetching || (!prev.fetching && q?.updated_at && !q.stale)) providers.set(provider, q);
  }
  for (const [provider, q] of providers) {
    if (q?.fetching) continue;
    const attempt = roomQuotaAttempts.get(provider);
    if (attempt?.pending) continue;
    if (q?.updated_at && !q.stale) {
      if (attempt) {
        attempt.error = '';
        attempt.misses = 0;
        attempt.nextAt = Math.min(attempt.nextAt, Date.now() + ROOM_QUOTA_COOLDOWN_MS);
      }
    } else if (!document.hidden && !isGuestMode && (!attempt || Date.now() >= attempt.nextAt)) {
      const next = attempt || { misses: 0, error: '' };
      roomQuotaAttempts.set(provider, next);
      // ponytail: 沿用房間輪詢讀全站快取；開始的請求留給其他工作室共用，卸載後不排新請求。
      void refreshRoomQuota(provider, next);
    }
  }
  return members.map((member) => {
    const q = member.quota;
    const attempt = roomQuotaAttempts.get(roomQuotaProvider(member));
    if (!attempt || (q?.updated_at && !q.stale) || (!attempt.pending && !attempt.error)) return member;
    return { ...member, quota: { ...q, fetching: q?.fetching || attempt.pending, error: q?.error || attempt.error } };
  });
}

function useRoomDetail(roomId) {
  const [room, setRoom] = useState(null);
  const [error, setError] = useState('');
  const [notFound, setNotFound] = useState(false);
  const [stale, setStale] = useState(false);
  const generation = useRef(0);
  const roomRef = useRef(null);

  const load = useCallback(async () => {
    const mine = ++generation.current;
    try {
      const res = await apiFetch(roomUrl(roomId));
      if (mine !== generation.current) return;
      if (res.status === 404) { setNotFound(true); return; }
      if (!res.ok) {
        if (roomRef.current) setStale(true);
        setError(await roomApiError(res, '載入工作室失敗'));
        return;
      }
      const data = await res.json();
      if (mine !== generation.current) return;
      if (Array.isArray(data.members)) data.members = roomQuotaMembers(data.members);
      roomRef.current = data;
      setRoom(data);
      setStale(false);
      setError('');
    } catch (_) {
      if (mine === generation.current) {
        if (roomRef.current) setStale(true);
        setError('載入工作室失敗');
      }
    }
  }, [roomId]);

  useEffect(() => {
    roomRef.current = null;
    setRoom(null); setError(''); setNotFound(false); setStale(false);
    load();
    return () => { ++generation.current; };
  }, [load]);

  useEffect(() => {
    if (notFound) return undefined; // 工作室已被刪除：不會自己好起來，停止輪詢
    window.addEventListener(ROOMS_CHANGED_EVENT, load);
    const stop = startRoomPoller({ tick: load });
    return () => { window.removeEventListener(ROOMS_CHANGED_EVENT, load); stop(); };
  }, [load, notFound]);

  return { room, error, notFound, stale };
}

// target：成員篩選對象 { id, role }，null＝總覽。篩選在後端先於分頁，所以換對象就是整條時間軸重載；
// 每份狀態都帶著所屬的 scope，晚到的舊回應與切換前的游標一律丟棄。
function useRoomTimeline(roomId, target) {
  const memberId = target ? target.id : '';
  const scope = roomTimelineScope(roomId, target);
  const [raw, setState] = useState(() => roomTimelineReset(roomTimelineEmpty(), scope));
  const state = raw.scope === scope ? raw : roomTimelineReset(raw, scope);
  const [error, setError] = useState('');
  const [notFound, setNotFound] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const generation = useRef(0);
  const stateRef = useRef(state);
  stateRef.current = state;
  const olderBusy = useRef(false);

  const fetchPage = useCallback(async (before) => {
    const mine = generation.current;
    const res = await apiFetch(roomTimelineUrl(roomId, before, ROOM_PAGE_SIZE, memberId));
    if (mine !== generation.current) return null;
    if (res.status === 404 && memberId) throw new Error('這位成員已不在工作室'); // 成員被移出：工作室還在，等成員清單更新後回到總覽
    if (res.status === 404) { setNotFound(true); return null; }
    if (!res.ok) throw new Error(await roomApiError(res, '載入時間軸失敗'));
    const page = await res.json();
    return mine === generation.current ? page : null;
  }, [roomId, memberId, scope]);

  const refresh = useCallback(async () => {
    try {
      const page = await fetchPage('');
      if (!page) return;
      setState((prev) => roomTimelineAccept(prev, scope, page, 'latest'));
      setError('');
    } catch (err) {
      setError(err.message || '載入時間軸失敗');
    }
  }, [fetchPage, scope]);

  // 取更早的一頁；游標在請求期間被輪詢「重來」改掉時，這一頁已經接不上，直接丟棄。
  const loadOlder = useCallback(async () => {
    const { hasMore, nextCursor, scope: stateScope } = stateRef.current;
    if (stateScope !== scope || !hasMore || !nextCursor || olderBusy.current) return;
    olderBusy.current = true;
    setLoadingOlder(true);
    try {
      const page = await fetchPage(nextCursor);
      if (page && stateRef.current.nextCursor === nextCursor) {
        setState((prev) => roomTimelineAccept(prev, scope, page, 'older'));
      }
    } catch (err) {
      setError(err.message || '載入更早訊息失敗');
    } finally {
      olderBusy.current = false;
      setLoadingOlder(false);
    }
  }, [fetchPage, scope]);

  // 換工作室、換篩選對象或工作室被編輯（成員可能變了）：整條時間軸重載，不拿舊成員的訊息混進來。
  useEffect(() => {
    const reset = () => {
      ++generation.current;
      olderBusy.current = false;
      setLoadingOlder(false);
      setState((prev) => roomTimelineReset(prev, scope));
      setError('');
      refresh();
    };
    setNotFound(false);
    reset();
    window.addEventListener(ROOMS_CHANGED_EVENT, reset);
    return () => { window.removeEventListener(ROOMS_CHANGED_EVENT, reset); ++generation.current; };
  }, [refresh, scope]);

  useEffect(() => {
    if (notFound) return undefined;
    return startRoomPoller({ tick: refresh });
  }, [refresh, notFound]);

  const admitLocal = useCallback((message) => {
    setState((prev) => roomAdmitLocal(prev, message));
  }, []);
  const patchLocal = useCallback((requestId, patch) => {
    setState((prev) => roomPatchLocal(prev, requestId, patch));
  }, []);
  const dropLocal = useCallback((requestId) => {
    setState((prev) => roomDropLocal(prev, requestId));
  }, []);

  return { state, error, notFound, loadingOlder, loadOlder, refresh, admitLocal, patchLocal, dropLocal };
}
