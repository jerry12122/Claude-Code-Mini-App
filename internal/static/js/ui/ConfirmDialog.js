/**
 * 共用的確認對話框（原生 <dialog> + showModal）：取代瀏覽器的 window.confirm。
 * 破壞性動作用 danger 樣式；預設焦點放在安全的「取消」。
 * onConfirm 可回傳 Promise：等待期間按鈕顯示 busyLabel；丟出錯誤或回傳字串時顯示在框內，不關閉。
 */
function ConfirmDialog({ title, description = null, confirmLabel = '確認', busyLabel = '', danger = true, onConfirm, onClose }) {
  const dialogRef = useRef(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const titleId = React.useId();
  const descId = React.useId();

  useLayoutEffect(() => {
    dialogRef.current?.showModal();
  }, []);

  const confirm = async () => {
    setBusy(true); setError('');
    try {
      const result = await onConfirm?.();
      if (typeof result === 'string' && result) { setError(result); setBusy(false); return; }
      dialogRef.current?.close();
    } catch (err) {
      setError(err?.message || '發生錯誤，請稍後再試');
      setBusy(false);
    }
  };

  return (
    <dialog
      ref={dialogRef}
      tabIndex={-1}
      className="ra-dialog ra-dialog-confirm overflow-hidden rounded-2xl border border-ra-line bg-ra-bg shadow-2xl shadow-black/50 focus:outline-none"
      aria-labelledby={titleId}
      aria-describedby={description ? descId : undefined}
      onClose={onClose}
    >
      <div className="px-5 py-4">
        <h2 id={titleId} className="text-sm font-semibold text-ra-t1 [overflow-wrap:anywhere]">{title}</h2>
        {description ? <p id={descId} className="mt-2 text-xs leading-relaxed text-ra-t3 [overflow-wrap:anywhere]">{description}</p> : null}
        {error ? <div role="alert" className="mt-2 text-xs text-red-300">{error}</div> : null}
        <div className="mt-4 flex justify-end gap-2">
          <button type="button" autoFocus onClick={() => dialogRef.current?.close()} className="ra-btn ra-btn-quiet">取消</button>
          <button type="button" onClick={confirm} disabled={busy} className={danger ? 'ra-btn ra-btn-danger' : 'ra-btn ra-btn-primary'}>
            {busy && busyLabel ? busyLabel : confirmLabel}
          </button>
        </div>
      </div>
    </dialog>
  );
}

/**
 * 用法同 window.confirm，但回傳 Promise<boolean>：
 *   if (!(await askConfirm({ title: '結束這個分享？', confirmLabel: '結束分享' }))) return;
 */
function askConfirm(options) {
  return new Promise((resolve) => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    const root = ReactDOM.createRoot(host);
    let confirmed = false;
    const finish = () => {
      root.unmount();
      host.remove();
      resolve(confirmed);
    };
    root.render(
      <ConfirmDialog
        {...options}
        onConfirm={() => { confirmed = true; }}
        onClose={() => setTimeout(finish, 0)}
      />
    );
  });
}
