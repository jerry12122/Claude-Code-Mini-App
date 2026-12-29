const sessionTimelineCache = new Map();
let sessionTimelineAuthGen = 0;

function clearSessionTimelineCache(sessionId) {
  if (sessionId === undefined) {
    sessionTimelineCache.clear();
    return;
  }
  for (const [key, entry] of sessionTimelineCache) {
    if (entry.sessionId === sessionId) sessionTimelineCache.delete(key);
  }
}

function bumpSessionCacheAuthGen() {
  sessionTimelineAuthGen += 1;
  clearSessionTimelineCache();
}

function readSessionTimelinePreview(generation, sessionId, isTG) {
  for (const [key, entry] of sessionTimelineCache) {
    if (entry.generation !== generation || entry.sessionId !== sessionId || (entry.scope !== 'web') !== isTG) continue;
    sessionTimelineCache.delete(key);
    sessionTimelineCache.set(key, entry);
    return entry;
  }
  return null;
}

const accountOfferCache = new Map();

function accountOfferExpired(offer, now = Date.now()) {
  if (!offer) return true;
  if (!offer.resets_at) return false;
  const reset = Date.parse(offer.resets_at);
  return Number.isFinite(reset) && reset <= now;
}

function readAccountOfferCache(sessionId) {
  const offer = accountOfferCache.get(sessionId) || null;
  if (accountOfferExpired(offer)) {
    accountOfferCache.delete(sessionId);
    return null;
  }
  return offer;
}

function writeAccountOfferCache(sessionId, offer) {
  if (!sessionId) return;
  if (offer && !accountOfferExpired(offer)) accountOfferCache.set(sessionId, offer);
  else accountOfferCache.delete(sessionId);
}

function isTaskReportAuthor(author) {
  return String(author || '').startsWith('task-report:');
}

function visibleChatMessages(rows) {
  return (Array.isArray(rows) ? rows : []).filter((m) => !isTaskReportAuthor(m && (m.author || m.Author)));
}

/**
 * ChatView 的 WebSocket 生命週期 + 串流解析 + 訊息／設定狀態。
 * 從 ChatView.js 抽出（原本塞在元件裡的 330 行 init effect）。
 */

function useChatSocket({ session, agentType, showPermModeSelect, showEffortSelect, guest = null, onHandoffChange, isFocused = true, scrollRef = null, syncMessages = true }) {
  // 分享訪客：{ nickname, role, mode, ... }；null＝擁有者。snapshot 模式只讀歷史、不連 WS。
  const isGuest = !!guest;
  const guestSnapshot = isGuest && guest.mode === 'snapshot';
  const generation = useRef(sessionTimelineAuthGen).current;
  const cacheEnabled = syncMessages && !isGuest && !isGuestMode;
  const isTG = agentType === 'telegram';
  const [preview, setPreview] = useState(null);
  const [online, setOnline] = useState([]);
  /** 分享被結束／到期時的原因（revoked / expired）；有值就不再重連 */
  const [shareEnded, setShareEnded] = useState('');
  const shareEndedRef = useRef('');
  const [messages, setMessages]   = useState([]);
  const messagesRef = useRef([]);
  messagesRef.current = messages;
  const autoAllowCountRef = useRef(new Map());
  const [state, setState]         = useState('IDLE');
  const [question, setQuestion] = useState(null);
  const [questionError, setQuestionError] = useState('');
  const [secretState, setSecretState] = useState(EMPTY_SECRET_STATE);
  const [pluginState, setPluginState] = useState(null);
  const [codexMode, setCodexMode] = useState(() => session.codex_mode === 'questions' ? 'questions' : 'exec');
  // 額度用完時伺服器提醒可以用其他帳號開新會話接手（帶 sessionId，換會話後不顯示）。
  // 開新建表單會卸載聊天室；快取讓取消後卡片還在，原會話什麼都沒變。
  const [accountOffer, setAccountOfferState] = useState(() => readAccountOfferCache(session.id));
  const accountOfferRef = useRef(accountOffer);
  accountOfferRef.current = accountOffer;
  const laterTurnAfterOfferRef = useRef(false);
  const setAccountOffer = (value) => {
    const prev = accountOfferRef.current;
    const next = typeof value === 'function' ? value(prev) : value;
    writeAccountOfferCache(session.id, next);
    accountOfferRef.current = next;
    if (!next) laterTurnAfterOfferRef.current = false;
    setAccountOfferState(next);
  };
  const [codexModePending, setCodexModePending] = useState(false);
  const codexModeRequest = useRef(null);
  const clearCodexModeRequest = () => {
    clearTimeout(codexModeRequest.current?.timer);
    codexModeRequest.current = null;
    setCodexModePending(false);
  };
  const [permTools, setPermTools] = useState([]);
  const [permRetryTools, setPermRetryTools] = useState(false);
  const [permNoAllow, setPermNoAllow] = useState(false);
  const [mode, setMode]           = useState(() => normalizePermMode(agentType, session.permission_mode || 'default'));
  const [modelSel, setModelSel]   = useState(() => session.model || '');
  const [effortSel, setEffortSel] = useState(() => session.effort || '');
  const [histLoaded, setHistLoaded] = useState(false);
  const [syncedSessionId, setSyncedSessionId] = useState('');
  const [syncCount, setSyncCount] = useState(0); // 每收到一次 sync（含重連後）加一，給斷線補送用
  /** Telegram：{ nextCursor, hasMore, syncState }；null＝尚未載入（較舊頁的載入 UI 由後續任務處理） */
  const [tgPaging, setTgPaging] = useState(null);
  const [historyPaging, setHistoryPaging] = useState(null);
  const historyPagingRef = useRef(null);
  historyPagingRef.current = historyPaging;
  /** Telegram：最近一次 sync 的已驗證 scope（改綁偵測） */
  const tgScopeRef = useRef('');
  /** 較早頁請求：單頁 inflight 去重（{ controller }）；generation 在換 session／scope 時遞增，過期回應直接丟棄。 */
  const tgReqRef = useRef(null);
  const tgGenRef = useRef(0);
  const tgPagingRef = useRef(null);
  tgPagingRef.current = tgPaging;
  const [connected, setConnected] = useState(false);
  const [inputMode, setInputMode] = useState(() => readInputModeForSession(session.id));
  const [shellType, setShellType] = useState('bash');
  const [shellPendingCmd, setShellPendingCmd] = useState(null);
  const [shellRequest, setShellRequest] = useState(null);
  const [quota, setQuota] = useState(null);
  const [quotaRefreshing, setQuotaRefreshing] = useState(false);
  // 有值＝使用者剛按了刷新、正在等 quota_update；背景自動推送的 quota_update 不跳 toast。
  const quotaTimerRef = useRef(null);
  const [sessionModel, setSessionModel] = useState(null);
  const [liveActivity, setLiveActivity] = useState(null);
  const [runStartedAt, setRunStartedAt] = useState(null);
  /** 執行中先送出、等待前一輪完成的訊息（後端持久化，sync / queue_update 同步） */
  const [queue, setQueue] = useState([]);
  const [queueRunNowId, setQueueRunNowId] = useState(null);
  const queueRunNowRef = useRef(null);
  const queueBatchRef = useRef(null);
  const [queueBatching, setQueueBatching] = useState(false);
  const finishBatch = (pending, error, value) => {
    if (queueBatchRef.current !== pending) return;
    clearTimeout(pending.timer); queueBatchRef.current = null; setQueueBatching(false);
    if (error) { if (pending.reject) pending.reject(error); else showToast(error.message, { error: true }); }
    else pending.resolve?.(value);
  };
  const clearQueueRunNow = (target) => {
    if (target && queueRunNowRef.current !== target) return;
    if (queueRunNowRef.current?.timer) {
      clearTimeout(queueRunNowRef.current.timer);
    }
    queueRunNowRef.current = null;
    setQueueRunNowId(null);
  };
  useEffect(() => () => { clearQueueRunNow(); }, []);
  const [queuePaused, setQueuePaused] = useState(false);
  const [taskReportWaiting, setTaskReportWaiting] = useState(false);
  const [pauseReason, setPauseReason] = useState('');
  const [queueDelivery, setQueueDelivery] = useState('each');
  // 回覆選項保底：伺服器說這個會話適用（sync 帶 reply_options）且設定開著，才補「好／先不要」。設定頁存檔時跟著更新。
  const [replyFallback, setReplyFallback] = useState(false);
  const [steerSupported, setSteerSupported] = useState(false);
  const [sideSupported, setSideSupported] = useState(false);
  const [sideQuestion, setSideQuestion] = useState(null);
  const replyEligibleRef = useRef(false);
  useEffect(() => {
    const onGeneral = (e) => {
      if (replyEligibleRef.current && e.detail) setReplyFallback(!e.detail.replyOptionsDisabled);
    };
    window.addEventListener('miniapp:general-settings', onGeneral);
    return () => window.removeEventListener('miniapp:general-settings', onGeneral);
  }, []);
  const [quotaResume, setQuotaResume] = useState(() => emptyQuotaResume());
  /** status 已 IDLE 但後端任務程序仍活著（等喚醒中）：後端視為忙碌，需顯示中斷鈕 */
  const [lingering, setLingering] = useState(false);
  const onHandoffChangeRef = useRef(onHandoffChange);
  onHandoffChangeRef.current = onHandoffChange;
  const readIDsRef = useRef(new Set());

  const shellBuf = useRef([]);
  const shellRenderPending = useRef(false);
  const wsRef = useRef(null);
  const inputRequestsRef = useRef(new Map());
  const queueEditRequestsRef = useRef(new Map());
  const queueOperationPending = useCallback(() => !!(queueBatchRef.current || queueRunNowRef.current || queueEditRequestsRef.current.size), []);
  const streamBuf = useRef('');
  const connGenRef = useRef(0);
  const activeSessionRef = useRef(session.id);
  const timelineSessionRef = useRef(null);
  const reconnectTimerRef = useRef(null);
  /** 後端已套用的權限／輸入模式（送出時若與畫面選擇不同才送 set_mode／set_input_mode） */
  const serverPermAppliedRef = useRef(null);
  const serverInputAppliedRef = useRef(null);
  const serverModelAppliedRef = useRef(null);
  const serverEffortAppliedRef = useRef(null);

  // session 切換時重置訊息／連線相關狀態，避免殘留舊會話上下文
  const timelineSession = JSON.stringify([session.id, agentType, isGuest, guestSnapshot, syncMessages]);
  const isCurrentTimeline = timelineSessionRef.current === timelineSession;
  useLayoutEffect(() => {
    timelineSessionRef.current = timelineSession;
    activeSessionRef.current = session.id;
    readIDsRef.current = new Set();
    streamBuf.current = '';
    autoAllowCountRef.current = new Map();
    setLiveActivity(null);
    setRunStartedAt(null);
    shellBuf.current = [];
    shellRenderPending.current = false;
    setMessages([]);
    setTgPaging(null);
    setHistoryPaging(null);
    const cached = cacheEnabled && generation === sessionTimelineAuthGen
      ? readSessionTimelinePreview(generation, session.id, isTG) : null;
    tgScopeRef.current = isTG ? cached?.scope || '' : '';
    setPreview(cached);
    setHistLoaded(false);
    setSyncedSessionId('');
    setConnected(false);
    clearTimeout(quotaTimerRef.current);
    quotaTimerRef.current = null;
    setQuotaRefreshing(false);
    setState('IDLE');
    setSteerSupported(false);
    setSideSupported(false);
    setSideQuestion(null);
    setOnline([]);
    setPermTools([]);
    setQuestion(null);
    setQuestionError('');
    setSecretState(EMPTY_SECRET_STATE);
    setCodexMode(session.codex_mode === 'questions' ? 'questions' : 'exec');
    clearCodexModeRequest();
    setPermRetryTools(false);
    setPermNoAllow(false);
    setShellRequest(null);
    setQueue([]);
    clearQueueRunNow();
    for (const [id, request] of queueEditRequestsRef.current) {
      clearTimeout(request.timer);
      request.reject(new Error('連線已切換，草稿已保留'));
      queueEditRequestsRef.current.delete(id);
    }
    setQueuePaused(false);
    setTaskReportWaiting(false);
    setPauseReason('');
    setQueueDelivery('each');
    setQuotaResume(emptyQuotaResume());
    setLingering(false);
    setShellPendingCmd(null);
  }, [timelineSession]);

  useLayoutEffect(() => {
    if (!cacheEnabled || !isCurrentTimeline || generation !== sessionTimelineAuthGen ||
        !histLoaded || syncedSessionId !== session.id) return;
    const scope = isTG ? tgScopeRef.current : 'web';
    if (!scope) return;
    const key = JSON.stringify([generation, scope, session.id]);
    if (!messages.length) {
      sessionTimelineCache.delete(key);
      return;
    }
    sessionTimelineCache.set(key, { generation, scope, sessionId: session.id, messages });
    // ponytail: 八個會話共用一個 Map，沿用插入順序驅逐最久未開啟的會話。
    if (sessionTimelineCache.size > 8) sessionTimelineCache.delete(sessionTimelineCache.keys().next().value);
  }, [cacheEnabled, isCurrentTimeline, generation, histLoaded, syncedSessionId, session.id, isTG, messages]);

  // 設定同步獨立成一支：側欄刷新換了 session 物件（model/effort/permission_mode 變動）時只更新設定，
  // 不能碰 connected／messages——WS effect 只看 session.id，重置了就不會重連，banner 會卡到重新掛載。
  useEffect(() => {
    const im =
      session.input_mode === 'shell' || session.input_mode === 'agent'
        ? session.input_mode
        : readInputModeForSession(session.id);
    const pm = normalizePermMode(agentType, session.permission_mode || 'default');
    serverInputAppliedRef.current = im;
    serverPermAppliedRef.current = pm;
    serverModelAppliedRef.current = session.model || '';
    serverEffortAppliedRef.current = session.effort || '';
    setInputMode(im);
    setMode(pm);
    setModelSel(session.model || '');
    setEffortSel(session.effort || '');
    const cachedOffer = readAccountOfferCache(session.id);
    accountOfferRef.current = cachedOffer;
    laterTurnAfterOfferRef.current = false;
    setAccountOfferState(cachedOffer);
  }, [session.id, session.permission_mode, session.model, session.effort, agentType, session.input_mode]);

  useEffect(() => {
    if (!accountOffer) return undefined;
    const clearIfExpired = () => {
      if (accountOfferExpired(accountOfferRef.current)) setAccountOffer(null);
    };
    clearIfExpired();
    if (!accountOffer.resets_at) return undefined;
    const reset = Date.parse(accountOffer.resets_at);
    if (!Number.isFinite(reset)) return undefined;
    const wait = Math.max(0, reset - Date.now());
    const timer = setTimeout(clearIfExpired, wait + 50);
    return () => clearTimeout(timer);
  }, [accountOffer, session.id]);

  // Only acknowledge completed results rendered in the foreground focused chat.
  useEffect(() => {
    if (isGuest || isTG || !histLoaded || !isFocused) return;
    let cancelled = false;
    const acknowledged = readIDsRef.current;
    const scroll = scrollRef?.current;
    const markRead = () => {
      if (cancelled || document.hidden || !document.hasFocus()) return;
      if (scrollRef && (!scroll || scroll.scrollHeight - scroll.scrollTop - scroll.clientHeight > 2)) return;
      const ids = messages.filter(m => m.role !== 'user' && m.status !== 'pending' && !m.streaming &&
        Number.isSafeInteger(m.id) && m.id > 0 && !acknowledged.has(m.id)).slice(0, 1000).map(m => m.id);
      if (!ids.length) return;
      ids.forEach(id => acknowledged.add(id));
      apiFetch(`/sessions/${session.id}`, {
        method: 'PATCH', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mark_read: true, read_message_ids: ids }),
      }).then(res => {
        if (!res.ok) throw new Error('mark read failed');
        markRead();
      }).catch(() => ids.forEach(id => acknowledged.delete(id)));
    };
    markRead();
    document.addEventListener('visibilitychange', markRead);
    window.addEventListener('focus', markRead);
    scroll?.addEventListener('scroll', markRead);
    return () => {
      cancelled = true;
      document.removeEventListener('visibilitychange', markRead);
      window.removeEventListener('focus', markRead);
      scroll?.removeEventListener('scroll', markRead);
    };
  }, [session.id, messages, histLoaded, isFocused, isGuest, isTG, scrollRef]);

  // 離開後再進入時綁定那一次 activation 與當時的 revision。之後的新標記讓這份資格失效，不改拿最新 revision。
  useEffect(() => {
    if (isGuest || isTG || !histLoaded || !isFocused || !session.manual_unread) return;
    const grant = manualUnreadRevisitGrant(session.id);
    if (!grant || grant.revision !== session.manual_unread_revision) {
      if (grant) dropManualUnreadRevisit(session.id);
      return;
    }
    let cancelled = false;
    let sent = false;
    const tryClear = () => {
      if (cancelled || sent || document.hidden || !document.hasFocus()) return;
      const scroller = scrollRef?.current;
      if (scroller && scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight > 2) return;
      const loaded = messages.filter((m) => m.role !== 'user' && m.status !== 'pending' && !m.streaming &&
        Number.isSafeInteger(m.id) && m.id > 0).map((m) => m.id);
      if (!loaded.length) return;
      const known = observedReadIds(session);
      const loadedSet = new Set(loaded);
      if (known.some((id) => !loadedSet.has(id))) return;
      const current = manualUnreadRevisitGrant(session.id);
      if (!current || current.activation !== grant.activation || current.revision !== grant.revision) return;
      sent = true;
      dropManualUnreadRevisit(session.id);
      sendObservedClear(session.id, grant.revision, known.filter((id) => loadedSet.has(id))).then((result) => {
        if (!result.ok) announceManualUnread(result.message);
        window.dispatchEvent(new CustomEvent('miniapp:sessions-refresh'));
      });
    };
    tryClear();
    document.addEventListener('visibilitychange', tryClear);
    window.addEventListener('focus', tryClear);
    const scroller = scrollRef?.current;
    scroller?.addEventListener('scroll', tryClear);
    return () => {
      cancelled = true;
      document.removeEventListener('visibilitychange', tryClear);
      window.removeEventListener('focus', tryClear);
      scroller?.removeEventListener('scroll', tryClear);
    };
  }, [session.id, session.manual_unread, session.manual_unread_revision, session.read_message_ids, messages, histLoaded, isFocused, isGuest, isTG, scrollRef]);

  // 載入歷史 + 建立 WS
  useEffect(() => {
    connGenRef.current += 1;
    if (!session?.id) return undefined;
    const effectGen = connGenRef.current;
    let cancelled = false;

    const isCurrent = () =>
      !cancelled && effectGen === connGenRef.current && timelineSessionRef.current === timelineSession &&
      (!cacheEnabled || generation === sessionTimelineAuthGen);

    const clearReconnectTimer = () => {
      if (reconnectTimerRef.current) {
        clearTimeout(reconnectTimerRef.current);
        reconnectTimerRef.current = null;
      }
    };

    // 自癒：重試間隔隨失敗次數放大（0.4s→3s）；連上即歸零。
    let attempt = 0;
    let wsStarted = false;
    const initCtl = new AbortController();
    let deltaTimer = null;
    let liveness = null; // 進行中的存活檢查：{ ws, timer }
    const flushDelta = () => {
      clearTimeout(deltaTimer);
      deltaTimer = null;
      if (!isCurrent()) return;
      const content = streamBuf.current;
      const html = agentMarkdown(content, { streaming: true });
      setMessages(prev => prev.map((m, i) => i === prev.length - 1 && m.role === 'claude'
        ? { ...m, content, html, streaming: true, status: 'pending' } : m));
    };
    const init = async () => {
      if (!isTG && !guestSnapshot) { connectWS(); return; }
      // 載入歷史紀錄
      let hist = [];
      let tgPage = null;
      try {
        // Telegram：只取最新有界頁（pagination=telegram），其餘由 sync／live 與按需載入合併。
        const res = await apiFetch(isTG
          ? `/sessions/${session.id}/messages?pagination=telegram&limit=50`
          : `/sessions/${session.id}/messages?limit=100`, { signal: initCtl.signal });
        if (res.ok) {
          const data = await res.json();
          if (Array.isArray(data)) hist = data;
          else if (isTG && data && Array.isArray(data.messages)) {
            hist = data.messages;
            tgPage = { nextCursor: data.next_cursor || null, hasMore: !!data.has_more, syncState: data.sync_state || '', loading: false, error: null, needsInit: false, retryAt: 0 };
          } else console.warn('[messages] unexpected payload', data);
        } else {
          console.warn('[messages] load failed', res.status);
          if (isTG) {
            let body = null;
            try { body = await res.json(); } catch (_) {}
            tgPage = tgInitFailed(tgPageError(res.status, body, res.headers && res.headers.get('Retry-After'), Date.now()));
          }
          if (isCurrent()) showToast('載入對話失敗', { error: true, duration: 3000 });
        }
      } catch (err) {
        if (err && err.name === 'AbortError') return;
        console.warn('[messages] load error', err);
        if (isTG) tgPage = tgInitFailed(tgPageError(0, null, null, Date.now()));
        if (isCurrent()) showToast('載入對話失敗', { error: true, duration: 3000 });
      }
      if (isCurrent()) {
        if (isTG) {
          // 依穩定識別併入：WS sync／live 可能已先寫入，不能整份覆蓋。
          // HTTP 先於 WS 完成；舊帳號資料由之後 sync 的 scope 改綁偵測丟棄（見 tgApplySync）。
          const rows = hist.map(mapMessageRow);
          mergeAutoAllowCounts(autoAllowCountRef.current, rows);
          setMessages((prev) => tgMergeList(prev, rows));
          if (tgPage) setTgPaging(tgPage);
        } else {
          // snapshot：截止當下可能還有一則進行中的回覆，但之後不會再更新，不顯示串流動畫。
          const visibleHist = visibleChatMessages(hist);
          const mappedHist = visibleHist.map(mapMessageRow).map((r) => (guestSnapshot ? { ...r, streaming: false } : r));
          autoAllowCountRef.current = autoAllowCountsFromMessages(mappedHist);
          setMessages(mappedHist);
          const lastClaude = [...visibleHist].reverse().find((m) => m.role === 'claude' && m.status === 'pending');
          streamBuf.current = lastClaude ? (lastClaude.content || '') : '';
          setHistoryPaging({ nextCursor: hist[0]?.id || null, hasMore: hist.length === 100, loading: false });
        }
      }
      if (isCurrent()) {
        // 首頁 HTTP 已完成；預覽從未進入實際訊息清單，空頁也能取代它。
        setPreview(null);
        setHistLoaded(true);
      }

      // 建立 WebSocket（snapshot 分享沒有即時連線，只讀上面載入的歷史）；非 TG 已在 init 開頭先連。
      if (!guestSnapshot && isTG) connectWS();
    };

    const connectWS = async () => {
      if (isTelegram) {
        try { await ensureTelegramSession(); } catch {
          // 只是網路失敗就繼續重試；登入真的失效才停，畫面會請使用者重新開啟。
          if (isCurrent() && !telegramAuthEnded) {
            clearReconnectTimer();
            wsStarted = true; // 回到前景時也能立刻重連
            reconnectTimerRef.current = setTimeout(connectWS, 3000);
          }
          return;
        }
      }
      if (!isCurrent()) return;
      clearReconnectTimer();
      wsStarted = true;
      const ws = new WebSocket(wsURL(session.id, { syncMessages }));
      ws._sessionId = session.id;
      ws._gen = effectGen;
      wsRef.current = ws;
      let everConnected = false;
      let receivedSync = false;
      const syncTimer = setTimeout(() => {
        if (!receivedSync) ws.close();
      }, 15000);

      // 握手卡住（代理／休眠喚醒後）瀏覽器可能很久才 onclose；5 秒沒連上就主動關掉走重試。
      const openTimer = setTimeout(() => {
        if (ws.readyState === WebSocket.CONNECTING) ws.close();
      }, 5000);

      ws.onopen = () => {
        clearTimeout(openTimer);
        attempt = 0;
        everConnected = true;
        if (isCurrent() && wsRef.current === ws) setConnected(true);
      };

      const applyTelegramScope = (msg) => {
        const rows = msg.messages ? (Array.isArray(msg.messages) ? msg.messages : JSON.parse(msg.messages)) : [];
        const mapped = rows.map(mapMessageRow);
        // 只併入最新有界頁，不覆蓋已載入的舊頁；未驗證／離線（沒有 scope）時保留已有資料。
        const scope = msg.telegram_scope || null;
        const prevScope = tgScopeRef.current;
        if (scope) tgScopeRef.current = tgScopeKey(scope);
        const scopeChanged = tgScopeChanged(messagesRef.current, scope, prevScope);
        if (cacheEnabled && scopeChanged) {
          clearSessionTimelineCache(session.id);
          setPreview(null);
        }
        if (scopeChanged) {
          // 帳號／對象改變：中止進行中的請求並重置游標，不向新 scope 送舊 before；下次載入從新 scope 的最新頁開始。
          tgAbortRequest();
          setTgPaging((p) => p && { ...p, nextCursor: null, hasMore: null, loading: false, error: null, needsInit: true, retryAt: 0 });
        }
        if (scopeChanged) autoAllowCountRef.current = autoAllowCountsFromMessages(mapped);
        else mergeAutoAllowCounts(autoAllowCountRef.current, mapped);
        setMessages((prev) => tgApplySync(prev, mapped, scope, prevScope));
        if (msg.sync_state) setTgPaging((p) => (p ? { ...p, syncState: msg.sync_state } : p));
      };

      ws.onmessage = (evt) => {
        if (!isCurrent() || wsRef.current !== ws) return;
        // 任何訊息都證明連線還活著，取消進行中的存活檢查。
        if (liveness && liveness.ws === ws) { clearTimeout(liveness.timer); liveness = null; }
        const msg = JSON.parse(evt.data);
        if (msg.type === 'pong') return;
        if (isSecretMsg(msg.type)) setSecretState((s) => secretReduce(s, msg));
        if (msg.type !== 'delta' && deltaTimer !== null) flushDelta();
        if (msg.type === 'sync' || msg.type === 'status') {
          // 用伺服器快照的已耗時換算本機起點，避免兩台裝置時鐘不同。
          const validTiming = Number.isFinite(msg.run_started_at) && msg.run_started_at > 0 &&
            Number.isFinite(msg.server_time) && msg.server_time >= msg.run_started_at;
          setRunStartedAt(validTiming ? Date.now() - (msg.server_time - msg.run_started_at) : null);
        }

        if (msg.type === 'plugin_message') {
          setPluginState((s) => pluginReduce(s, msg));
          return;
        }
        if (msg.type === 'side_answer') {
          setSideQuestion((s) => sideReduce(s, msg));
          return;
        }

        if (msg.type === 'presence') {
          setOnline(Array.isArray(msg.online) ? msg.online : []);
          return;
        }

        if (msg.type === 'share_ended') {
          // 擁有者結束分享或到期：後端隨後會關閉連線，這裡先記下原因，onclose 就不重連。
          shareEndedRef.current = msg.content || 'revoked';
          setShareEnded(shareEndedRef.current);
          return;
        }

        const modeRequest = codexModeRequest.current;
        if (modeRequest?.ws === ws && msg.request_id === modeRequest.id &&
            (msg.type === 'error' || msg.type === 'input_rejected')) {
          clearCodexModeRequest();
          showToast(msg.content || 'Codex 模式切換失敗', { error: true });
          return;
        }
        if (msg.type === 'account_switch_offer') {
          if (msg.account_offer) {
            laterTurnAfterOfferRef.current = false;
            setAccountOffer({ ...msg.account_offer, sessionId: activeSessionRef.current });
          }
          return;
        }
        if (msg.type === 'codex_mode_changed') {
          if (msg.codex_mode === 'exec' || msg.codex_mode === 'questions') setCodexMode(msg.codex_mode);
          if (modeRequest?.ws === ws && msg.request_id === modeRequest.id) clearCodexModeRequest();
          return;
        }
        if (msg.type === 'queue_batch_success' || msg.type === 'queue_batch_error' || msg.type === 'error') {
          const pending = queueBatchRef.current;
          if (pending?.ws === ws && pending.sessionId === activeSessionRef.current &&
              (msg.type === 'error' || msg.request_id === pending.requestId)) {
            finishBatch(pending, msg.type === 'queue_batch_success' ? null : new Error(msg.content || '批次操作失敗'), msg);
            return;
          }
        }
        if (msg.type === 'error' && queueRunNowRef.current?.ws === ws) {
          clearQueueRunNow();
          showToast(msg.content || '立刻執行失敗，請稍後再試', { error: true, duration: 3000 });
          return;
        }
        if (msg.type === 'error' && isGuest) {
          showToast(msg.content || '操作失敗', { error: true, duration: 3000 });
          return;
        }

        if (msg.type === 'input_accepted' || msg.type === 'input_rejected') {
          const request = inputRequestsRef.current.get(msg.request_id);
          if (request && request.ws === ws) {
            clearTimeout(request.timer);
            inputRequestsRef.current.delete(msg.request_id);
            if (msg.type === 'input_accepted') request.resolve();
            else request.reject(Object.assign(new Error(msg.content || '訊息未接受'), { rejected: !['update_in_progress', 'retry_input'].includes(msg.code) }));
          }
          return;
        }

        if (msg.type === 'queue_edit_success' || msg.type === 'queue_edit_error') {
          const request = queueEditRequestsRef.current.get(msg.request_id);
          if (request && request.ws === ws) {
            clearTimeout(request.timer);
            queueEditRequestsRef.current.delete(msg.request_id);
            if (msg.type === 'queue_edit_success') {
              request.resolve({ id: msg.id, requestId: msg.request_id });
            } else {
              const err = new Error(msg.content || '編輯失敗，請稍後再試');
              err.code = msg.code || 'failed';
              err.id = msg.id;
              request.reject(err);
            }
          }
          return;
        }

        // Telegram：伺服器驗證出新的 account/peer（登入切換、對象解析）或同步狀態改變（補漏中／離線）時推送，
        // 不必等重連。與 sync 的 Telegram 部分同一套處理：併入最新有界頁、scope 改變就重置舊游標與請求。
        if (msg.type === 'telegram_scope' && isTG) {
          applyTelegramScope(msg);
          return;
        }

        if (msg.type === 'sync') {
 if (msg.max_message_bytes > 0) socketMessageLimit = msg.max_message_bytes;
          setSteerSupported(!!msg.steer_supported);
          setSideSupported(!!msg.side_supported);
          receivedSync = true;
          clearTimeout(syncTimer);
          setSyncedSessionId(session.id);
          setSyncCount((n) => n + 1);
          if (!isTG) {
            // 直接使用權威尾頁，無須從提示用預覽猜測重疊、刪除或舊游標。
            setPreview(null);
            setHistLoaded(true);
          }
          if (msg.value !== 'AWAITING_INPUT') setQuestion(null);
          if (msg.codex_mode === 'exec' || msg.codex_mode === 'questions') setCodexMode(msg.codex_mode);
          setQuestionError('');
          setState(msg.value);
          setLiveActivity(null);
          if (msg.input_mode) {
            setInputMode(msg.input_mode);
            serverInputAppliedRef.current = msg.input_mode;
          }
          // 傳進來的 session 可能是清單的舊快照，以伺服器已存的設定為準。
          if (msg.settings) {
            const { permission_mode: savedMode, model: savedModel, effort: savedEffort } = msg.settings;
            const pm = normalizePermMode(agentType, savedMode || 'default');
            serverPermAppliedRef.current = pm;
            serverModelAppliedRef.current = savedModel;
            serverEffortAppliedRef.current = savedEffort;
            setMode(pm);
            setModelSel(savedModel);
            setEffortSel(savedEffort);
          }
          if (msg.shell_type) setShellType(msg.shell_type);
          if (msg.shell_pending) setShellPendingCmd(msg.shell_pending);
          if (isTG) applyTelegramScope(msg);
          else if (msg.messages) {
            const rows = visibleChatMessages(Array.isArray(msg.messages) ? msg.messages : JSON.parse(msg.messages));
            const mapped = rows.map(mapMessageRow);
            autoAllowCountRef.current = autoAllowCountsFromMessages(mapped);
            const previous = messagesRef.current;
            const firstID = rows[0]?.id;
            const lastID = rows[rows.length - 1]?.id;
            const overlaps = previous.some(m => m.id >= firstID);
            setHistoryPaging(p => overlaps && p ? p : { nextCursor: firstID || null, hasMore: !!msg.history_has_more, loading: false });
            const lastClaude = [...rows].reverse().find((m) => m.role === 'claude' && (m.status || 'done') === 'pending');
            streamBuf.current = lastClaude ? (lastClaude.content || '') : '';
            setMessages((prev) => {
              const byId = new Map();
              for (const m of prev) {
                if (m.id != null && m.createdAt) byId.set(m.id, m.createdAt);
              }
              const current = mapped.map((m) => (
                m.createdAt || m.id == null || !byId.has(m.id)
                  ? m
                  : { ...m, createdAt: byId.get(m.id) }
              ));
              // 重連保留已補載的較早頁；新舊視窗不相交時重新提供補頁入口，避免留下歷史缺口。
              return overlaps ? [...prev.filter(m => m.id < firstID), ...current, ...prev.filter(m => m.id > lastID)] : current;
            });
          }
          if (msg.quota) setQuota(msg.quota);
          if (msg.model) setSessionModel(msg.model);
          setQueue((msg.queue || []).filter((q) => !isTaskReportAuthor(q && q.author)));
          setQueuePaused(!!msg.queue_paused);
          setTaskReportWaiting(!!msg.task_report_waiting);
          setPauseReason(msg.pause_reason || '');
          setQueueDelivery(msg.queue_delivery === 'batch' ? 'batch' : 'each');
          setQuotaResume((prev) => reduceQuotaResume(prev, msg));
          setLingering(!!msg.lingering);
          replyEligibleRef.current = typeof msg.reply_options === 'boolean';
          setReplyFallback(msg.reply_options === true);
          return;
        }

        if (msg.type === 'lingering') {
          setLingering(msg.value === 'on');
          return;
        }

        if (msg.type === 'queue_update') {
          const mutation = queueBatchRef.current;
          if (mutation?.ws === ws && (mutation.type === 'queue_remove' ? !(msg.queue || []).some(q => q.id === mutation.id) : mutation.type === 'queue_resume' && !msg.queue_paused)) finishBatch(mutation);
          const pending = queueRunNowRef.current;
          if (pending?.ws === ws && !(msg.queue || []).some(q => q.id === pending.id)) clearQueueRunNow(pending);
          setQueue((msg.queue || []).filter((q) => !isTaskReportAuthor(q && q.author)));
          setQueuePaused(!!msg.queue_paused);
          setTaskReportWaiting(!!msg.task_report_waiting);
          setPauseReason(msg.pause_reason || '');
          setQueueDelivery(msg.queue_delivery === 'batch' ? 'batch' : 'each');
          setQuotaResume((prev) => reduceQuotaResume(prev, msg));
          return;
        }

        if (msg.type === 'quota_update' && msg.quota) {
          setQuota(msg.quota);
          if (quotaTimerRef.current) {
            clearTimeout(quotaTimerRef.current);
            quotaTimerRef.current = null;
            setQuotaRefreshing(false);
            showToast(msg.quota.error ? `用量更新失敗：${msg.quota.error}` : '用量已更新', { error: !!msg.quota.error, duration: 2500 });
          }
          return;
        }

        if (msg.type === 'model_update' && msg.model) {
          setSessionModel(msg.model);
          return;
        }

        if (msg.type === 'handoff_available') {
          onHandoffChangeRef.current?.(session.id, msg.handoff || null);
          return;
        }

        if (msg.type === 'compact') {
          if (msg.value === 'running') {
            setState('COMPACTING');
            showToast(msg.content || '正在壓縮上下文');
            return;
          }
          setState((current) => (current === 'COMPACTING' ? 'IDLE' : current));
          showToast(msg.content || (msg.value === 'done' ? '已壓縮上下文' : '壓縮沒有完成'), {
            error: msg.value !== 'done',
            duration: msg.value === 'done' ? 1600 : 3000,
          });
          return;
        }

        if (msg.type === 'status') {
          setState(msg.value);
          if (msg.value !== 'STREAMING') setLiveActivity(null);
          if (msg.value !== 'AWAITING_SHELL_CONFIRM') {
            setShellRequest(null);
          }
          if (msg.value === 'THINKING') {
            if (accountOfferRef.current) laterTurnAfterOfferRef.current = true;
            streamBuf.current = '';
            onHandoffChangeRef.current?.(session.id, null);
            if (agentType !== 'telegram') {
              setMessages((prev) => {
                const last = prev[prev.length - 1];
                if (last && last.role === 'claude' && last.streaming && last.status === 'pending') {
                  return prev;
                }
                return [...prev, { role: 'claude', content: '', html: null, streaming: true, status: 'pending', createdAt: new Date().toISOString() }];
              });
            }
          }
          if (msg.value === 'SHELL_RUNNING' || msg.value === 'SHELL_EXEC') {
            shellBuf.current = [];
            setShellPendingCmd(null);
            setMessages((prev) => {
              const last = prev[prev.length - 1];
              if (last && last.role === 'shell' && last.streaming) return prev;
              return [...prev, { role: 'shell', content: '', html: null, streaming: true, status: 'pending', createdAt: new Date().toISOString() }];
            });
          }
          if (msg.value === 'SHELL_IDLE') {
            setShellPendingCmd(null);
            shellBuf.current = [];
            setMessages((prev) => prev.map((m, i) =>
              i === prev.length - 1 && m.role === 'shell' && m.streaming
                ? { ...m, streaming: false, status: 'done' }
                : m
            ));
          }
          if (msg.value === 'IDLE' && laterTurnAfterOfferRef.current && accountOfferRef.current) {
            const last = [...messagesRef.current].reverse().find((m) => m && m.role === 'claude');
            const succeeded = last && last.status !== 'interrupted' && last.status !== 'error'
              && String(last.content || last.html || last.resultText || '').trim();
            if (succeeded) setAccountOffer(null);
            laterTurnAfterOfferRef.current = false;
          }
          if (msg.value === 'IDLE' || msg.value === 'AWAITING_CONFIRM') {
            setMessages((prev) => {
              const updated = prev.map((m, i) => {
                if (i === prev.length - 1 && m.streaming) {
                  const html = m.content ? agentMarkdown(m.content, { streaming: false }) : m.html;
                  return { ...m, html, streaming: false, status: m.status === 'pending' ? 'done' : m.status };
                }
                return m;
              });
              const last = updated[updated.length - 1];
              // 移除因中斷而從未收到任何內容的暫存 claude 泡泡（無 DB id、無內容）
              if (last && last.role === 'claude' && last.id == null && !last.content && !last.html
                  && !(Array.isArray(last.autoAllows) && last.autoAllows.length)) {
                return updated.slice(0, -1);
              }
              return updated;
            });
          }
        }

        if (msg.type === 'reset') {
          if (cacheEnabled) clearSessionTimelineCache(session.id);
          setPreview(null);
          tgAbortRequest();
          setLiveActivity(null);
          setRunStartedAt(null);
          setMessages([]);
          setHistoryPaging({ nextCursor: null, hasMore: false, loading: false });
          streamBuf.current = '';
        }

        if (msg.type === 'message') {
          const row = mapMessageRow({ ...msg, role: msg.role || 'claude', created_at: msg.created_at || new Date().toISOString() });
          // Telegram：完整 upsert（可帶 replaces_client_message_id），依穩定識別合併。
          if (isTG) {
            if (tgFilterScope([row], tgScopeRef.current).length) setMessages((prev) => tgUpsert(prev, row));
          } else setMessages(prev => msg.id && prev.some(m => m.id === msg.id) ? prev : [...prev, row]);
          return;
        }

        if (msg.type === 'delivery') {
          // 送達狀態／錯誤呈現在原待傳項目上。
          setMessages((prev) => tgApplyDelivery(prev, { clientMessageId: msg.client_message_id, delivery: msg.delivery, error: msg.error }));
          return;
        }

        if (msg.type === 'steer_result' && msg.value === 'queue') {
          showToast('這一輪無法插話，已改為排隊');
        }

        if (msg.type === 'user_message') {
          if (isTaskReportAuthor(msg.author)) return;
          const row = mapMessageRow({ ...msg, role: 'user', created_at: msg.created_at || new Date().toISOString() });
          if (msg.kind === 'steer' && msg.reply_id) streamBuf.current = '';
          if (isTG) setMessages((prev) => tgUpsert(prev, row));
          else setMessages(prev => {
            if (msg.id && prev.some(m => m.id === msg.id)) return prev;
            if (msg.kind === 'steer' && msg.reply_id) {
              const last = prev[prev.length - 1];
              // 自動允許可能比插話的 user_message 先到，新回覆泡泡已在最後。
              if (last && last.role === 'claude' && last.id === msg.reply_id) {
                return [...prev.slice(0, -1), row, last];
              }
              const closed = prev.map((m, i) => i === prev.length - 1 && m.role === 'claude'
                ? { ...m, streaming: false, status: m.status === 'pending' ? 'done' : m.status }
                : m);
              return [...closed, row, {
                id: msg.reply_id, role: 'claude', content: '', html: null,
                streaming: true, status: 'pending', createdAt: new Date().toISOString(),
              }];
            }
            return [...prev, row];
          });
        }

        if (msg.type === 'activity') {
          if (msg.content) setLiveActivity({ kind: 'tool', content: msg.content });
          return;
        }

        if (msg.type === 'thinking') {
          setLiveActivity({ kind: 'thinking', content: msg.content || '' });
          return;
        }

        if (msg.type === 'delta') {
          setLiveActivity(null);
          streamBuf.current += msg.content;
          if (deltaTimer === null) deltaTimer = setTimeout(flushDelta, 50);
        }

        if (msg.type === 'auto_allow') {
          const accepted = acceptAutoAllowCount(autoAllowCountRef.current, msg);
          if (!accepted.ok) {
            ws.close();
            return;
          }
          if (accepted.duplicate) return;
          setMessages((prev) => applyAutoAllowEvent(prev, msg).messages);
          return;
        }

        if (msg.type === 'question_request') {
          setQuestion(msg.question);
          setQuestionError('');
          setMessages(prev => prev.map(m => m.streaming ? { ...m, streaming: false } : m));
        }
        if (msg.type === 'question_resolved') {
          setQuestion(prev => prev?.request_id === msg.request_id ? null : prev);
        }
        if (msg.type === 'question_error') {
          setQuestionError({ request_id: msg.request_id, message: msg.content });
        }

        if (msg.type === 'permission_request') {
          setPermTools(msg.tools || []);
          setPermRetryTools(msg.retry_tools === true);
          setPermNoAllow(msg.no_allow === true);
        }

        if (msg.type === 'message_result_text') {
          const rid = msg.id;
          const rt = msg.content != null ? String(msg.content) : '';
          setMessages((prev) => {
            let idx = prev.findIndex((m) => m.id != null && rid != null && m.id === rid);
            if (idx < 0) {
              for (let i = prev.length - 1; i >= 0; i--) {
                if (prev[i].role === 'claude') {
                  idx = i;
                  break;
                }
              }
            }
            if (idx < 0) return prev;
            const copy = [...prev];
            const prevContent = (copy[idx].content || '').trim();
            copy[idx] = {
              ...copy[idx],
              resultText: rt,
              id: copy[idx].id != null ? copy[idx].id : rid,
              ...(prevContent ? {} : {
                content: rt,
                html: rt ? agentMarkdown(rt) : null,
                streaming: false,
              }),
            };
            return copy;
          });
        }

        if (msg.type === 'input_mode_changed') {
          setInputMode(msg.value);
          serverInputAppliedRef.current = msg.value;
          if (msg.shell_type) setShellType(msg.shell_type);
        }

        if (msg.type === 'shell_approval_request') {
          setShellPendingCmd({ command: msg.content, work_dir: msg.work_dir, shell_type: msg.shell_type });
        }

        if (msg.type === 'shell_approval_cancelled') {
          setShellPendingCmd(null);
        }

        if (msg.type === 'shell_command_request') {
          setShellRequest({
            command: msg.command || '',
            line: msg.line || '',
            workDirKey: msg.work_dir_key || '',
          });
        }

        if (msg.type === 'shell_delta') {
          if (!msg.content) return;
          shellBuf.current.push({ stream: msg.stream || 'stdout', text: msg.content });
          if (!shellRenderPending.current) {
            shellRenderPending.current = true;
            requestAnimationFrame(() => {
              shellRenderPending.current = false;
              const rendered = shellBuf.current.map(s => s.stream === 'stderr' ? '[stderr] ' + s.text : s.text).join('');
              setMessages(prev => prev.map((m, i) =>
                i === prev.length - 1 && m.role === 'shell' && m.streaming
                  ? { ...m, content: rendered }
                  : m
              ));
            });
          }
        }

        if (msg.type === 'shell_done') {
          const code = msg.exit_code;
          setMessages(prev => prev.map((m, i) =>
            i === prev.length - 1 && m.role === 'shell' && m.streaming
              ? { ...m, streaming: false, status: 'done', exitCode: code, id: msg.id != null ? msg.id : m.id }
              : m
          ));
          shellBuf.current = [];
        }

        if (msg.type === 'shell_error') {
          shellBuf.current.push({ stream: 'stderr', text: '[error] ' + (msg.content || '') + '\n' });
          const rendered = shellBuf.current.map(s => s.stream === 'stderr' ? '[stderr] ' + s.text : s.text).join('');
          setMessages(prev => prev.map((m, i) =>
            i === prev.length - 1 && m.role === 'shell' && m.streaming
              ? { ...m, content: rendered }
              : m
          ));
        }

        if (msg.type === 'shell_result') {
          setMessages((prev) => {
            const id = msg.id;
            const content = msg.content != null ? String(msg.content) : '';
            let found = false;
            const next = prev.map((m) => {
              if (found) return m;
              if (id != null && m.id === id) {
                found = true;
                return { ...m, role: 'shell', content, html: null, streaming: false, status: 'done' };
              }
              return m;
            });
            if (found) return next;
            for (let i = next.length - 1; i >= 0; i--) {
              if (next[i].role === 'shell' && next[i].status === 'pending') {
                const copy = [...next];
                copy[i] = { ...copy[i], id: id != null ? id : copy[i].id, content, html: null, streaming: false, status: 'done' };
                return copy;
              }
            }
            return [...next, { role: 'shell', id: id != null ? id : null, content, html: null, streaming: false, status: 'done' }];
          });
        }
      };

      ws.onerror = (evt) => {
        console.error('[ws] 連線錯誤', evt);
      };

      ws.onclose = (evt) => {
        if (codexModeRequest.current?.ws === ws) clearCodexModeRequest();
        if (queueRunNowRef.current?.ws === ws) clearQueueRunNow();
        if (queueBatchRef.current?.ws === ws) finishBatch(queueBatchRef.current, new Error('連線中斷，批次結果未確認；請查看佇列'));
        clearTimeout(openTimer);
        clearTimeout(syncTimer);
        console.warn('[ws] 連線關閉', evt.code, evt.reason);
        for (const [id, request] of inputRequestsRef.current) {
          if (request.ws !== ws) continue;
          clearTimeout(request.timer);
          request.reject(new Error('連線中斷，草稿已保留；請確認歷史或佇列後再重試'));
          inputRequestsRef.current.delete(id);
        }
        for (const [id, request] of queueEditRequestsRef.current) {
          if (request.ws !== ws) continue;
          clearTimeout(request.timer);
          request.reject(new Error('連線中斷，草稿已保留；請確認佇列後再重試'));
          queueEditRequestsRef.current.delete(id);
        }
        if (!isCurrent() || wsRef.current !== ws) return;
        setConnected(false);
        setSideQuestion(sideDisconnected);
        setQuestion(prev => prev?.native ? null : prev);
        const scheduleReconnect = () => {
          const delay = Math.min(400 * 2 ** attempt, 3000);
          attempt += 1;
          reconnectTimerRef.current = setTimeout(() => {
            reconnectTimerRef.current = null;
            connectWS();
          }, delay);
        };
        if (isGuest && (shareEndedRef.current || evt.code === 4001)) return;
        // 驗證與重連並行；HTTP 探測故障不能擋住下一次 WS 嘗試。
        scheduleReconnect();
        if (isGuest || !everConnected || evt.code === 1008) {
          apiFetch(isGuest ? '/guest/me' : '/sessions').then(res => {
            if (!isCurrent() || wsRef.current !== ws) return;
            if (res.status === 401 || res.status === 403) clearReconnectTimer();
          }).catch(() => {});
        }
      };
    };

    init();

    // 手機休眠或切換網路後，socket 可能仍回報 OPEN 但其實已斷，送出要等 15 秒才失敗。
    // 在背景超過 30 秒後回到前景、或網路恢復時，送一個 ping；5 秒內沒收到任何訊息就關掉連線，走既有的重連與 sync。
    const LIVENESS_AFTER_HIDDEN_MS = 30000;
    const LIVENESS_TIMEOUT_MS = 5000;
    let hiddenAt = document.hidden ? Date.now() : 0;
    const checkLiveness = (w) => {
      if (liveness) return;
      try {
        w.send(JSON.stringify({ type: 'ping' }));
      } catch (_) {
        try { w.close(); } catch (_) {}
        return;
      }
      liveness = {
        ws: w,
        timer: setTimeout(() => {
          liveness = null;
          if (wsRef.current === w && w.readyState === WebSocket.OPEN) {
            console.warn('[ws] 存活檢查逾時，重新連線');
            try { w.close(); } catch (_) {}
          }
        }, LIVENESS_TIMEOUT_MS),
      };
    };

    // 回到前景／網路恢復時，若沒有活著的連線就立即重連，不等重試計時器。
    const wake = (evt) => {
      if (document.hidden) {
        if (!hiddenAt) hiddenAt = Date.now();
        return;
      }
      const hiddenFor = hiddenAt ? Date.now() - hiddenAt : 0;
      hiddenAt = 0;
      if (!wsStarted || !isCurrent() || guestSnapshot || shareEndedRef.current) return;
      const w = wsRef.current;
      if (!w || w.readyState === WebSocket.CLOSED || w.readyState === WebSocket.CLOSING) {
        attempt = 0;
        connectWS();
        return;
      }
      if (w.readyState === WebSocket.OPEN && (evt?.type === 'online' || hiddenFor >= LIVENESS_AFTER_HIDDEN_MS)) {
        checkLiveness(w);
      }
    };
    document.addEventListener('visibilitychange', wake);
    window.addEventListener('online', wake);

    return () => {
      clearQueueRunNow();
      document.removeEventListener('visibilitychange', wake);
      window.removeEventListener('online', wake);
      if (liveness) { clearTimeout(liveness.timer); liveness = null; }
      cancelled = true;
      clearTimeout(deltaTimer);
      if (codexModeRequest.current?.ws?._gen === effectGen) clearCodexModeRequest();
      if (queueBatchRef.current?.ws?._gen === effectGen) finishBatch(queueBatchRef.current, new Error('連線已切換，批次結果未確認'));
      if (initCtl) initCtl.abort();
      tgAbortRequest();
      clearReconnectTimer();
      for (const [id, request] of inputRequestsRef.current) {
        if (request.ws._gen !== effectGen) continue;
        clearTimeout(request.timer);
        request.reject(new Error('連線已切換，草稿已保留'));
        inputRequestsRef.current.delete(id);
      }
      for (const [id, request] of queueEditRequestsRef.current) {
        if (request.ws._gen !== effectGen) continue;
        clearTimeout(request.timer);
        request.reject(new Error('連線已切換，草稿已保留'));
        queueEditRequestsRef.current.delete(id);
      }
      if (wsRef.current && wsRef.current._gen === effectGen) {
        wsRef.current.close();
        wsRef.current = null;
      }
    };
  }, [timelineSession]);

  /** 中止進行中的較早頁請求並使其回應失效（換 session／scope）。 */
  function tgAbortRequest() {
    tgGenRef.current += 1;
    if (tgReqRef.current) tgReqRef.current.controller.abort();
    tgReqRef.current = null;
  }

  /**
   * 使用者要求時取一頁較早訊息（頂部控制／到頂手勢），每次至多一頁、單頁 inflight 去重，不因 has_more 自動連抓。
   * 失敗只顯示可重試的錯誤，不會變成到頂；429 在 retryAt 前不發請求；needsInit（初載失敗／游標失效／scope 變更）改取最新頁。
   */
  const loadOlder = useCallback(async () => {
    if (!isTG) {
      const p = historyPagingRef.current;
      if (!p || p.loading || !p.hasMore || !p.nextCursor || tgReqRef.current) return;
      const sid = activeSessionRef.current;
      const gen = tgGenRef.current;
      const controller = new AbortController();
      tgReqRef.current = { controller };
      setHistoryPaging(prev => ({ ...prev, loading: true, error: null }));
      const stale = () => tgGenRef.current !== gen || activeSessionRef.current !== sid;
      try {
        const res = await apiFetch(`/sessions/${sid}/messages?limit=100&before=${p.nextCursor}`, { signal: controller.signal });
        if (!res.ok) throw new Error('較早訊息載入失敗，請重試');
        const rawRows = await res.json();
        if (stale()) return;
        if (!Array.isArray(rawRows)) throw new Error('無法讀取較早訊息');
        const rows = visibleChatMessages(rawRows);
        const mapped = rows.map(mapMessageRow);
        mergeAutoAllowCounts(autoAllowCountRef.current, mapped);
        setMessages(prev => {
          const ids = new Set(prev.map(m => m.id));
          return [...mapped.filter(m => !ids.has(m.id)), ...prev];
        });
        setHistoryPaging({ nextCursor: rawRows[0]?.id || null, hasMore: rawRows.length === 100, loading: false });
      } catch (err) {
        if (!stale() && !controller.signal.aborted) setHistoryPaging(prev => ({ ...prev, loading: false, error: { message: err.message } }));
      } finally {
        if (tgReqRef.current?.controller === controller) tgReqRef.current = null;
      }
      return;
    }
    const p = tgPagingRef.current;
    if (!p || tgReqRef.current) return;
    if (p.retryAt && Date.now() < p.retryAt) return;
    if (!p.needsInit && (p.hasMore === false || !p.nextCursor)) return;
    const sid = activeSessionRef.current;
    const gen = tgGenRef.current;
    const controller = new AbortController();
    tgReqRef.current = { controller };
    setTgPaging((prev) => prev && { ...prev, loading: true, error: null });
    const stale = () => tgGenRef.current !== gen || activeSessionRef.current !== sid;
    const fail = (e) => setTgPaging((prev) => prev && { ...prev, loading: false, error: { message: e.message }, retryAt: e.retryAt, needsInit: prev.needsInit || e.needsInit });
    try {
      const res = await apiFetch(
        `/sessions/${sid}/messages?pagination=telegram&limit=50${p.needsInit ? '' : `&before=${encodeURIComponent(p.nextCursor)}`}`,
        { signal: controller.signal });
      if (stale()) return;
      if (!res.ok) {
        let body = null;
        try { body = await res.json(); } catch (_) {}
        if (stale()) return;
        fail(tgPageError(res.status, body, res.headers && res.headers.get('Retry-After'), Date.now()));
        return;
      }
      const data = await res.json();
      if (stale()) return;
      if (!data || !Array.isArray(data.messages)) { fail(tgPageError(0, null, null, Date.now())); return; }
      // 只收目前已驗證 scope 的列；依穩定識別併入，已載入的頁與 live 都保留。
      const rows = tgFilterScope(data.messages.map(mapMessageRow), tgScopeRef.current);
      setMessages((prev) => tgMergeList(prev, rows));
      setTgPaging((prev) => prev && {
        ...prev, nextCursor: data.next_cursor || null, hasMore: !!data.has_more,
        syncState: data.sync_state || prev.syncState, loading: false, error: null, needsInit: false, retryAt: 0,
      });
    } catch (err) {
      if (stale() || (err && err.name === 'AbortError')) return;
      fail(tgPageError(0, null, null, Date.now()));
    } finally {
      if (tgReqRef.current && tgReqRef.current.controller === controller) tgReqRef.current = null;
    }
  }, [isTG]);

  const send = useCallback((obj) => {
    const ws = wsRef.current;
    if (!session?.id || !ws || ws.readyState !== 1) return false;
    if (ws._sessionId !== activeSessionRef.current || ws._sessionId !== session.id) return false;
    const runNow = obj.type === 'queue_run_now';
    if ((runNow || obj.type === 'queue_remove' || obj.type === 'queue_resume') && queueOperationPending()) return false;
    try {
      if (obj.type === 'queue_remove' || obj.type === 'queue_resume') {
        const pending = { ws, sessionId: session.id, type: obj.type, id: obj.id };
        pending.timer = setTimeout(() => {
          finishBatch(pending, new Error('佇列操作結果未確認，請查看佇列'));
        }, 25000);
        queueBatchRef.current = pending; setQueueBatching(true);
      }
      ws.send(JSON.stringify(obj));
      if (runNow) {
        const pending = {
          ws,
          id: obj.id,
          sessionId: session.id,
          timer: null,
        };
        pending.timer = setTimeout(() => {
          if (
            queueRunNowRef.current === pending &&
            queueRunNowRef.current.ws === ws &&
            queueRunNowRef.current.sessionId === session.id
          ) {
            clearQueueRunNow(pending);
            showToast('執行結果尚未確認，請查看佇列後再試', { error: true, duration: 3000 });
          }
        }, 25000);
        queueRunNowRef.current = pending;
        setQueueRunNowId(obj.id);
      }
      return true;
    } catch (_) { if (queueBatchRef.current?.ws === ws) finishBatch(queueBatchRef.current); return false; }
  }, [session.id]);

  const submitInput = useCallback((data, attachmentIds, requestId = newInputRequestID(), route = 'input') => new Promise((resolve, reject) => {
    const type = route === 'steer' ? 'steer' : 'input';
    if (typeof socketPayloadError === 'function') {
      const error = socketPayloadError({ type, data, attachment_ids:attachmentIds, request_id:requestId });
      if (error) { reject(new Error(error)); return; }
    }
    setPluginState((s) => pluginSent(s, session.id, requestId));
    const ws = wsRef.current;
    const timer = setTimeout(() => {
      inputRequestsRef.current.delete(requestId);
      reject(new Error('尚未收到送出確認，可使用原訊息重試確認'));
    }, 15000);
    inputRequestsRef.current.set(requestId, { ws, resolve, reject, timer });
    if (!send({ type, data, attachment_ids: attachmentIds, request_id: requestId })) {
      clearTimeout(timer);
      inputRequestsRef.current.delete(requestId);
      // notSent：訊息根本沒送到伺服器，重新連上後可以安全地自動補送。
      reject(Object.assign(new Error('尚未連線，連上後會自動送出'), { notSent: true }));
    }
  }), [send, session.id]);

  const editQueuedMessage = useCallback((id, previous, content, requestId = `qedit-${Date.now()}-${Math.random().toString(36).slice(2)}`) => new Promise((resolve, reject) => {
    if (typeof socketPayloadError === 'function') {
      const error = socketPayloadError({ type: 'queue_edit', id, request_id: requestId, previous, content });
      if (error) { reject(new Error(error)); return; }
    }
    const ws = wsRef.current;
    if (queueOperationPending()) { reject(new Error('佇列操作處理中')); return; }
    if (!ws || ws.readyState !== 1 || ws._sessionId !== activeSessionRef.current || ws._sessionId !== session.id) {
      reject(new Error('連線中斷，草稿已保留；請確認佇列後再重試'));
      return;
    }
    const timer = setTimeout(() => {
      queueEditRequestsRef.current.delete(requestId);
      reject(Object.assign(new Error('編輯確認逾時，請查看佇列後再試'), { code: 'timeout' }));
    }, 25000);
    queueEditRequestsRef.current.set(requestId, { ws, sessionId: session.id, id, resolve, reject, timer });
    try {
      ws.send(JSON.stringify({ type: 'queue_edit', id, request_id: requestId, previous, content }));
    } catch (_) {
      clearTimeout(timer);
      queueEditRequestsRef.current.delete(requestId);
      reject(new Error('連線中斷，操作未送出，請稍後再試'));
    }
  }), [session.id]);

  const changeQueueBatch = useCallback((items, batchId) => new Promise((resolve, reject) => {
    const ws = wsRef.current;
    if (queueOperationPending() || isGuest || !ws || ws.readyState !== 1 || ws._sessionId !== session.id || activeSessionRef.current !== session.id) {
      reject(new Error('連線中斷或佇列操作處理中')); return;
    }
    const requestId = newInputRequestID();
    const pending = { ws, sessionId: session.id, requestId, resolve, reject };
    pending.timer = setTimeout(() => finishBatch(pending, new Error('25秒未確認批次結果，輸入已保留；請查看佇列，不會自動重送')), 25000);
    queueBatchRef.current = pending; setQueueBatching(true);
    try { ws.send(JSON.stringify(batchId ? { type: 'queue_batch_cancel', request_id: requestId, batch_id: batchId } :
      { type: 'queue_batch', request_id: requestId, items: items.map(q => ({ id: q.id, previous: q.content || '' })) })); }
    catch (_) { finishBatch(pending, new Error('批次操作未送出，輸入已保留')); }
  }), [session.id, isGuest]);

  const flushPendingModes = useCallback(() => {
    // 訪客不改動擁有者的權限／模型／輸入模式設定（UI 也沒有這些控制項）。
    if (isGuest) return true;
    const wantPerm = normalizePermMode(agentType, mode);
    const wantInput = inputMode === 'shell' || inputMode === 'agent' ? inputMode : 'agent';
    if (showPermModeSelect && wantPerm !== serverPermAppliedRef.current) {
      if (!send({ type: 'set_mode', mode: wantPerm })) return false;
      serverPermAppliedRef.current = wantPerm;
    }
    if (wantInput !== serverInputAppliedRef.current) {
      if (!send({ type: 'set_input_mode', mode: wantInput })) return false;
      serverInputAppliedRef.current = wantInput;
    }
    if (modelSel !== serverModelAppliedRef.current) {
      if (!send({ type: 'set_model', model: modelSel })) return false;
      serverModelAppliedRef.current = modelSel;
    }
    if (showEffortSelect && effortSel !== serverEffortAppliedRef.current) {
      if (!send({ type: 'set_effort', effort: effortSel })) return false;
      serverEffortAppliedRef.current = effortSel;
    }
    return true;
  }, [send, isGuest, agentType, mode, inputMode, showPermModeSelect, modelSel, effortSel, showEffortSelect]);

  /** 改設定立即存到後端；只改畫面的話，切換會話就會遺失。連線中斷時回 false 且不改畫面。 */
  const saveSetting = useCallback((kind, value) => {
    // 輸入模式可能被後端拒絕（忙碌中），applied 等 input_mode_changed 回來才更新。
    const [type, field, apply, applied] = {
      mode: ['set_mode', 'mode', setMode, serverPermAppliedRef],
      model: ['set_model', 'model', setModelSel, serverModelAppliedRef],
      effort: ['set_effort', 'effort', setEffortSel, serverEffortAppliedRef],
      input: ['set_input_mode', 'mode', setInputMode, null],
    }[kind];
    if (!send({ type, [field]: value })) return false;
    if (applied) applied.current = value;
    apply(value);
    return true;
  }, [send]);

  const handleQuotaRefresh = useCallback(() => {
    if (quotaRefreshing) return;
    if (!send({ type: 'refresh_quota' })) {
      showToast('連線中斷，無法更新用量', { error: true, duration: 2500 });
      return;
    }
    setQuotaRefreshing(true);
    quotaTimerRef.current = setTimeout(() => {
      quotaTimerRef.current = null;
      setQuotaRefreshing(false);
      showToast('用量更新逾時', { error: true, duration: 2500 });
    }, 10000);
  }, [quotaRefreshing, agentType, send]);

  useEffect(() => () => clearTimeout(quotaTimerRef.current), []);

  const commitPermMode = useCallback((newMode) => saveSetting('mode', normalizePermMode(agentType, newMode)), [agentType, saveSetting]);

  const changeCodexMode = (next) => {
    if (agentType !== 'codex' || isGuest || codexModeRequest.current || next === codexMode) return;
    const id = newInputRequestID();
    if (!send({ type: 'set_codex_mode', mode: next, request_id: id })) {
      showToast('連線中斷，Codex 模式未切換', { error: true });
      return;
    }
    const ws = wsRef.current;
    codexModeRequest.current = { ws, id, timer: setTimeout(() => {
      clearCodexModeRequest();
      showToast('Codex 模式切換尚未確認，請稍後再試', { error: true });
    }, 65000) };
    setCodexModePending(true);
  };

  const visiblePreview = cacheEnabled && isCurrentTimeline && !histLoaded &&
    generation === sessionTimelineAuthGen ? preview : null;
  return {
    messages: visiblePreview?.messages ?? messages,
    state,
    codexMode, codexModePending, changeCodexMode,
    accountOffer, setAccountOffer,
    permTools, setPermTools, permRetryTools, permNoAllow,
    question, questionError, secretState,
    pluginState, setPluginState,
    sideSupported, sideQuestion, setSideQuestion,
    mode, setMode,
    modelSel, setModelSel,
    effortSel, setEffortSel,
    histLoaded: histLoaded || !!visiblePreview,
    syncedSessionId, syncCount,
    tgPaging, historyPaging, loadOlder,
    connected,
    inputMode, setInputMode,
    shellType,
    shellPendingCmd, setShellPendingCmd,
    shellRequest,
    quota, quotaRefreshing,
    sessionModel,
    liveActivity,
    runStartedAt,
    queue, queuePaused, queueDelivery, queueRunNowId, quotaResume, lingering, replyFallback, steerSupported, taskReportWaiting, pauseReason,
    send,
    submitInput,
    editQueuedMessage, changeQueueBatch, queueBatching, queueOperationPending,
    flushPendingModes,
    handleQuotaRefresh,
    commitPermMode,
    saveSetting,
    online,
    shareEnded,
  };
}
