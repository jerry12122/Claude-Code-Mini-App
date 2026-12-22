// 只由已驗證網頁 Bearer 的一般設定顯示；真正權限仍由 server 驗證。
function PasswordSettings() {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [showCurrent, setShowCurrent] = useState(false);
  const [showNext, setShowNext] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const currentRef = useRef(null), nextRef = useRef(null);
  const posting = useRef(false);
  const submit = async (event) => {
    event.preventDefault();
    if (posting.current) return;
    const validation = setupPasswordError(next);
    if (validation) { setError(validation); nextRef.current?.focus(); return; }
    if (new TextEncoder().encode(current).length > 72) { setError('目前密碼不可超過 72 個 UTF-8 位元組'); currentRef.current?.focus(); return; }
    posting.current = true;
    setSaving(true); setError('');
    try {
      await changeWebPassword(current, next);
      setCurrent(''); setNext('');
    } catch (err) {
      setError(err.message || '密碼未儲存，請稍後重試');
      (err.code === 'current_password_invalid' ? currentRef : nextRef).current?.focus();
    } finally { posting.current = false; setSaving(false); }
  };
  return (
    <form method="POST" action={resolveApiUrl('/auth/password')} onSubmit={submit} aria-labelledby="password-change-title" className="flex min-w-0 flex-col gap-3"
      onKeyDown={(e) => { if (e.key === 'Enter' && (e.nativeEvent.isComposing || e.keyCode === 229)) e.preventDefault(); }}>
      <h4 id="password-change-title" className="sr-only">修改網頁密碼</h4>
      <p id="password-change-help" className={settingsHintCls}>新密碼至少 8 個字元、最多 72 個 UTF-8 位元組，符號與空白原樣保留。改好後所有用密碼登入的裝置都會登出，歷史與草稿保留。</p>
      <label htmlFor="password-change-current" className={settingsLabelCls}>目前密碼</label>
      <div className="flex min-w-0 items-stretch gap-2">
        <input ref={currentRef} id="password-change-current" name="current_password" type={showCurrent ? 'text' : 'password'} autoComplete="current-password" required
          autoCorrect="off" autoCapitalize="none" spellCheck={false} value={current} onChange={(e) => { setCurrent(e.target.value); setError(''); }} aria-describedby="password-change-error"
          className={`${settingsControlCls} min-w-0 flex-1`} />
        <button type="button" aria-controls="password-change-current" aria-pressed={showCurrent} aria-label={showCurrent ? '隱藏目前密碼' : '顯示目前密碼'} className={settingsBtnCls} onClick={() => setShowCurrent(!showCurrent)}>{showCurrent ? '隱藏' : '顯示'}</button>
      </div>
      <label htmlFor="password-change-new" className={settingsLabelCls}>新密碼</label>
      <div className="flex min-w-0 items-stretch gap-2">
        <input ref={nextRef} id="password-change-new" name="new_password" type={showNext ? 'text' : 'password'} autoComplete="new-password" required
          autoCorrect="off" autoCapitalize="none" spellCheck={false} value={next} onChange={(e) => { setNext(e.target.value); setError(''); }} aria-describedby="password-change-help password-change-error"
          className={`${settingsControlCls} min-w-0 flex-1`} />
        <button type="button" aria-controls="password-change-new" aria-pressed={showNext} aria-label={showNext ? '隱藏新密碼' : '顯示新密碼'} className={settingsBtnCls} onClick={() => setShowNext(!showNext)}>{showNext ? '隱藏' : '顯示'}</button>
      </div>
      <p id="password-change-error" role="status" aria-live="polite" className="text-sm text-red-400">{error}</p>
      <button type="submit" disabled={saving} className={`${settingsPrimaryCls} w-fit`}>{saving ? '儲存中…' : '修改密碼並登出所有網頁裝置'}</button>
    </form>
  );
}
