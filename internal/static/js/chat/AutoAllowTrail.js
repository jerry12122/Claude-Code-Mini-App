// 一則回覆底下的自動允許收合列：預設一行，展開才看完整純文字。
function AutoAllowTrail({ items, messageId }) {
  const list = Array.isArray(items) ? items : [];
  const [open, setOpen] = useState(() => isAutoAllowOpen(messageId));
  useEffect(() => {
    setOpen(isAutoAllowOpen(messageId));
  }, [messageId]);
  if (list.length === 0) return null;
  const summary = autoAllowSummary(list);
  return (
    <details
      className="ra-auto-allow group min-w-0 max-w-full"
      open={open}
      onToggle={(e) => {
        const next = e.currentTarget.open;
        setOpen(next);
        setAutoAllowOpen(messageId, next);
      }}
    >
      <summary
        className="ra-auto-allow-summary flex min-h-[44px] cursor-pointer list-none items-center gap-1 text-xs text-ra-t4 focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-400 [&::-webkit-details-marker]:hidden"
        title={summary}
      >
        <span className="min-w-0 flex-1 truncate whitespace-nowrap">{summary}</span>
        <span className="ra-chevron shrink-0 group-open:rotate-180" aria-hidden="true">⌄</span>
      </summary>
      <div className="ra-auto-allow-body mt-1 max-h-48 overflow-auto app-scroll rounded-md border border-ra-line-soft bg-ra-sunken px-2 py-1.5">
        {list.map((item, i) => (
          <div key={`${item.at || ''}-${i}`} className={i > 0 ? 'mt-2 border-t border-ra-line-soft pt-2' : ''}>
            <div className="text-[11px] text-ra-t5 break-words">{item.tool || ''}{item.note ? `　${item.note}` : ''}</div>
            <pre className="ra-mono mt-0.5 whitespace-pre-wrap break-words text-xs leading-relaxed text-ra-t3 select-text">{item.content || ''}</pre>
          </div>
        ))}
      </div>
    </details>
  );
}
