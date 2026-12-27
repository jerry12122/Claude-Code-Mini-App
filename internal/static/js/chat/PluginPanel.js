// 外掛結果面板：在輸入框上方，不擋操作、不進對話紀錄。
// 內容由外部程式產生，只當純文字顯示；pluginBlocks 只決定排版，不解析標記。
function PluginPanel({ items, onDismiss }) {
  if (items.length === 0) return null;
  return (
    <div role="status" className="ra-enter-up relative mb-3 overflow-hidden rounded-2xl border border-ra-line bg-ra-card">
      <div className="ra-plugin-scroll app-scroll max-h-[min(40dvh,15rem)] select-text overflow-y-auto py-3 pl-4 pr-12">
        {items.map((item, i) => (
          <section key={i} aria-label={item.name} className={i > 0 ? 'ra-enter-up mt-3 border-t border-ra-line-soft pt-3' : ''}>
            <div className="text-xs leading-5 text-ra-t4">{item.name}</div>
            {pluginBlocks(item.content).map((block, j) => (block.rows ? (
              <dl key={j} className="mt-1.5 grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1 text-sm leading-6">
                {block.rows.map((row, k) => (
                  <React.Fragment key={k}>
                    <dt className="text-ra-t4">{row.label || '•'}</dt>
                    <dd className="text-ra-t2 [overflow-wrap:anywhere]">{row.text}</dd>
                  </React.Fragment>
                ))}
              </dl>
            ) : (
              <p key={j} className={`mt-0.5 whitespace-pre-wrap leading-6 [overflow-wrap:anywhere] ${block.lead ? 'text-[15px] font-medium text-ra-t1' : 'text-sm text-ra-t2'}`}>{block.text}</p>
            )))}
          </section>
        ))}
      </div>
      <button type="button" onClick={onDismiss} aria-label="關閉外掛結果" title="關閉"
        className="ra-touch-44 absolute right-2 top-1.5 flex h-8 w-8 items-center justify-center rounded-lg text-ra-t4 transition-colors hover:bg-ra-raised hover:text-ra-t1 focus-visible:outline focus-visible:outline-2 focus-visible:outline-ra-accent-text">
        <svg viewBox="0 0 24 24" className="h-4 w-4" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6" /></svg>
      </button>
    </div>
  );
}
