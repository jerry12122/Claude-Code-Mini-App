/** 側問的答案。關閉就取消還沒回來的側問；內容不寫進對話。 */
function SideQuestionDialog({ side, onClose, onProseClick }) {
  const dialogRef = useRef(null);
  const titleId = React.useId();
  // 原生 modal 提供語意、焦點容納與 Esc／返回手勢關閉（見 docs/spec/frontend-architecture.md 第 5 節）。
  useLayoutEffect(() => {
    dialogRef.current.showModal();
    dialogRef.current.focus({ preventScroll: true });
  }, []);
  const answer = side.status === 'done' ? stripReplyOptions(side.text) : '';
  const html = useMemo(() => (answer ? parseMarkdown(answer) : ''), [answer]);
  // 放大圖不在 top layer，會被這個對話框蓋住，所以圖片不接點擊。
  const proseClick = (e) => { if (!e.target.closest('.chat-img')) onProseClick(e); };
  const copy = async () => {
    const ok = await copyText(answer);
    showToast(ok ? '已複製' : '複製失敗', ok ? undefined : { error: true });
  };

  return (
    <dialog
      ref={dialogRef}
      tabIndex={-1}
      className="ra-dialog ra-dialog-room overflow-hidden rounded-2xl border border-ra-line bg-ra-bg shadow-2xl shadow-black/50 focus:outline-none"
      aria-labelledby={titleId}
      onClose={onClose}
    >
      <header className="shrink-0 border-b border-ra-line-soft px-4 py-3">
        <h2 id={titleId} className="text-sm font-semibold text-ra-t1">側問</h2>
        <p className="mt-1 line-clamp-3 whitespace-pre-wrap text-sm text-ra-t3 [overflow-wrap:anywhere]">{side.question}</p>
      </header>
      <div role="status" className="app-scroll min-h-0 flex-1 overflow-y-auto px-4 py-3">
        {side.status === 'pending' && <p className="text-sm text-ra-t3">正在回答…</p>}
        {side.status === 'error' && <p className="text-sm text-red-300 [overflow-wrap:anywhere]">{side.text}</p>}
        {html && <div className="prose min-w-0 text-sm text-ra-t2" onClick={proseClick} dangerouslySetInnerHTML={{ __html: html }} />}
      </div>
      <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-ra-line-soft px-4 py-3">
        <p className="min-w-0 flex-1 basis-48 text-xs text-ra-t4">不會寫進對話。正在產生的回覆不在參考範圍內。</p>
        <div className="flex gap-2">
          {answer && <button type="button" className="ra-btn" onClick={copy}>複製</button>}
          <button type="button" className="ra-btn" onClick={() => dialogRef.current?.close()}>{side.status === 'pending' ? '取消' : '關閉'}</button>
        </div>
      </footer>
    </dialog>
  );
}
