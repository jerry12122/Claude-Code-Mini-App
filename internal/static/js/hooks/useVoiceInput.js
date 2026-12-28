// 語音輸入的錄音流程：開始、結束、取消、辨識、重試，以及把文字放回開始錄音的會話。
// 錄音器放在元件外面，換會話後辨識仍會完成。測試：scripts/voice-input.test.cjs。

const VOICE_LIMIT_MS = 180000;
// 伺服器自己有 60 秒上限，這裡另外留時間給上傳。
const VOICE_REQUEST_MS = 120000;
const VOICE_IDLE = { phase: 'idle', message: '' };
const VOICE_SETTINGS_CODES = ['voice_not_configured', 'voice_key_rejected', 'voice_login_required', 'voice_model_unavailable'];

function voiceMicError(err) {
  if (err?.name === 'NotAllowedError') return '沒有麥克風權限，請在瀏覽器或系統設定允許後再試一次';
  if (err?.name === 'NotFoundError') return '找不到麥克風';
  return '無法開始錄音，請確認麥克風沒有被其他程式占用';
}

/** 正在等權限、錄音或辨識；這時輸入框下排換成錄音列。 */
function voiceActive({ phase }) {
  return phase === 'asking' || phase === 'recording' || phase === 'working';
}

/** 一段取樣的音量，0 到 1。說話時的振幅多半很小，開根號後聲波才看得出起伏。 */
function voiceLevel(samples) {
  let sum = 0;
  for (const v of samples) sum += ((v - 128) / 128) ** 2;
  return samples.length ? Math.min(1, Math.sqrt(Math.sqrt(sum / samples.length)) * 2.2) : 0;
}

/**
 * 一次只處理一段錄音。phase：idle、asking（等權限）、recording、working（辨識中）、failed（錄音保留，可重試）。
 * deliver(text, waitedMs) 收到辨識出的文字；取消後不會再呼叫。
 */
function createVoiceRecorder(deliver) {
  let state = VOICE_IDLE;
  let run = 0; // 每次開始或取消就加一，讓舊的非同步結果失效
  let recorder = null, stream = null, timer = 0, blob = null, request = null;
  let prepared = Promise.resolve();
  const listeners = new Set();
  const set = (next) => { state = { ...VOICE_IDLE, ...next }; listeners.forEach((fn) => fn()); };
  const closeMic = (s) => s.getTracks().forEach((track) => track.stop());
  const onHidden = () => { if (document.hidden) stop(); };
  const release = () => {
    clearTimeout(timer);
    document.removeEventListener('visibilitychange', onHidden);
    if (stream) closeMic(stream);
    stream = null; recorder = null;
  };
  // 等預備的請求回來再放棄，否則兩個請求可能前後顛倒，留下沒人用的程序。
  const dropPrepared = () => { prepared.then(() => apiFetch('/voice/prepare', { method: 'DELETE' })).catch(() => {}); };

  const send = async (message = '') => {
    const mine = run, began = Date.now();
    set({ phase: 'working', message });
    request = new AbortController();
    try {
      const res = await apiFetch('/voice/transcriptions', {
        method: 'POST', headers: { 'Content-Type': blob.type }, body: blob, timeoutMs: VOICE_REQUEST_MS, signal: request.signal,
      });
      const body = await res.json().catch(() => ({}));
      if (mine !== run) return;
      if (!res.ok || typeof body.text !== 'string') throw Object.assign(new Error(body.error || '辨識失敗，請重試'), { code: body.code });
      blob = null;
      const text = body.text.trim();
      set(text ? { done: true } : { message: '沒聽到內容' });
      if (text) deliver(text, Date.now() - began);
    } catch (err) {
      if (mine !== run) return;
      set({
        phase: 'failed',
        message: err.name === 'TypeError' ? '送不到伺服器，請檢查連線後重試' : err.message || '辨識失敗，請重試',
        settings: VOICE_SETTINGS_CODES.includes(err.code),
      });
      onFailed();
    }
  };
  let onFailed = () => {};

  const start = async () => {
    if (state.phase !== 'idle' && state.phase !== 'failed') return;
    const mine = ++run;
    blob = null;
    set({ phase: 'asking' });
    prepared = apiFetch('/voice/prepare', { method: 'POST' }).catch(() => {});
    const chunks = [];
    try {
      const mic = await navigator.mediaDevices.getUserMedia({ audio: true });
      if (mine !== run) { closeMic(mic); return; }
      stream = mic;
      if (document.hidden) throw Object.assign(new Error(), { text: '頁面已切到背景，沒有開始錄音' });
      const rec = recorder = new MediaRecorder(mic);
      rec.ondataavailable = (e) => { if (e.data?.size) chunks.push(e.data); };
      // 麥克風被拔掉時錄音器會自己停，所以收尾一律放在 onstop。
      rec.onstop = () => {
        if (mine !== run) return;
        const message = state.message;
        release();
        blob = new Blob(chunks, { type: rec.mimeType || chunks[0]?.type || '' });
        if (blob.size) { send(message); return; }
        blob = null;
        dropPrepared();
        set({ message: '沒有錄到聲音' });
      };
      rec.start();
    } catch (err) {
      if (mine !== run) return;
      release();
      dropPrepared();
      set({ message: err.text || voiceMicError(err) });
      return;
    }
    document.addEventListener('visibilitychange', onHidden);
    timer = setTimeout(() => stop('已錄滿三分鐘，正在辨識'), VOICE_LIMIT_MS);
    set({ phase: 'recording', startedAt: Date.now() });
  };

  const stop = (message = '') => {
    if (state.phase !== 'recording') return;
    recorder.stop();
    release();
    set({ phase: 'working', message });
  };

  /** 取消錄音或辨識、捨棄失敗的錄音、收起訊息，都回到閒置。 */
  const cancel = () => {
    const phase = state.phase;
    run += 1;
    blob = null;
    if (recorder && recorder.state !== 'inactive') recorder.stop();
    release();
    if (phase === 'working') request?.abort();
    if (phase === 'asking' || phase === 'recording') dropPrepared();
    set({});
  };

  return {
    getState: () => state,
    getStream: () => stream,
    subscribe: (fn) => { listeners.add(fn); return () => listeners.delete(fn); },
    start, cancel,
    stop: () => stop(),
    retry: () => { if (state.phase === 'failed' && blob) send(); },
    set onFailed(fn) { onFailed = fn; },
  };
}

/** 把文字放在游標處，或取代選取的部分。 */
function insertTranscript(value, start, end, text) {
  return { text: value.slice(0, start) + text + value.slice(end), cursor: start + text.length };
}

const voiceRecorders = new Map();

/** 每個會話一個錄音器。view 是開著的輸入框；沒開時文字接在該會話的草稿後面。 */
function voiceRecorderFor(sessionId) {
  let rec = voiceRecorders.get(sessionId);
  if (rec) return rec;
  rec = createVoiceRecorder((text) => {
    if (rec.view) { rec.view(text); return; }
    appendComposerDraft(sessionId, text);
    showToast('語音文字已加到原會話的草稿', { duration: 3000 });
  });
  rec.onFailed = () => { if (!rec.view) showToast('語音辨識失敗，錄音留在原會話，回去可以重試', { error: true, duration: 5000 }); };
  rec.view = null;
  rec.leave = () => {
    rec.view = null;
    if (['asking', 'recording'].includes(rec.getState().phase)) rec.cancel();
  };
  voiceRecorders.set(sessionId, rec);
  return rec;
}

function useVoiceRecorder(rec) {
  return { ...rec, state: React.useSyncExternalStore(rec.subscribe, rec.getState) };
}

function useVoiceInput(sessionId, { guest, inputMode, textareaRef, setInput }) {
  const { settings } = useVoiceSettings(!guest);
  const rec = voiceRecorderFor(sessionId);
  const voice = useVoiceRecorder(rec);
  const visible = voiceButtonVisible({ settings, guest, inputMode, recordable: voiceRecordable() });
  const insertRef = useRef(null);
  insertRef.current = (text) => {
    const el = textareaRef.current;
    let cursor = 0;
    // 等文字真的進輸入框才移動游標，否則位置會錯。
    ReactDOM.flushSync(() => setInput((value) => {
      const next = insertTranscript(value, el?.selectionStart ?? value.length, el?.selectionEnd ?? value.length, text);
      cursor = next.cursor;
      return next.text;
    }));
    // 只移動游標、不搶焦點，手機才不會彈出鍵盤。
    el?.setSelectionRange(cursor, cursor);
  };
  useEffect(() => {
    rec.view = (text) => insertRef.current(text);
    return rec.leave;
  }, [rec]);
  // 錄音中按鈕若消失（關掉語音、切到 Shell），就沒有地方可以結束，直接取消。
  useEffect(() => {
    if (!visible && ['asking', 'recording'].includes(rec.getState().phase)) rec.cancel();
  }, [visible, rec]);
  // 錄音列收起後，剛才按的鈕也不見了。用滑鼠鍵盤時把焦點還給輸入框；觸控不搶焦點，免得彈出鍵盤。
  const active = voiceActive(voice.state);
  const wasActive = useRef(false);
  useEffect(() => {
    if (wasActive.current && !active && document.activeElement === document.body && window.matchMedia('(pointer: fine)').matches) {
      textareaRef.current?.focus({ preventScroll: true });
    }
    wasActive.current = active;
  }, [active]);
  return { ...voice, visible, active };
}
