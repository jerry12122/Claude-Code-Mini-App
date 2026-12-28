// 語音輸入的麥克風按鈕、錄音列與訊息列；聊天輸入框與設定頁的試錄共用。流程在 hooks/useVoiceInput.js。

const VOICE_BARS = 128; // 放不下的從左邊裁掉

function voiceAnnouncement({ phase, message, done }) {
  if (phase === 'asking') return '等待麥克風權限';
  if (phase === 'recording') return '錄音中';
  if (phase === 'working') return message || '正在辨識';
  if (phase === 'failed') return `辨識失敗：${message}`;
  return done ? '辨識完成' : message;
}

function VoiceElapsed({ since }) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(timer);
  }, []);
  const seconds = Math.max(0, Math.floor((now - since) / 1000));
  return <span className="shrink-0 text-xs tabular-nums text-ra-t3">{Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, '0')}</span>;
}

/** 聲波：最新的音量在最右邊。直接改 DOM，不必每次重繪元件；讀不到音量時維持一排點，錄音照常。 */
function VoiceWave({ stream }) {
  const ref = useRef(null);
  useEffect(() => {
    if (!stream || !window.AudioContext) return undefined;
    let audio, timer;
    try {
      audio = new AudioContext();
      audio.resume().catch(() => {});
      const analyser = audio.createAnalyser();
      analyser.fftSize = 1024;
      audio.createMediaStreamSource(stream).connect(analyser);
      const samples = new Uint8Array(analyser.fftSize);
      const levels = new Array(VOICE_BARS).fill(0);
      timer = setInterval(() => {
        analyser.getByteTimeDomainData(samples);
        levels.shift(); levels.push(voiceLevel(samples));
        [...(ref.current?.children || [])].forEach((bar, i) => { bar.style.height = `${3 + levels[i] * 25}px`; });
      }, 70);
    } catch (_) {}
    return () => { clearInterval(timer); audio?.close().catch(() => {}); };
  }, [stream]);
  return (
    <span ref={ref} className="ra-voice-wave" aria-hidden="true">
      {Array.from({ length: VOICE_BARS }, (_, i) => <i key={i} />)}
    </span>
  );
}

/** 錄音列：✕ 取消、聲波、停止並辨識。children 放在最右邊（輸入框的送出鈕）。 */
function VoiceBar({ voice, children }) {
  const { phase, message, startedAt } = voice.state;
  const recording = phase === 'recording';
  const stopRef = useRef(null);
  // 麥克風按鈕被這一列取代，焦點要接到停止鈕，鍵盤才能接著按。
  useEffect(() => { if (recording && document.activeElement === document.body) stopRef.current?.focus({ preventScroll: true }); }, [recording]);
  return (
    <div className="ra-voice-bar">
      <button type="button" className="ra-voice-btn" aria-label="取消" title="取消" onClick={voice.cancel}><RaIcon name="close" className="h-5 w-5" /></button>
      {recording
        ? <><VoiceWave stream={voice.getStream()} /><VoiceElapsed since={startedAt} /></>
        : <span className="min-w-0 flex-1 animate-pulse text-center text-[13px] text-ra-t3 motion-reduce:animate-none">{phase === 'asking' ? '等待麥克風權限…' : `${message || '正在辨識'}…`}</span>}
      {recording && <button type="button" ref={stopRef} className="ra-voice-btn" aria-label="結束錄音" title="結束錄音" onClick={voice.stop}>
        <svg viewBox="0 0 24 24" fill="currentColor" className="h-5 w-5" aria-hidden="true"><rect x="5" y="5" width="14" height="14" rx="3" /></svg>
      </button>}
      {children}
    </div>
  );
}

/** 失敗與提示訊息，以及讀給螢幕閱讀器的狀態。 */
function VoiceStatus({ voice }) {
  const { phase, message, settings } = voice.state;
  const failed = phase === 'failed';
  return (<>
    <span role="status" className="sr-only">{voiceAnnouncement(voice.state)}</span>
    {(failed || (phase === 'idle' && message)) && (
      <div className={`mb-2 flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border px-3 py-2 text-[13px] leading-5 text-ra-t2 ${failed ? 'border-amber-700/50' : 'border-ra-line'}`}>
        <span className="min-w-0 flex-1 basis-40">{message}</span>
        <span className="flex shrink-0 items-center gap-2">
          {failed && settings && <button type="button" className="ra-btn"
            onClick={() => window.dispatchEvent(new CustomEvent('miniapp:open-settings', { detail: { section: 'plugins' } }))}>開啟設定</button>}
          {failed && <button type="button" className="ra-btn" onClick={voice.retry}>重試</button>}
          <button type="button" className="ra-btn" onClick={voice.cancel}>{failed ? '捨棄' : '關閉'}</button>
        </span>
      </div>
    )}
  </>);
}

/** 輸入框的麥克風：按下後，輸入框下排換成錄音列。 */
function VoiceButton({ voice, disabled = false }) {
  if (!voice.visible) return null;
  return (
    <button type="button" aria-label="語音輸入" title="語音輸入" onClick={voice.start} disabled={disabled}
      className="shrink-0 flex items-center justify-center w-8 h-8 rounded-[8px] text-ra-t3 transition-colors hover:bg-ra-raised hover:text-violet-300 disabled:opacity-40">
      <RaIcon name="mic" className="h-4 w-4" />
    </button>
  );
}
