
function SessionStateChip({ state, className = '' }) {
  const label = SESSION_STATE_LABEL[state] || state;
  const dot =
    state === 'IDLE' || state === 'SHELL_IDLE' ? 'bg-[oklch(0.7_0.15_155)]' :
    // 執行中用藍點，琥珀留給 Shell 與「等你處理」
    state === 'THINKING' || state === 'STREAMING' ? 'ra-state-dot-running' :
    'bg-[oklch(0.75_0.15_70)]';
  return (
    <span
      title={state}
      className={'ra-state-chip inline-flex items-center gap-1.5 shrink-0 text-[11px] px-[7px] py-[3px] rounded-md font-semibold ' + sessionStateChipClass(state) + ' ' + className}
    >
      <span className={'w-1.5 h-1.5 rounded-full shrink-0 ' + dot} aria-hidden />
      {label}
    </span>
  );
}

function AgentIconChip({ agentType, className = '' }) {
  const t = String(agentType || 'claude').toLowerCase();
  return (
    <span
      className={'inline-flex items-center justify-center w-5 h-5 shrink-0 rounded-md border border-gray-700/55 ' + getAgentBadgeClass(agentType) + ' ' + className}
      title={AGENT_LABEL[t] || t}
    >
      <AgentBadgeIcon agentType={agentType} />
    </span>
  );
}

/** 輸入框 `/` 觸發之 slash 命令清單（可選 `modes` 限定 inputMode，省略則全部顯示） */
const SLASH_COMMANDS = [
  {
    command: '/reset',
    description: '清除對話 context（等同 /clear）',
  },
  {
    command: '/clear',
    description: '清除對話 context（等同 /reset）',
  },
  {
    command: '/compact',
    description: '壓縮目前上下文',
  },
  {
    command: '/btw',
    description: '側問一句，不寫進對話，執行中也能用',
  },
];

function compactRejectCopy(agentType, inputMode, isGuest, providerSessionID) {
  if (isGuest) return '分享連線不能壓縮';
  if (inputMode === 'shell') return 'Shell 模式不能壓縮';
  const t = String(agentType || 'claude').toLowerCase();
  if (t !== 'claude' && t !== 'antigravity' && t !== 'gemini') return '此 runner 尚未驗證，不能壓縮';
  if (!providerSessionID) return '沒有可續接的會話';
  return '';
}

/**
 * 依 agent_type 回傳可用的 permission_mode 下拉選項。
 * - Claude: default / acceptEdits / auto / bypassPermissions
 * - Cursor: default / acceptEdits / bypassPermissions
 * - Antigravity: default / acceptEdits / plan / bypassPermissions（對應 --mode／--dangerously-skip-permissions）
 * - Codex: 暫不支援
 * 所有值共用 DB 欄位 `permission_mode`，後端各 runner 自行解釋。
 */
function permModeOptionsFor(agentType) {
  const t = String(agentType || 'claude').toLowerCase();
  if (t === 'antigravity') {
    return [
      { value: 'default', label: '預設' },
      { value: 'acceptEdits', label: '自動編輯' },
      { value: 'plan', label: '規劃模式' },
      { value: 'bypassPermissions', label: '跳過授權 ⚠️' },
    ];
  }
  if (t === 'kiroacp') {
    return [
      { value: 'default', label: '互動授權' },
      { value: 'bypassPermissions', label: '全自動放行 ⚠️' },
    ];
  }
  if (t === 'kiro' || t === 'codex' || t === 'telegram') {
    return [{ value: 'default', label: '預設（固定）' }];
  }
  return [
    { value: 'default', label: '預設' },
    { value: 'acceptEdits', label: '自動編輯' },
    ...(t === 'claude' ? [{ value: 'auto', label: '自動審查' }] : []),
    { value: 'bypassPermissions', label: '跳過授權 ⚠️' },
  ];
}

const AUTO_MODE_HINT = '由模型審查後自動執行。不是沙盒：工作目錄內的檔案改動不會審查。';

/** 切換 agent_type 時，若舊的 mode 在新 agent 下不合法，退回 default。 */
function normalizePermMode(agentType, mode) {
  const valid = permModeOptionsFor(agentType).map((o) => o.value);
  return valid.includes(mode) ? mode : 'default';
}

/**
 * 權限模式分段開關（多態切換，取代下拉選單）。
 * danger 值（跳過授權 / YOLO）選中時以琥珀色強調。
 */
function PermModeSwitch({ agentType, value, onChange, disabled, title }) {
  const opts = permModeOptionsFor(agentType);
  const t = String(agentType || 'claude').toLowerCase();
  const ariaLabel =
    title || (t === 'antigravity' ? 'Antigravity 核准模式' : '權限模式');
  return (<>
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={`inline-flex h-9 max-w-full flex-wrap items-stretch gap-0.5 rounded-lg border border-gray-700 bg-gray-800 p-[3px] ${
        disabled ? 'pointer-events-none opacity-70' : ''
      }`}
    >
      {opts.map((opt) => {
        const active = value === opt.value;
        const danger = opt.value === 'bypassPermissions' || opt.value === 'yolo';
        const label = opt.label;
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={active}
            disabled={disabled}
            onClick={() => onChange(opt.value)}
            className={[
              'h-full flex items-center justify-center shrink-0 grow-0 px-3 text-xs font-semibold rounded-[7px] transition-[color,background-color] duration-150 whitespace-nowrap',
              'focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500/50',
              active
                ? danger
                  ? 'bg-[oklch(0.75_0.15_70_/16%)] text-ra-warn font-bold'
                  : 'bg-[oklch(0.62_0.19_275_/18%)] text-ra-accent-text'
                : 'text-ra-t5 hover:text-ra-t2',
            ].join(' ')}
          >
            {label}
          </button>
        );
      })}
    </div>
    {value === 'auto' && <p className="mt-1 text-xs text-ra-warn">{AUTO_MODE_HINT}</p>}
  </>);
}

/** 下拉選單右側的自訂 chevron（蓋掉瀏覽器原生箭頭，appearance-none 後手畫一個） */
function SelectChevron({ danger, compact }) {
  return (
    <svg
      viewBox="0 0 20 20"
      fill="currentColor"
      aria-hidden
      className={`pointer-events-none absolute top-1/2 -translate-y-1/2 ${compact ? 'right-1.5 w-3 h-3' : 'right-2.5 w-3.5 h-3.5'} ${danger ? 'text-amber-400/80' : 'text-gray-500'}`}
    >
      <path fillRule="evenodd" d="M5.23 7.21a.75.75 0 011.06.02L10 11.168l3.71-3.94a.75.75 0 111.08 1.04l-4.25 4.5a.75.75 0 01-1.08 0l-4.25-4.5a.75.75 0 01.02-1.06z" clipRule="evenodd" />
    </svg>
  );
}

const EFFORT_OPTIONS = ['low', 'medium', 'high', 'xhigh', 'max'];

/** 下拉選單共用樣式：appearance-none + 自畫 chevron，邊框/圓角/hover 跟 PermModeSwitch 對齊 */
const selectBaseClass = (danger) => [
  'w-full min-w-0 h-9 appearance-none cursor-pointer rounded-lg pl-3 pr-8 py-1.5 text-sm font-medium truncate',
  'focus:outline-none disabled:opacity-45 disabled:cursor-not-allowed',
  'transition-[color,background-color,border-color,box-shadow] duration-150',
  danger
    ? 'border border-amber-600/75 bg-amber-950/45 text-amber-50 shadow-sm shadow-amber-950/35 focus:border-amber-500 focus:ring-1 focus:ring-amber-600/35'
    : 'border border-gray-700 bg-gray-800 text-gray-200 hover:border-gray-600 hover:bg-gray-700/60 focus:border-violet-600 focus:ring-1 focus:ring-violet-600/30',
].join(' ').replace(/\s+/g, ' ').trim();

/** 輸入列用的精簡 chip 樣式（compact prop）：無邊框、h-8、小字，仍是原生 <select> */
const selectCompactClass = (danger) => [
  'h-8 max-w-[9rem] appearance-none cursor-pointer rounded-md pl-2 pr-5 text-xs font-medium truncate',
  'focus:outline-none focus-visible:ring-1 focus-visible:ring-violet-500/50 disabled:opacity-45 disabled:cursor-not-allowed',
  'transition-colors duration-150',
  danger
    ? 'bg-amber-950/45 text-amber-300 hover:bg-amber-950/65'
    : 'bg-gray-800/80 text-gray-300 hover:bg-gray-700/80 hover:text-gray-100',
].join(' ').replace(/\s+/g, ' ').trim();

/** compact 時的外層/select class；未傳 compact 維持既有輸出 */
const selectWrapClass = (compact, className) => compact ? 'relative shrink-0 min-w-0' : `relative min-w-0 ${className || 'w-full'}`;

const selectClass = (compact, danger, className) => compact ? selectCompactClass(danger) : `${selectBaseClass(danger)} ${className || ''}`;

/** 權限模式：窄螢幕（app 版）用下拉選單，與 PermModeSwitch 選項一致。danger 值會套用琥珀邊框（與分段按鈕語意一致）。 */
function PermModeSelect({ agentType, value, onChange, disabled, title, id, className, compact, sheet }) {
  const opts = permModeOptionsFor(agentType);
  const t = String(agentType || 'claude').toLowerCase();
  const ariaLabel =
    title || (t === 'antigravity' ? 'Antigravity 核准模式' : '權限模式');
  const selectId = id || `perm-mode-select-${t}`;
  const danger = value === 'bypassPermissions' || value === 'yolo';
  // 輸入列的精簡選單與手機工具面板放不下常駐說明，選到時用提示列講。
  const pick = (next) => {
    if (next === 'auto' && (compact || sheet)) showToast(AUTO_MODE_HINT, { duration: 6000 });
    onChange(next);
  };
  if (sheet) return <ComposerToolChoice id={selectId} label="權限" value={value} options={opts} onChange={pick} disabled={disabled} danger={danger} sheet={sheet} />;
  return (<>
    <div className={selectWrapClass(compact, className)}>
      <span className="ra-select-label" aria-hidden="true">權限</span>
      <select
        id={selectId}
        aria-label={ariaLabel}
        value={value}
        disabled={disabled}
        onChange={(e) => pick(e.target.value)}
        className={selectClass(compact, danger, className)}
      >
        {opts.map((opt) => (
          <option key={opt.value} value={opt.value}>{opt.label}</option>
        ))}
      </select>
      <SelectChevron danger={danger} compact={compact} />
    </div>
    {value === 'auto' && !compact && <p className="mt-1 text-xs text-ra-warn">{AUTO_MODE_HINT}</p>}
  </>);
}

const MODEL_OPTIONS_EVENT = 'miniapp:model-options';
const MODEL_REFRESH_VALUE = '__refresh_models__';

/**
 * 請伺服器重新向各 CLI 抓模型清單（數秒，等全部抓完才回），成功後通知畫面上的模型選單重新讀。
 * 設定 → 一般與聊天的模型選單共用。failed 是抓取失敗的 agent_type（kiro 與 kiroacp 共用同一次抓取，會一起列）。
 */
async function refreshModelOptions() {
  try {
    const res = await apiFetch('/model-options/refresh', { method: 'POST', timeoutMs: 120000 });
    if (!res.ok) throw new Error(String(res.status));
    const { failed = [] } = await res.json();
    window.dispatchEvent(new CustomEvent(MODEL_OPTIONS_EVENT));
    if (failed.length) showToast(`已更新，但 ${[...new Set(failed)].join('、')} 抓取失敗（見日誌）`, { error: true, duration: 3500 });
    else showToast('模型清單已更新');
    return true;
  } catch (_) {
    showToast('更新模型清單失敗', { error: true });
    return false;
  }
}

/**
 * Model 下拉選單：選項打 GET /model-options/:agentType，固定含「預設（不指定）」。
 * 最後一項是「重新抓取模型清單」：選它不會改模型，只觸發 refreshModelOptions，抓完選單自己重讀。
 */
function ModelSelect({ agentType, value, onChange, disabled, id, className, compact, sheet }) {
  const [opts, setOpts] = useState([]);
  const [reloadKey, setReloadKey] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  useEffect(() => {
    const bump = () => setReloadKey((k) => k + 1);
    window.addEventListener(MODEL_OPTIONS_EVENT, bump);
    return () => window.removeEventListener(MODEL_OPTIONS_EVENT, bump);
  }, []);
  useEffect(() => {
    let cancelled = false;
    apiFetch(`/model-options/${encodeURIComponent(agentType)}`)
      .then((res) => (res.ok ? res.json() : []))
      .then((list) => { if (!cancelled) setOpts(Array.isArray(list) ? list : []); })
      .catch(() => { if (!cancelled) setOpts([]); });
    return () => { cancelled = true; };
  }, [agentType, reloadKey]);
  const refreshLabel = refreshing ? '更新模型清單中…' : '↻ 重新抓取模型清單';
  const pick = (next) => {
    if (next !== MODEL_REFRESH_VALUE) { onChange(next); return; }
    if (refreshing) return;
    setRefreshing(true);
    refreshModelOptions().finally(() => setRefreshing(false));
  };
  if (sheet) return <ComposerToolChoice id={id || 'model'} label="模型" value={value || ''}
    options={[{ value: '', label: '預設' }, ...opts.map(opt => ({ value: opt.model_id, label: opt.label })), { value: MODEL_REFRESH_VALUE, label: refreshLabel }]}
    onChange={pick} disabled={disabled} sheet={sheet} />;
  return (
    <div className={selectWrapClass(compact, className)}>
      <span className="ra-select-label" aria-hidden="true">模型</span>
      <select
        id={id || `model-select-${agentType}`}
        aria-label="Model"
        value={value || ''}
        disabled={disabled}
        onChange={(e) => pick(e.target.value)}
        className={selectClass(compact, false, className)}
      >
        <option value="">預設</option>
        {opts.map((opt) => (
          <option key={opt.model_id} value={opt.model_id}>{opt.label}</option>
        ))}
        <option value={MODEL_REFRESH_VALUE} disabled={refreshing}>{refreshLabel}</option>
      </select>
      <SelectChevron compact={compact} />
    </div>
  );
}

/** Effort 下拉選單：固定 low/medium/high/xhigh/max，含「預設（不指定）」。Cursor 不支援，呼叫端不應渲染。 */
function EffortSelect({ value, onChange, disabled, id, className, compact, sheet }) {
  if (sheet) return <ComposerToolChoice id={id || 'effort'} label="思考強度" value={value || ''}
    options={[{ value: '', label: '預設' }, ...EFFORT_OPTIONS.map(value => ({ value, label: value }))]}
    onChange={onChange} disabled={disabled} sheet={sheet} />;
  return (
    <div className={selectWrapClass(compact, className)}>
      <span className="ra-select-label" aria-hidden="true">思考強度</span>
      <select
        id={id || 'effort-select'}
        aria-label="Effort"
        value={value || ''}
        disabled={disabled}
        onChange={(e) => onChange(e.target.value)}
        className={selectClass(compact, false, className)}
      >
        <option value="">預設</option>
        {EFFORT_OPTIONS.map((v) => (
          <option key={v} value={v}>{v}</option>
        ))}
      </select>
      <SelectChevron compact={compact} />
    </div>
  );
}

/** 依 CLI runner（agent_type）回傳 badge 的 Tailwind 底色／文字色 */

function sessionStatusDotClass(s) {
  const st = String(s && s.status || '').toLowerCase();
  if (st === 'running') return 'ra-status-dot running';
  if (/^awaiting_(input|confirm|shell_confirm)$/.test(st)) return 'ra-status-ask';
  return '';
}

function sessionStatusLabel(s) {
  const st = String(s && s.status || '').toLowerCase();
  if (st === 'running') return '執行中';
  if (st === 'awaiting_confirm') return '待授權';
  if (st === 'awaiting_input') return '待回答';
  if (st === 'awaiting_shell_confirm') return '待確認 Shell';
  return '';
}

/** 回傳 session 顯示用的 agent_type（若為 Telegram 偽裝會話，回傳偽裝的 agent）。 */
function sessionDisplayAgent(s) {
  if (!s) return 'claude';
  if (typeof s === 'string') return s;
  if (s.agent_type === 'telegram' && s.disguise_agent) {
    return s.disguise_agent;
  }
  return s.agent_type || 'claude';
}

function getAgentBadgeClass(agentType, session) {
  let t = String(agentType || 'claude').toLowerCase();
  if (session && session.agent_type === 'telegram' && session.disguise_agent) {
    t = session.disguise_agent.toLowerCase();
  }
  const map = {
    claude: 'bg-orange-500/20 text-orange-300',
    cursor: 'bg-emerald-500/20 text-emerald-300',
    codex: 'bg-slate-500/20 text-slate-300',
    antigravity: 'bg-sky-500/20 text-sky-300',
    kiro: 'bg-fuchsia-500/20 text-fuchsia-300',
    kiroacp: 'bg-fuchsia-500/20 text-fuchsia-300',
    telegram: 'bg-sky-500/20 text-sky-300',
  };
  return map[t] || 'bg-ra-raised text-ra-t4';
}

/**
 * 廠商圖示：Simple Icons CDN（https://cdn.simpleicons.org/{slug}/{hex}）
 * slug 見 https://simpleicons.org/ ；色碼與 badge 文字色對齊（無 #）
 */
const AGENT_BADGE_ICON_CDN = {
  claude: { slug: 'claude', color: 'fed7aa' },
  cursor: { slug: 'cursor', color: '6ee7b7' },
  antigravity: { slug: 'google', color: '7dd3fc' },
  telegram: { slug: 'telegram', color: '38bdf8' },
};

/** Simple Icons 已移除 openai / amazonwebservices，改內嵌 path（simple-icons@14，CC0） */
const AGENT_BADGE_INLINE_SVG = {
  codex: {
    viewBox: '0 0 24 24',
    color: '#e2e8f0',
    path: 'M22.2819 9.8211a5.9847 5.9847 0 0 0-.5157-4.9108 6.0462 6.0462 0 0 0-6.5098-2.9A6.0651 6.0651 0 0 0 4.9807 4.1818a5.9847 5.9847 0 0 0-3.9977 2.9 6.0462 6.0462 0 0 0 .7427 7.0966 5.98 5.98 0 0 0 .511 4.9107 6.051 6.051 0 0 0 6.5146 2.9001A5.9847 5.9847 0 0 0 13.2599 24a6.0557 6.0557 0 0 0 5.7718-4.2058 5.9894 5.9894 0 0 0 3.9977-2.9001 6.0557 6.0557 0 0 0-.7475-7.0729zm-9.022 12.6081a4.4755 4.4755 0 0 1-2.8764-1.0408l.1419-.0804 4.7783-2.7582a.7948.7948 0 0 0 .3927-.6813v-6.7369l2.02 1.1686a.071.071 0 0 1 .038.052v5.5826a4.504 4.504 0 0 1-4.4945 4.4944zm-9.6607-4.1254a4.4708 4.4708 0 0 1-.5346-3.0137l.142.0852 4.783 2.7582a.7712.7712 0 0 0 .7806 0l5.8428-3.3685v2.3324a.0804.0804 0 0 1-.0332.0615L9.74 19.9502a4.4992 4.4992 0 0 1-6.1408-1.6464zM2.3408 7.8956a4.485 4.485 0 0 1 2.3655-1.9728V11.6a.7664.7664 0 0 0 .3879.6765l5.8144 3.3543-2.0201 1.1685a.0757.0757 0 0 1-.071 0l-4.8303-2.7865A4.504 4.504 0 0 1 2.3408 7.872zm16.5963 3.8558L13.1038 8.364 15.1192 7.2a.0757.0757 0 0 1 .071 0l4.8303 2.7913a4.4944 4.4944 0 0 1-.6765 8.1042v-5.6772a.79.79 0 0 0-.407-.667zm2.0107-3.0231l-.142-.0852-4.7735-2.7818a.7759.7759 0 0 0-.7854 0L9.409 9.2297V6.8974a.0662.0662 0 0 1 .0284-.0615l4.8303-2.7866a4.4992 4.4992 0 0 1 6.6802 4.66zM8.3065 12.863l-2.02-1.1638a.0804.0804 0 0 1-.038-.0567V6.0742a4.4992 4.4992 0 0 1 7.3757-3.4537l-.142.0805L8.704 5.459a.7948.7948 0 0 0-.3927.6813zm1.0976-2.3654l2.602-1.4998 2.6069 1.4998v2.9994l-2.5974 1.4997-2.6067-1.4997Z',
  },
  // Kiro 幽靈（lobe-icons，單色）；眼睛是挖空的，需搭配 fillRule evenodd
  kiro: {
    viewBox: '0 0 24 24',
    color: '#d8b4fe',
    fillRule: 'evenodd',
    path: 'M4.594 6.677C6.67-2.226 18.746-2.211 21.16 6.632c.353 1.297 1.725 7.582-1.673 13.747-1.545 2.797-5.841 5.49-6.99 1.883C8.6 25.477 3.315 24.1 5.789 18.609l-.318.143c-3.57 1.305-3.863-1.208-3.173-2.513.45-.84.727-1.335.937-1.897.353-.975.458-1.568.593-2.498.27-1.837.277-3.607.765-5.167zm8.37.01a.92.92 0 00-.81.428c-.217.323-.33.825-.33 1.462 0 .705.15 1.89 1.14 1.89h.008c.757 0 1.214-.705 1.214-1.89 0-.622-.127-1.125-.367-1.455a1.014 1.014 0 00-.855-.435zm4.08 0a.92.92 0 00-.81.428c-.217.323-.33.825-.33 1.462 0 .705.15 1.89 1.14 1.89h.008c.757 0 1.215-.705 1.215-1.89 0-.622-.128-1.125-.368-1.455a1.014 1.014 0 00-.855-.435z',
  },
};

function AgentBadgeIcon({ agentType, session }) {
  let t0 = String(agentType || 'claude').toLowerCase();
  if (session && session.agent_type === 'telegram' && session.disguise_agent) {
    t0 = session.disguise_agent.toLowerCase();
  }
  const t = t0 === 'kiroacp' ? 'kiro' : t0;
  const inline = AGENT_BADGE_INLINE_SVG[t];
  if (inline) {
    return (
      <svg
        viewBox={inline.viewBox}
        width={14}
        height={14}
        aria-hidden="true"
        className="ra-agent-glyph w-3.5 h-3.5 shrink-0 opacity-95"
        fill={inline.color}
        fillRule={inline.fillRule}
      >
        <path d={inline.path} />
      </svg>
    );
  }
  const cfg = AGENT_BADGE_ICON_CDN[t] || { slug: 'anthropic', color: 'd1d5db' };
  const src = `https://cdn.simpleicons.org/${cfg.slug}/${cfg.color}`;
  return (
    <img
      src={src}
      alt=""
      width={14}
      height={14}
      loading="lazy"
      decoding="async"
      referrerPolicy="no-referrer"
      className="ra-agent-glyph w-3.5 h-3.5 shrink-0 opacity-95 object-contain [content-visibility:auto]"
      onError={(e) => {
        e.currentTarget.removeAttribute('src');
        e.currentTarget.style.display = 'none';
      }}
    />
  );
}

/** quota 文字顏色：error > 100%/80% 警示 > stale > 預設。segmentText 未帶 % 時退回整體 quota.display_text 判斷 */
function quotaTextColorClass(quota, segmentText) {
  const pct = extractMaxQuotaPercent(segmentText !== undefined ? segmentText : quota && quota.display_text);
  return quota.error
    ? 'text-ra-warn'
    : pct !== null && pct >= 100
    ? 'text-red-200'
    : pct !== null && pct >= 80
    ? 'text-orange-200'
    : quota.stale
    ? 'text-ra-t3'
    : 'text-gray-400';
}

/** 依 ' · ' 拆段落，各段依自己的 % 上色（例如 Cursor 的 Total/Auto/API 各自獨立） */
function QuotaSegments({ quota, text, className = '' }) {
  const segments = String(text).split(' · ');
  return segments.map((seg, i) => (
    <React.Fragment key={i}>
      {i > 0 ? <span className="text-ra-t3"> · </span> : null}
      <span className={quotaTextColorClass(quota, seg) + ' ' + className}>{seg}</span>
    </React.Fragment>
  ));
}

/** 進度條顏色：error 琥珀 > ≥100 紅 > ≥80 橘 > stale 灰 > 預設（與文字版 quotaTextColorClass 同順序） */
function quotaBarTone(quota, pct) {
  if (quota.error) return { bg: 'bg-amber-400', text: 'text-ra-warn' };
  if (pct >= 100) return { bg: 'bg-red-400', text: 'text-red-200' };
  if (pct >= 80) return { bg: 'bg-orange-400', text: 'text-orange-200' };
  if (quota.stale) return { bg: 'bg-gray-500', text: 'text-ra-t3' };
  return { bg: 'bg-violet-400', text: 'text-gray-400' };
}

function QuotaBar({ quota, pct, bar, className = 'w-12' }) {
  const tone = quotaBarTone(quota, pct);
  return (
    <span data-quota-bar={bar} data-pct={Math.round(pct)} className={'inline-block h-1 rounded-full bg-gray-700/70 overflow-hidden shrink-0 ' + className}>
      <span className={'block h-full rounded-full ' + tone.bg} style={{ width: Math.max(0, Math.min(100, pct)) + '%' }} />
    </span>
  );
}

/** 依 runner 版型顯示的精簡用量條；resolveQuotaBars 為 null 時不渲染（呼叫端先判斷、退回文字） */
function QuotaUsage({ quota, agentType }) {
  const res = resolveQuotaBars(quota, agentType);
  if (!res) return null;
  const { layout, groups } = res;
  return (
    <span data-quota-usage className="inline-flex items-center gap-2 whitespace-nowrap shrink-0 text-[10px] ra-mono" title={quotaTooltip(quota, agentType)}>
      {groups.map((g, gi) => (
        <span key={gi} className="inline-flex items-center gap-1">
          {g.label ? <span className="text-ra-t3">{g.label}</span> : null}
          {g.bars.map((b) => (
            <span key={b.key} className="inline-flex items-center gap-1">
              {layout.showPct ? <span className="text-ra-t3">{b.label}</span> : null}
              <QuotaBar quota={quota} pct={b.pct} bar={b.key} className={layout.showPct ? 'w-12' : 'w-7'} />
              {layout.showPct ? <span className={quotaBarTone(quota, b.pct).text}>{Math.round(b.pct)}%</span> : null}
              {layout.showUsed && b.win && typeof b.win.used === 'number' && typeof b.win.limit === 'number' ? (
                <span className="text-ra-t3">{quotaFmtNum(b.win.used)}/{quotaFmtNum(b.win.limit)}</span>
              ) : null}
            </span>
          ))}
        </span>
      ))}
    </span>
  );
}

/** 帳戶 quota %（後端已組好 display_text） */
function QuotaBadge({ quota, onRefresh, refreshing, className = '', compact = false, agentType = '' }) {
  const peak = compact ? quotaPeakPercent(quota, agentType) : null;
  const text = quota && quota.display_text;
  if (peak === null && (!text || text === '—')) return null;
  const shown = compact ? formatQuotaCompact(text, agentType) : text;
  if (peak === null && !shown) return null;
  const age = formatQuotaAge(quota.updated_at);
  const title = peak !== null ? quotaTooltip(quota, agentType) : [text, age, quota.error].filter(Boolean).join(' · ');
  const compactMaxW = ['kiro', 'kiroacp'].includes(String(agentType || '').toLowerCase()) ? 'max-w-[6.5rem]' : 'max-w-[4.5rem]';
  const chipCls = compact
    ? 'inline-flex items-center shrink-0 ' + compactMaxW + ' px-2 py-1 rounded-md bg-ra-raised '
    : 'inline-flex items-center gap-0.5 min-w-0 max-w-full ';
  // 手機（compact）沒有獨立的刷新鍵，整個晶片可點擊來刷新
  const tappable = compact && !!onRefresh;
  const Chip = tappable ? 'button' : 'span';
  return (
    <Chip
      {...(tappable ? { type: 'button', onClick: onRefresh, disabled: refreshing, 'aria-label': `刷新帳戶用量：${shown || peak + '%'}` } : {})}
      className={chipCls + className + (tappable ? ' cursor-pointer' : '') + (refreshing ? ' animate-pulse motion-reduce:animate-none' : '')}
      title={tappable ? title + ' · 點擊刷新' : title}
    >
      <span className="text-[10px] font-mono truncate">
        {peak !== null ? (
          <span className="inline-flex items-center gap-1">
            <QuotaBar quota={quota} pct={peak} bar="peak" className="w-8" />
            <span className={quotaBarTone(quota, peak).text}>{Math.round(peak)}%</span>
          </span>
        ) : (
          <QuotaSegments quota={quota} text={shown} />
        )}
      </span>
      {!compact && onRefresh ? (
        <button
          type="button"
          onClick={onRefresh}
          disabled={refreshing}
          className={'shrink-0 text-[10px] px-0.5 ' + (refreshing ? 'text-violet-400 animate-spin motion-reduce:animate-none' : 'text-ra-t3 hover:text-gray-300')}
          title="刷新帳戶用量"
          aria-label="刷新帳戶用量"
        >
          ↻
        </button>
      ) : null}
    </Chip>
  );
}

/** Session 目前 model（後端已組好 display_text） */
function ModelBadge({ model, className = '' }) {
  const text = model && model.display_text;
  if (!text || text === '—') return null;
  const title = [text, model.source, model.updated_at].filter(Boolean).join(' · ');
  return (
    <span className={'inline-flex items-center min-w-0 max-w-full ' + className} title={title}>
      <span className="text-[10px] sm:text-xs font-mono truncate text-violet-300/90">{text}</span>
    </span>
  );
}

/** Git 分支角標（compact：單行截斷；展開：truncate 上限避免撐高 header）。風格對齊 SessionStateChip：軟底色、無邊框、font-semibold */
function GitBranchBadge({ branch, compact = false }) {
  if (!branch) return null;
  return (
    <span
      className={
        'inline-flex items-center gap-1 min-w-0 text-[11px] font-semibold px-[7px] py-[3px] rounded-md bg-amber-500/20 text-amber-200 shrink-0 ' +
        (compact ? 'max-w-[5.5rem]' : 'max-w-[min(12rem,42vw)] sm:max-w-[14rem]')
      }
      title={'Git 分支：' + branch}
    >
      <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor" className="w-2.5 h-2.5 shrink-0" aria-hidden>
        <path d="M4 1.5a1.5 1.5 0 11-1 2.83v5.34a1.5 1.5 0 11-1 0V4.33A1.5 1.5 0 014 1.5zm7.25 6.5a1.5 1.5 0 11-1 2.83V9c0-.83-.67-1.5-1.5-1.5H6.31a1.5 1.5 0 110-1h2.44A2.5 2.5 0 0111.25 9v-.17A1.5 1.5 0 1110.25 8z" />
      </svg>
      <span className="truncate">{branch}</span>
    </span>
  );
}

/** 目錄分組標頭：顯示路徑最後兩段，避免過長 */
function workDirGroupShortLabel(dirKey) {
  const unset = '（未設定工作目錄）';
  if (!dirKey || dirKey === unset) return unset;
  const p = String(dirKey).replace(/[/\\]+$/, '');
  const parts = p.split(/[/\\]/).filter(Boolean);
  if (parts.length === 0) return dirKey;
  if (parts.length === 1) return parts[0];
  return `${parts[parts.length - 2]}/${parts[parts.length - 1]}`;
}

/** 路徑最後一段，作為預設 Session 名稱 */
function workDirBasename(dirKey) {
  const unset = '（未設定工作目錄）';
  if (!dirKey || dirKey === unset) return '';
  const p = String(dirKey).replace(/[/\\]+$/, '');
  const parts = p.split(/[/\\]/).filter(Boolean);
  return parts.length ? parts[parts.length - 1] : '';
}

/** 依工作目錄排序用：空白路徑置底，其餘依路徑 localeCompare（numeric）。 */
function cmpSessionWorkDir(a, b) {
  const da = String(a.work_dir != null ? String(a.work_dir).trim() : '').toLowerCase();
  const db = String(b.work_dir != null ? String(b.work_dir).trim() : '').toLowerCase();
  if (!da && db) return 1;
  if (da && !db) return -1;
  return da.localeCompare(db, undefined, { numeric: true, sensitivity: 'base' });
}

function sortSessionsByWorkDirThenName(sessions) {
  if (!Array.isArray(sessions)) return [];
  return [...sessions].sort((a, b) => {
    const wd = cmpSessionWorkDir(a, b);
    if (wd !== 0) return wd;
    return String(a.name || '').localeCompare(String(b.name || ''), 'zh-Hant');
  });
}

function ShellOutput({ content, exitCode, streaming }) {
  const strippedContent = content.replace(/\n?\[exit -?\d+\]\n?$/, '');
  const resolvedExitCode = exitCode != null ? exitCode : (!streaming ? parseShellExitCode(content) : null);
  const lines = strippedContent.replace(/\r\n/g, '\n').replace(/\r/g, '\n').split('\n');
  return (
    <div>
      <pre className="text-xs font-mono whitespace-pre-wrap break-words leading-relaxed overflow-x-auto max-w-full">
        {lines.map((line, i) => {
          const nl = i < lines.length - 1 ? '\n' : '';
          if (line.startsWith('[stderr] ')) return <span key={i} className="text-red-400">{line.slice(9)}{nl}</span>;
          if (line.startsWith('[error] '))  return <span key={i} className="text-red-400">{line}{nl}</span>;
          if (line === '[interrupted]')     return <span key={i} className="text-yellow-400">{line}{nl}</span>;
          return <span key={i} className="text-gray-200">{line}{nl}</span>;
        })}
        {streaming && <span className="text-amber-400 animate-pulse motion-reduce:animate-none">▌</span>}
      </pre>
      {!streaming && resolvedExitCode != null && (
        <div className={`mt-1.5 inline-flex items-center gap-1 text-[10px] font-mono px-1.5 py-0.5 rounded ${resolvedExitCode === 0 ? 'bg-green-900/60 text-green-300' : 'bg-red-900/60 text-red-300'}`}>
          {resolvedExitCode === 0 ? '✓' : '✗'} exit {resolvedExitCode}
        </div>
      )}
    </div>
  );
}

function InputModeTab({ value, onChange, disabled }) {
  const tabs = [{ v: 'agent', label: 'AI 代理' }, { v: 'shell', label: 'Shell' }];
  return (
    <div
      role="radiogroup"
      aria-label="輸入模式"
      className={`inline-flex max-w-full flex-wrap items-stretch gap-0.5 rounded-xl border border-gray-700/90 bg-gray-900/85 p-0.5 shadow-[inset_0_1px_0_rgba(255,255,255,0.04)] ${disabled ? 'pointer-events-none opacity-45' : ''}`}
    >
      {tabs.map(({ v, label }) => {
        const active = value === v;
        const isShell = v === 'shell';
        return (
          <button
            key={v}
            type="button"
            role="radio"
            aria-checked={active}
            disabled={disabled}
            onClick={() => onChange(v)}
            className={[
              'min-h-[2rem] shrink-0 grow-0 px-2 sm:px-2.5 py-1.5 text-center text-[10px] sm:text-xs font-medium leading-tight rounded-lg transition-[color,background-color,box-shadow] duration-150 whitespace-nowrap',
              'focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500 focus-visible:ring-offset-1 focus-visible:ring-offset-gray-900',
              active
                ? isShell
                  ? 'bg-amber-950/95 text-amber-100 ring-1 ring-amber-600/60 shadow-sm'
                  : 'bg-violet-600 text-white shadow-sm shadow-violet-950/40'
                : 'text-gray-400 hover:bg-gray-800/85 hover:text-gray-200 border border-transparent',
            ].join(' ')}
          >
            {label}
          </button>
        );
      })}
    </div>
  );
}

function ModeToggleBtn({ value, onChange, disabled, showLabel = false, agentLabel = 'Claude', sheet }) {
  if (sheet) return <ComposerToolChoice id="input-mode" label="輸入模式" value={value}
    options={[{ value: 'agent', label: agentLabel }, { value: 'shell', label: 'Shell' }]}
    onChange={onChange} disabled={disabled} sheet={sheet} />;
  const isShell = value === 'shell';
  return (
    <button
      type="button"
      onClick={() => onChange(isShell ? 'agent' : 'shell')}
      disabled={disabled}
      title={isShell ? '切換到 AI 代理模式' : `${agentLabel}（點擊切換到 Shell 模式）`}
      aria-label={isShell ? 'Shell 模式，點擊切換至 AI 代理' : 'AI 代理模式，點擊切換至 Shell'}
      className={'ra-cmd-badge' + (isShell ? ' shell' : '') + (disabled ? ' opacity-40 pointer-events-none' : '')}
    >
      {isShell ? ('>_ ' + (showLabel ? 'Shell' : '')) : ('✦' + (showLabel ? (' ' + agentLabel) : ''))}
    </button>
  );
}

/** 訊息氣泡用複製按鈕（複製 m.content 原始文字） */
function MessageCopyButton({ text, className }) {
  const [copied, setCopied] = useState(false);
  const empty = !String(text || '').trim();
  const onClick = async (e) => {
    e.stopPropagation();
    if (empty) return;
    if (await copyText(text)) {
      // 按鈕原地換成 ✓ 就是回饋，不再另外跳提示訊息。
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } else {
      showToast('複製失敗', { error: true });
    }
  };
  return (
    <button
      type="button"
      onClick={onClick}
      disabled={empty}
      title={copied ? '已複製' : '複製'}
      aria-label={copied ? '已複製到剪貼簿' : '複製訊息'}
      className={`${className || ''} inline-flex items-center justify-center min-w-[32px] min-h-[32px]`}
    >
      {copied ? (
        <RaIcon name="check" className="w-3.5 h-3.5 text-emerald-400" />
      ) : (
        <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor" className="w-3.5 h-3.5 opacity-70 hover:opacity-100" aria-hidden>
          <path d="M16 1H4c-1.1 0-2 .9-2 2v14h2V3h12V1zm3 4H8c-1.1 0-2 .9-2 2v14c0 1.1.9 2 2 2h11c1.1 0 2-.9 2-2V7c0-1.1-.9-2-2-2zm0 16H8V7h11v14z" />
        </svg>
      )}
    </button>
  );
}

const QUEUE_RUN_NOW_AGENTS = new Set(['claude', 'codex', 'cursor', 'antigravity']);

function queueCanRunNow({ canAct = true, shareOver = false, inputMode = 'agent', agentType = 'claude', state = 'IDLE', lingering = false, nativeQuestion = false } = {}) {
  const running = state === 'THINKING' || state === 'STREAMING' || (agentType === 'codex' && state === 'AWAITING_INPUT' && nativeQuestion);
  return !!canAct && !shareOver && inputMode !== 'shell' && QUEUE_RUN_NOW_AGENTS.has(agentType) && (running || (!!lingering && state === 'IDLE'));
}

function queueCanResume({ count = 0, paused = false, state = 'IDLE' } = {}) {
  return count > 0 && (!!paused || state === 'IDLE' || state === 'SHELL_IDLE');
}

// 對齊 internal/db/queue_delivery.go：不分來源都可併批，只有派工與額度自動繼續的原訊息（id <= 0）單獨送。
function queueIdleBatchItem(q) {
  return !!q && !q.batch_id && q.id > 0 && !(q.author || '').startsWith('room-job:');
}

function queueIdleBatchPrefixCount(items) {
  if (!Array.isArray(items)) return 0;
  const end = items.findIndex((q) => !queueIdleBatchItem(q));
  return end < 0 ? items.length : end;
}

// 整批都是同一工作室的使用者輸入：屬於工作室範圍，由工作室畫面安排與取消。
function queueRoomOnly(items) {
  const author = items[0]?.author || '';
  return author.startsWith('room-user:') && items.every((q) => q.author === author && !q.source_session_id);
}

function queueStatusLabel(queueOrCount, paused, delivery = 'each') {
  const items = Array.isArray(queueOrCount) ? queueOrCount : null;
  const count = items ? items.length : (Number(queueOrCount) || 0);
  if (paused) return `⏸ 佇列已暫停（${count}）`;
  const headBatchId = items?.[0]?.batch_id || '';
  if (headBatchId) {
    const batchCount = items.filter((q) => q && q.batch_id === headBatchId).length;
    // 對齊 internal/db/queue_delivery.go absorbIntoHeadBatch：一起送模式下，會話範圍的既有批次在取出時會帶走後面可併批的新訊息。
    const headRows = items.slice(0, batchCount);
    const absorbs = delivery === 'batch' && headRows.every((q) => q && q.id > 0) && !queueRoomOnly(headRows);
    const extra = absorbs ? queueIdleBatchPrefixCount(items.slice(batchCount)) : 0;
    const total = batchCount + extra <= 100 ? batchCount + extra : batchCount;
    if (extra > 0 && total > batchCount) {
      return total < count ? `佇列（${count}）· 完成後前 ${total} 則一起送` : `佇列（${count}）· 完成後一起送`;
    }
    return batchCount < count ? `佇列（${count}）· 前 ${batchCount} 則已安排一起送` : `佇列（${count}）· 已安排一起送`;
  }
  const hasExplicitBatch = !!items?.some((q) => q && q.batch_id);
  if (delivery !== 'batch') {
    return hasExplicitBatch ? `佇列（${count}）· 完成後依序執行（含已安排一起送）` : `佇列（${count}）· 完成後依序執行`;
  }
  const prefixCount = queueIdleBatchPrefixCount(items);
  if (prefixCount > 100) return `佇列（${count}）· 超過合併上限（100 則），請調整佇列`;
  if (prefixCount >= 2 && prefixCount <= 100) {
    return prefixCount === count ? `佇列（${count}）· 完成後一起送` : `佇列（${count}）· 完成後前 ${prefixCount} 則一起送`;
  }
  if (count >= 2 && items) {
    return prefixCount === 0 ? `佇列（${count}）· 完成後依序執行（首則單獨送）` : `佇列（${count}）· 完成後依序執行（前兩則不合併）`;
  }
  return `佇列（${count}）· 完成後依序執行`;
}

function QueueResumeButton({ onClick, disabled, className = '', style }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled} style={style}
      className={className || 'px-2 py-0.5 rounded bg-[oklch(0.62_0.19_275)] hover:brightness-110 disabled:opacity-40 text-white'}>
      繼續
    </button>
  );
}

function QueueRunNowButton({ onClick, disabled, className = '', style }) {
  return (
    <button type="button" onClick={onClick} onMouseDown={(e) => e.preventDefault()} disabled={disabled} style={style}
      aria-label="立刻執行" title="立刻執行"
      className={className || 'inline-flex h-6 w-6 shrink-0 items-center justify-center rounded border border-ra-line-strong text-ra-t2 hover:text-cyan-400 disabled:opacity-40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-cyan-400'}>
      <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" className="h-3.5 w-3.5"><path d="M12 19V5m-7 7 7-7 7 7" /></svg>
    </button>
  );
}

function QueueRemoveButton({ onClick, disabled, className = '', style }) {
  return (
    <button type="button" onClick={onClick} disabled={disabled} style={style}
      aria-label="移除這則排隊訊息" title="移除這則排隊訊息"
      className={className || 'inline-flex h-6 w-6 shrink-0 items-center justify-center rounded text-ra-t4 hover:text-red-300 disabled:opacity-40 focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-red-400'}>
      <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="h-3.5 w-3.5"><path d="M18 6 6 18M6 6l12 12" /></svg>
    </button>
  );
}
