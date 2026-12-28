/** 更新後只跳一次的版本重點（只掛在擁有者主介面）。任何關閉方式都算看過。 */
function WhatsNewDialog() {
  const dialogRef = useRef(null);
  const okRef = useRef(null);
  const [note, setNote] = useState(null);

  useEffect(() => {
    let live = true;
    // 讀取失敗就不顯示，下次開啟再試。
    apiFetch('/whats-new').then((res) => (res.ok ? res.json() : null)).then((data) => {
      if (live && data && (data.action.length || data.features.length || data.security.length)) setNote(data);
    }).catch(() => {});
    return () => { live = false; };
  }, []);
  // showModal 會聚焦第一個可聚焦元素（連結），要明確移到主要按鈕。
  useLayoutEffect(() => { if (!note) return; dialogRef.current.showModal(); okRef.current.focus(); dialogRef.current.firstElementChild.scrollTop = 0; }, [note]);

  if (!note) return null;
  const closed = () => {
    apiFetch('/whats-new/seen', { method: 'POST' }).catch(() => {});
    setNote(null);
  };
  const section = (title, items, tone) => items.length > 0 && (
    <section className="mt-3">
      <h3 className={`text-[13px] font-bold ${tone}`}>{title}</h3>
      {items.map((item) => <p key={item} className="mt-1 text-[13px] leading-relaxed text-ra-t2 [overflow-wrap:anywhere]">{item}</p>)}
    </section>
  );
  return (
    <dialog ref={dialogRef} aria-labelledby="whats-new-title" onClose={closed}
      className="ra-dialog ra-dialog-confirm rounded-2xl border border-ra-line bg-ra-bg shadow-2xl shadow-black/50">
      <div className="max-h-[88dvh] overflow-y-auto px-5 py-4">
        <p className="text-xs text-ra-t4">已更新到 v{note.version}</p>
        <h2 id="whats-new-title" className="text-base font-bold text-ra-t1">這次有什麼不一樣</h2>
        {note.action.length > 0 && (
          <div className="mt-3 rounded-lg border border-amber-700/60 bg-amber-950/30 px-3 pb-2">
            {section('⚠ 需要你處理', note.action, 'text-ra-warn')}
          </div>
        )}
        {section('新功能', note.features, 'text-ra-accent-text')}
        {section('安全修正', note.security, 'text-green-300')}
        <div className="mt-4 flex items-center justify-between gap-3">
          <a className="text-xs text-ra-t4 underline" target="_blank" rel="noopener noreferrer"
            href={`https://github.com/jerry12122/Claude-Code-Mini-App/releases/tag/v${note.version}`}>完整更新內容</a>
          <button type="button" ref={okRef} onClick={() => dialogRef.current?.close()} className="ra-btn ra-btn-primary">知道了</button>
        </div>
      </div>
    </dialog>
  );
}
