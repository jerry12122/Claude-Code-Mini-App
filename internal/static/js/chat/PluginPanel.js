// 外掛結果面板：在輸入框上方，不擋操作、不進對話紀錄。
// 內容由外部程式產生，只當純文字顯示；pluginBlocks 只決定排版，不解析標記。
const pluginPanelBtn = 'ra-touch-44 flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-ra-t4 transition-colors hover:bg-ra-raised hover:text-ra-t1 focus-visible:outline focus-visible:outline-2 focus-visible:outline-ra-accent-text';

function PluginPanel({ items, onDismiss }) {
  if (items.length === 0) return null;
  const single = items.length === 1;
  return (
    <div className="ra-plugin-panel ra-enter-up">
      <div className="flex items-center gap-1 pl-4 pr-1.5 pt-1">
        <span className="min-w-0 flex-1 truncate text-xs text-ra-t4">{single ? items[0].name : '外掛'}</span>
        <button type="button" className={pluginPanelBtn} aria-label="外掛設定" title="外掛設定"
          onClick={() => window.dispatchEvent(new CustomEvent('miniapp:open-settings', { detail: { section: 'plugins' } }))}>
          <RaIcon name="settings" className="h-4 w-4" />
        </button>
        <button type="button" className={pluginPanelBtn} aria-label="關閉外掛結果" title="關閉" onClick={onDismiss}>
          <RaIcon name="close" className="h-4 w-4" />
        </button>
      </div>
      <div role="status" className="ra-plugin-scroll app-scroll max-h-[min(calc(40dvh-2.5rem),13rem)] select-text overflow-y-auto px-4 pb-3">
        {items.map((item, i) => (
          <section key={i} aria-label={item.name} className={i > 0 ? 'ra-enter-up mt-3 border-t border-ra-line-soft pt-3' : ''}>
            {!single && <div className="text-xs leading-5 text-ra-t4">{item.name}</div>}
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
              <p key={j} className={`whitespace-pre-wrap leading-6 [overflow-wrap:anywhere] ${block.lead ? 'text-[15px] font-medium text-ra-t1' : 'text-sm text-ra-t2'}`}>{block.text}</p>
            )))}
          </section>
        ))}
      </div>
    </div>
  );
}
