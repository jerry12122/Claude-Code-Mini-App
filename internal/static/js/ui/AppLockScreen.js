// App 鎖定畫面：整頁蓋住，背景不顯示任何會話內容。解鎖用原本的網頁密碼。
function AppLockScreen({ onUnlock }) {
  const [pwd, setPwd] = useState('');
  const [show, setShow] = useState(false);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const inputRef = useRef(null);

  const submit = async (event) => {
    event?.preventDefault();
    if (!pwd || loading) return;
    if (new TextEncoder().encode(pwd).length > 72) { setError('密碼不可超過 72 個 UTF-8 位元組'); return; }
    setLoading(true);
    setError('');
    try {
      await onUnlock(pwd);
    } catch (err) {
      setPwd('');
      if (err.code === 'app_lock_wrong_password' && err.remaining > 0) setError(`密碼錯誤，還可以再試 ${err.remaining} 次`);
      else if (err.code === 'app_lock_blocked' && err.blockedUntil) setError(`密碼錯誤次數過多，請在 ${new Date(err.blockedUntil).toLocaleTimeString()} 後再試`);
      else setError(err.message || '解鎖失敗，請稍後重試');
      inputRef.current?.focus();
    } finally {
      setLoading(false);
    }
  };

  return (
    <main className="flex items-center justify-center h-app">
      <form className="w-72 space-y-4" onSubmit={submit}
        onKeyDown={(e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); }}>
        <div className="text-center">
          <div className="flex flex-col items-center gap-2 mb-1">
            <div className="w-10 h-10 rounded-[10px] bg-gradient-to-br from-violet-500 to-fuchsia-600 flex items-center justify-center" aria-hidden>
              <div className="w-3.5 h-3.5 rounded-[3px] bg-white" />
            </div>
            <h1 className="ra-display text-2xl" style={{ color: 'oklch(var(--ra-t1))' }}>已鎖定</h1>
          </div>
          <div className="text-gray-400 text-sm">輸入網頁密碼解鎖</div>
        </div>
        <input
          ref={inputRef}
          type={show ? 'text' : 'password'}
          name="password"
          aria-label="網頁密碼"
          autoComplete="current-password"
          autoCorrect="off"
          autoCapitalize="none"
          spellCheck={false}
          value={pwd}
          onChange={(e) => { setPwd(e.target.value); setError(''); }}
          placeholder="密碼"
          autoFocus
          aria-describedby="app-lock-error"
          className="w-full bg-gray-800 border border-gray-700 rounded-lg px-4 py-2.5 text-sm text-gray-200 placeholder-gray-500 focus:outline-none focus:border-violet-600"
        />
        <button type="button" aria-pressed={show} onClick={() => setShow(!show)} className="text-gray-400 text-xs">
          {show ? '隱藏密碼' : '顯示密碼'}
        </button>
        <div id="app-lock-error" role="status" aria-live="polite" className="text-red-400 text-xs text-center">{error}</div>
        <button type="submit" disabled={loading || !pwd}
          className="w-full py-2.5 bg-violet-600 hover:bg-violet-500 disabled:opacity-40 text-white rounded-lg text-sm font-medium">
          {loading ? '驗證中…' : '解鎖'}
        </button>
        <p className="text-gray-400 text-xs text-center">忘記密碼時，請在執行伺服器的電腦上改 config.yaml 或重跑設定精靈重設網頁密碼。</p>
      </form>
    </main>
  );
}
