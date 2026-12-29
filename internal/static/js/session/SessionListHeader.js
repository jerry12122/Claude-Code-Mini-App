// ── 會話列表的外框：標題列、搜尋、更多選單 ─────────────────────────────────────
// 預設風格是一組；蘋果與玻璃風格照 docs/prototypes/hig-*.html 的版型另外排（skin 有值時）。

const NEW_ROOM_EVENT = 'miniapp:new-room';

/** 等使用者處理的會話：蘋果與玻璃風格集中到最上面的「等你處理」。 */
function isAwaitingYou(session) {
  return String(session?.status || '').toLowerCase().startsWith('awaiting');
}

/** 不常用的列表操作收進「更多」。 */
function SessionListMenu({ isWideScreen, isSplit, onToggleSplit, hasUnread, onReadAll, canCreateRoom, hasUpdate, onOpenSettings }) {
  const [menu, setMenu] = useState(null);
  const close = useCallback(() => setMenu(null), []);
  const items = [
    { label: '全部標示已讀', disabled: !hasUnread, onSelect: onReadAll },
    ...(canCreateRoom ? [{ label: '新增工作室…', onSelect: () => window.dispatchEvent(new Event(NEW_ROOM_EVENT)) }] : []),
    ...(isWideScreen ? [] : [
      ...(onToggleSplit ? [{ label: isSplit ? '關閉分割視窗' : '開啟分割視窗', onSelect: onToggleSplit }] : []),
      { separator: true },
      { label: hasUpdate ? '設定…（有可用更新）' : '設定…', onSelect: onOpenSettings },
    ]),
  ];
  return (
    <>
      <button type="button" data-context-surface aria-label={!isWideScreen && hasUpdate ? '更多（有可用更新）' : '更多'} title="更多" aria-haspopup="menu" className="ra-skin-icon ra-list-more relative"
        onClick={(event) => setMenu(openContextPayload(event, {}, !isWideScreen))}>
        <RaIcon name="more" className="h-[22px] w-[22px]" />
        {!isWideScreen && hasUpdate && <span className="absolute right-2 top-2 h-2 w-2 rounded-full bg-violet-500" aria-hidden="true" />}
      </button>
      <ContextMenu menu={menu} items={items} onClose={close} label="列表操作" />
    </>
  );
}

function SkinSearchField({ sessionSearch, setSessionSearch }) {
  return (
    <label className="ra-skin-search">
      <RaIcon name="search" className="h-4 w-4" />
      <input type="search" data-session-navigation aria-label="搜尋會話" placeholder="搜尋" autoComplete="off"
        value={sessionSearch} onChange={(e) => setSessionSearch(e.target.value)} />
    </label>
  );
}

function SkinComposeButton({ onCreateNew }) {
  return (
    <button type="button" data-session-navigation onClick={() => onCreateNew?.()} aria-label="建立新會話" title="新會話" className="ra-skin-icon ra-skin-compose">
      <RaIcon name="compose" className="h-[18px] w-[18px]" />
    </button>
  );
}

/** 手機底部：搜尋與新增，拇指構得到。 */
function SessionFindBar(props) {
  return <div className="ra-session-find">{props.showSearch ? <SkinSearchField {...props} /> : <span className="flex-1" />}<SkinComposeButton {...props} /></div>;
}

function SessionListHeader(props) {
  const { skin, appName, isWideScreen, isSplit, onToggleSplit, onToggleSidebar, onCreateNew, hasUnread, onReadAll, showSearch, sessionSearch, setSessionSearch } = props;
  if (skin) return (
    <>
      <div className="ra-session-list-header ra-list-bar">
        <h1 className="truncate" title={appName}>{appName}</h1>
        {isWideScreen ? <>
          <SkinComposeButton {...props} />
          {onToggleSidebar && <button type="button" onClick={onToggleSidebar} aria-label="收合會話列表" title="收合會話列表" className="ra-skin-icon"><RaIcon name="sidebar" className="h-[18px] w-[18px]" /></button>}
        </> : <SessionListMenu {...props} />}
      </div>
      {isWideScreen && showSearch && <SkinSearchField {...props} />}
    </>
  );
  return (
    <>
      {/* Header — 設計 1a / 2a */}
      <div className="ra-session-list-header flex items-center justify-between px-5 pt-[18px] pb-3 shrink-0"
           style={{ paddingTop: 'calc(18px + env(safe-area-inset-top) + var(--tg-content-safe-top))' }}>
        <div className="flex items-center gap-2 min-w-0">
          <div className="w-6 h-6 rounded-[6px] bg-gradient-to-br from-ra-brand to-[oklch(0.6_0.17_300)] flex items-center justify-center shrink-0" aria-hidden>
            <div className="w-[9px] h-[9px] rounded-[2px] bg-white" />
          </div>
          <span className="ra-display text-base text-ra-t1 tracking-tight min-w-0 truncate" title={appName}>{appName}</span>
        </div>
        <div className="flex items-center gap-1.5 shrink-0">
          {onToggleSplit && (
            <SplitViewButton isSplit={isSplit} onClick={onToggleSplit} />
          )}
          {onToggleSidebar && (
            <button
              type="button"
              onClick={onToggleSidebar}
              aria-label="收合會話列表"
              title="收合會話列表"
              className="ra-touch-44 flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] border border-ra-line text-gray-400 hover:text-gray-200 hover:bg-ra-card transition-colors focus:outline-none"
            >
              <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="currentColor" className="w-5 h-5 rotate-180" aria-hidden>
                <path fillRule="evenodd" d="M7.21 14.77a.75.75 0 01-.02-1.06L11.168 10 7.23 6.29a.75.75 0 111.04-1.08l4.5 4.25a.75.75 0 010 1.08l-4.5 4.25a.75.75 0 01-1.06-.02z" clipRule="evenodd" />
              </svg>
            </button>
          )}
        </div>
      </div>

      {/* 搜尋／排序 — 設計列 */}
      <div className="px-5 pb-3 shrink-0 flex gap-2 min-w-0 items-center">
        {showSearch && (
          <div className="h-8 flex-1 min-w-0 flex items-center gap-1.5 bg-ra-card border border-ra-line rounded-[9px] px-2.5">
            <RaIcon name="search" className="w-3.5 h-3.5 text-ra-t5" />
            <input
              type="search"
              data-session-navigation
              aria-label="搜尋會話"
              value={sessionSearch}
              onChange={(e) => setSessionSearch(e.target.value)}
              placeholder="搜尋會話…"
              autoComplete="off"
              className="flex-1 min-w-0 bg-transparent border-0 p-0 text-[13px] text-ra-t1 placeholder-ra-t5 focus:outline-none"
            />
          </div>
        )}
        <button
          type="button"
          data-session-navigation
          onClick={() => onCreateNew?.()}
          aria-label="建立新會話"
          title="新會話"
          className="ra-touch-44 flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] bg-ra-primary text-ra-on-primary text-lg leading-none transition hover:brightness-110 active:scale-95 focus:outline-none"
        >
          +
        </button>
          {hasUnread && (
            <button
              type="button"
              onClick={onReadAll}
              aria-label="全部標記已讀"
              title="全部標記已讀"
              className="ra-touch-44 flex h-8 w-8 shrink-0 items-center justify-center rounded-[9px] border border-ra-line bg-ra-card text-ra-t4 hover:text-violet-300 hover:border-violet-500/50 transition-colors focus:outline-none"
            >
              <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="w-4 h-4" aria-hidden="true">
                <path d="M2 12.5l4 4 9-10" />
                <path d="M9 12.5l4 4 9-10" />
              </svg>
            </button>
          )}
      </div>
    </>
  );
}
