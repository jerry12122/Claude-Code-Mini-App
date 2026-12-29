/** Slash 命令選單：顯示於輸入框上方，鍵盤 ↑↓、Enter、點擊選取 */
function SlashCommandMenu({ items, activeIndex, onSelect }) {
  const listRef = useRef(null);
  useLayoutEffect(() => {
    const root = listRef.current;
    const el = root?.querySelector?.(`[data-slash-idx="${activeIndex}"]`);
    if (el && typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'nearest' });
    }
  }, [activeIndex, items]);
  return (
    <div
      ref={listRef}
      role="listbox"
      aria-label="Slash 命令"
      className="absolute bottom-full left-0 right-0 z-20 mb-1 max-h-48 overflow-y-auto app-scroll rounded-lg border border-gray-700 bg-ra-card/95 py-1 shadow-lg backdrop-blur-sm"
    >
      {items.map((c, i) => (
        <button
          key={c.command}
          type="button"
          role="option"
          aria-selected={i === activeIndex}
          data-slash-idx={i}
          onMouseDown={(e) => e.preventDefault()}
          onClick={() => onSelect(c.command)}
          className={`flex w-full items-start gap-2 px-3 py-2 text-left text-sm transition-colors hover:bg-gray-700/80 ${
            i === activeIndex ? 'bg-gray-700' : ''
          }`}
        >
          <span className="shrink-0 font-mono text-violet-300">{c.command}</span>
          <span className="min-w-0 flex-1 text-gray-400">{c.description}</span>
        </button>
      ))}
    </div>
  );
}

// ── 聊天畫面 ─────────────────────────────────────────────────────────────────

/** 「開啟 VSCode」「開啟目錄」icon button：僅本機位址且有 work_dir 時顯示，不受 shell.enabled 控制。 */
function OpenInHostButton({ sessionId, kind }) {
  const [busy, setBusy] = useState(false);
  const skin = useSkin();
  const isVscode = kind === 'vscode';
  const title = isVscode ? '在伺服器端開啟 VSCode' : '在伺服器端開啟目錄';
  const path = isVscode ? 'open-vscode' : 'open-folder';

  const handleClick = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const res = await apiFetch(`/sessions/${sessionId}/${path}`, { method: 'POST' });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        showToast(data.error || '開啟失敗', { error: true });
      }
    } catch (_) {
      showToast('開啟失敗', { error: true });
    } finally {
      setBusy(false);
    }
  };

  return (
    <button
      type="button"
      onClick={handleClick}
      disabled={busy}
      title={title}
      aria-label={title}
      className="shrink-0 inline-flex items-center justify-center w-8 h-8 rounded-md text-ra-t4 hover:text-violet-300 hover:bg-ra-card disabled:opacity-40"
    >
      {skin ? <RaIcon name={isVscode ? 'code' : 'folder'} className="w-[18px] h-[18px]" /> : isVscode ? (
        <svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden>
          <path d="M17.5 2.4l-6.8 6.4L5.6 4.6 3.3 5.8l5 5.9-5 6 2.3 1.2 5.1-4.7 6.8 6.5 3.2-1.5V4l-3.2-1.6zm-.6 5.1v9l-4.6-4.4 4.6-4.6zM12 12l-4.4 4.2-1.5-.8 3.5-3.4-3.5-3.4 1.5-.8L12 12z"/>
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" width="16" height="16" fill="currentColor" aria-hidden>
          <path d="M10 4H4a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-8l-2-2z"/>
        </svg>
      )}
    </button>
  );
}

/** 擁有者頂欄的「分享」按鈕：開啟分享設定彈窗。 */
function ShareButton({ onClick }) {
  const skin = useSkin();
  return (
    <button
      type="button"
      onClick={onClick}
      title="分享這個會話"
      aria-label="分享這個會話"
      className="ra-share-btn shrink-0 inline-flex items-center justify-center h-8 min-w-8 px-1.5 rounded-md text-ra-t3 hover:text-violet-300 hover:bg-ra-card"
    >
      <RaIcon name={skin ? 'shareUp' : 'share'} className={skin ? 'w-[18px] h-[18px]' : 'w-[15px] h-[15px]'} />
    </button>
  );
}

/** 訪客頂欄的身分角標：顯示自己的暱稱與權限（唯讀快照／唯讀／可編輯）。 */
function GuestRoleChip({ guest }) {
  const label = guest.mode === 'snapshot' ? '唯讀快照' : guest.role === 'editor' ? '可編輯' : '唯讀';
  return (
    <span className="shrink-0 inline-flex items-center gap-1 text-[11px] font-semibold px-2 py-1 rounded-md bg-violet-500/15 text-violet-200" title={`你的暱稱：${guest.nickname}`}>
      {guest.nickname} · {label}
    </span>
  );
}

function ChatSessionHeader({
  session,
  showBack,
  onBack,
  agentType,
  state,
  sessionModel,
  quota,
  quotaRefreshing,
  onQuotaRefresh,
  guest = null,
  onShare = null,
  isSplit = false,
  onToggleSplit = null,
  splitOrientation = 'horizontal',
  onToggleSplitOrientation = null,
  isSecondaryPane = false,
  onClosePane = null,
  permMode = null,
}) {
  const isGuest = !!guest;
  const skin = useSkin();
  const floatingTG = !isGuest && isTMA && ['ios', 'android'].includes(tgApp.platform);
  const git = useGitStatus(!isGuest && session.git_branch ? session.id : null, state);
  const gitBadge = isGuest ? <GitBranchBadge branch={session.git_branch} compact />
    : session.git_branch ? <GitControls key={session.id} session={session} state={state} git={git} /> : null;
  const displayAgent = sessionDisplayAgent(session) || agentType;
  const showOpenButtons = !isGuest && ['127.0.0.1', 'localhost', '[::1]'].includes(window.location.hostname) && !!(session.work_dir && String(session.work_dir).trim());
  // 會話用哪個帳號（唯讀，不能切）：手機收在會話資訊裡，桌面放在工作目錄前面
  const account = sessionAccountInfo(useAgentProfiles(!isGuest), session, agentType);
  const accountTitle = account ? `帳號：${account.text}（會話建立後不能換帳號，要用別的帳號請開新會話）` : '';
  const repoLabel = workDirGroupShortLabel(session.work_dir);
  const modelLabel = (sessionModel && typeof sessionModel === 'object')
    ? (sessionModel.display_text || '')
    : (sessionModel || '');
  const modelOk = modelLabel && modelLabel !== '—';
  const quotaText = !isGuest && quota && quota.display_text && quota.display_text !== '—' ? quota.display_text : '';
  const quotaBars = !isGuest && !!resolveQuotaBars(quota, agentType);
  const subRepo = repoLabel !== '（未設定工作目錄）' ? repoLabel : null;
  const subModel = modelOk ? modelLabel : null;
  const subParts = (skin ? [subModel, subRepo && subRepo.split('/').pop()] : [subRepo, subModel]).filter(Boolean);
  const subLine = subParts.join(' · ');
  // 手機標題列只在權限不是預設時才顯示，讓人一眼看出「現在會自動放行」
  const permOpt = permMode && permMode !== 'default'
    ? permModeOptionsFor(agentType).find((o) => o.value === permMode)
    : null;
  const permDanger = permMode === 'bypassPermissions' || permMode === 'yolo';
  const permLabel = permOpt ? permOpt.label.replace(/\s*⚠️\s*$/, '') : '';

  const quotaNode = quotaBars || quotaText ? (
      <span className="ra-header-quota inline-flex items-center gap-2 text-xs ra-mono">
        {quotaBars ? <QuotaUsage quota={quota} agentType={agentType} /> : (
          <span className="min-w-0 truncate" title={quotaText}><QuotaSegments quota={quota} text={quotaText} /></span>
        )}
        <button
          type="button"
          onClick={onQuotaRefresh}
          disabled={quotaRefreshing}
          style={{ width: 24, height: 24 }}
          className={'ra-quota-refresh shrink-0 text-xs ra-mono ' + (quotaRefreshing ? 'text-violet-400 animate-spin motion-reduce:animate-none' : 'text-ra-t3 hover:text-violet-300')}
          title="刷新帳戶用量"
          aria-label="刷新帳戶用量"
        >
          ↻
        </button>
      </span>
    ) : null;

  // tailwind-keep: gap-x-4 gap-y-2 min-w-[7rem] gap-y-1 px-7 lg:block
  return (
    <div
      className={`ra-chat-header shrink-0 border-b border-ra-line-soft bg-ra-bg${floatingTG ? ' ra-tg-floating-header' : ''}`}
      style={{ paddingTop: 'calc(var(--tg-content-safe-top, 0px) + env(safe-area-inset-top, 0px))' }}
    >
      {/* 手機預設單列；會話資訊與次要操作按需展開。 */}
      <div className="ra-chat-header-mobile lg:hidden flex items-start gap-1 px-3 pt-2 pb-1">
        {showBack && !isGuest && (
          <button type="button" onClick={onBack} aria-label="回到會話列表"
            className="ra-chat-back shrink-0 flex h-11 w-11 items-center justify-center rounded-lg text-ra-t3 hover:text-ra-t1 focus-visible:ring-2 focus-visible:ring-violet-400">
            {skin ? <RaIcon name="chevronLeft" className="w-[22px] h-[22px]" /> : '←'}
          </button>
        )}
        <details key={session.id} className="ra-mobile-session-details min-w-0 flex-1">
          <summary className="flex min-h-11 cursor-pointer items-center gap-2 rounded-lg focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400" title="會話資訊與操作" aria-label={floatingTG ? `會話資訊與操作：${session.name || '未命名'}` : undefined}>
            <AgentIconChip agentType={displayAgent} running={sessionStateIsRunning(state)} className="ra-mobile-header-agent" />
            <span className="ra-mobile-header-name min-w-0 flex-1 truncate text-sm font-semibold text-ra-t1" title={session.name || '未命名'}>{session.name || '未命名'}</span>
            {skin && <span className="ra-mobile-header-who">{AGENT_LABEL[displayAgent] || displayAgent}</span>}
            {permLabel && (
              <span className={`ra-mobile-header-perm shrink-0 inline-flex items-center gap-1 text-[11px] font-semibold px-2 py-1 rounded-md ${permDanger ? 'bg-ra-warn/15 text-ra-warn' : 'bg-ra-raised text-ra-t2'}`}
                title={`權限模式：${permLabel}`} aria-label={`權限模式：${permLabel}`}>
                {permDanger ? '⚠ ' : ''}{permLabel}
              </span>
            )}
            <SessionStateChip state={state} className="ra-mobile-header-state shrink-0" />
            {isGuest && <GuestRoleChip guest={guest} />}
            {skin ? <RaIcon name="more" className="ra-mobile-header-more w-[22px] h-[22px]" /> : <svg className="ra-mobile-header-chevron shrink-0 text-ra-t4" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="m6 9 6 6 6-6" />
              </svg>}
          </summary>
          <div className="pb-2 pt-1 text-xs text-ra-t3">
            {!isGuest && account && (
              <div className="mb-1 break-all" data-session-account title={accountTitle}>
                <span className="text-ra-t4">帳號：</span><span className="font-semibold text-ra-t2">{account.label}</span>{account.idText ? ` · ${account.idText}` : ''}
              </div>
            )}
            {!isGuest && session.work_dir && <div className="break-all ra-mono text-ra-t4">{session.work_dir}</div>}
            {modelOk && <div className="mt-1 break-words">{modelLabel}</div>}
            <div className="mt-2 flex flex-wrap items-center gap-2">
              <span className={`inline-flex items-center gap-1 text-[11.5px] font-semibold px-2 py-1 rounded-full ${getAgentBadgeClass(displayAgent, session)}`}>
                <AgentBadgeIcon agentType={displayAgent} session={session} />
                {AGENT_LABEL[displayAgent] || displayAgent}
              </span>
              {gitBadge}
              {!isGuest && <QuotaBadge quota={quota} compact agentType={agentType} onRefresh={onQuotaRefresh} refreshing={quotaRefreshing} />}
              {!isGuest && onShare && <ShareButton onClick={onShare} />}
            </div>
          </div>
        </details>
      </div>

      {/* 桌面／平板橫向：第一列標題、狀態、Git 與主操作；第二列工作目錄、模型、額度與重新整理。 */}
      <div className="ra-chat-header-desktop">
        <div className="ra-header-primary" data-header-row="primary">
          <div className="flex flex-1 flex-wrap items-center gap-2 min-w-0">
            <AgentIconChip agentType={displayAgent} running={sessionStateIsRunning(state)} className="mr-1" />
            <h2 className="min-w-0 max-w-full truncate text-base font-bold text-ra-t1" title={session.name || '未命名'}>{session.name || '未命名'}</h2>
            <SessionStateChip state={state} className="shrink-0" />
            {!skin && gitBadge}
            {isGuest && <GuestRoleChip guest={guest} />}
          </div>
          <div className="ra-header-actions flex shrink-0 flex-wrap items-center gap-2 justify-end">
          {skin && quotaNode}
          {!isGuest && isSplit && onToggleSplitOrientation && (
            <SplitOrientationButton
              orientation={splitOrientation}
              onClick={onToggleSplitOrientation}
            />
          )}
          {!isGuest && isSecondaryPane && onClosePane && (
            <button
              type="button"
              onClick={onClosePane}
              title="關閉副欄"
              aria-label="關閉副欄"
              className="shrink-0 inline-flex items-center justify-center w-8 h-8 rounded-md text-ra-t3 hover:text-red-400 hover:bg-red-500/15 transition-colors"
            >
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                <line x1="18" y1="6" x2="6" y2="18" />
                <line x1="6" y1="6" x2="18" y2="18" />
              </svg>
            </button>
          )}
          {!isGuest && onShare && <ShareButton onClick={onShare} />}
          {showOpenButtons ? (
            <div className="flex items-center gap-0.5 pr-1 border-r border-ra-line-soft">
              <OpenInHostButton sessionId={session.id} kind="vscode" />
              <OpenInHostButton sessionId={session.id} kind="folder" />
            </div>
          ) : null}
          </div>
        </div>
        <div className="ra-header-secondary" data-header-row="secondary">
          <span className="shrink-0 text-xs font-semibold text-ra-t2">{AGENT_LABEL[displayAgent] || displayAgent}</span>
          {!isGuest && account ? (
            <span className="ra-session-account min-w-0 truncate text-xs text-ra-t3" data-session-account title={accountTitle} aria-label={`帳號：${account.text}`}>
              <span className="font-semibold text-ra-t2">{account.label}</span>{account.idText ? ` · ${account.idText}` : ''}
            </span>
          ) : null}
          {subLine ? (
            <span className="ra-subline min-w-0 text-xs text-ra-t3 ra-mono truncate" title={[!isGuest && session.work_dir, modelOk && modelLabel].filter(Boolean).join(' · ')}>{subLine}</span>
          ) : null}
          {skin ? gitBadge : quotaNode}
        </div>
      </div>
      {!isGuest && git.error && <p role="alert" className="max-h-24 overflow-y-auto app-scroll whitespace-pre-wrap break-all px-3 pb-2 text-xs text-red-400 sm:px-7">{git.error}</p>}
      {!isGuest && !git.error && git.result && <p role="status" className="px-3 pb-2 text-xs text-emerald-400 sm:px-7">Git 操作完成</p>}
    </div>
  );
}
