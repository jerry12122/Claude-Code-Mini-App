// ── 設定頁共用零件：分類圖示、分組、設定列、開關、桌面側欄與手機分類卡 ──────────
// 樣式在 index.html 的 .ra-set-* / .ra-switch / .ra-btn（自訂 class，不新增 Tailwind token）。
// 必須在 SettingsModal.js 之前載入。

const SETTINGS_ICON_PATHS = {
  general: <><path d="M4 6h10M18 6h2M4 12h4M12 12h8M4 18h12M20 18h0" /><circle cx="16" cy="6" r="2" /><circle cx="10" cy="12" r="2" /><circle cx="18" cy="18" r="2" /></>,
  appearance: <><circle cx="12" cy="12" r="8" /><path d="M12 4a8 8 0 0 0 0 16z" fill="currentColor" stroke="none" /></>,
  notify: <><path d="M6 16V11a6 6 0 0 1 12 0v5l1.5 2h-15z" /><path d="M10 20.5a2 2 0 0 0 4 0" /></>,
  instructions: <><path d="M5 5h14a1 1 0 0 1 1 1v9a1 1 0 0 1-1 1h-8l-4 3v-3H5a1 1 0 0 1-1-1V6a1 1 0 0 1 1-1z" /><path d="M8 9h8M8 12h5" /></>,
  automation: <><path d="M12 3 5 6v5c0 4.5 3 8.3 7 10 4-1.7 7-5.5 7-10V6z" /><path d="m9 12 2 2 4-4" /></>,
  profiles: <><circle cx="9" cy="8" r="3.2" /><path d="M3.5 19c.9-3 3-4.5 5.5-4.5s4.6 1.5 5.5 4.5" /><circle cx="17" cy="9" r="2.6" /><path d="M15.5 14.6c2.3-.4 4.3.9 5 3.4" /></>,
  schedules: <><circle cx="12" cy="12" r="8" /><path d="M12 8v4l3 2" /></>,
  mcp: <><path d="M9 7V3M15 7V3" /><rect x="6" y="7" width="12" height="6" rx="2" /><path d="M12 13v3a3 3 0 0 1-3 3H7" /></>,
  plugins: <><path d="M10 4a2 2 0 0 1 4 0v2h4v4h-2a2 2 0 0 0 0 4h2v5H6v-5h2a2 2 0 0 0 0-4H6V6h4z" /></>,
  shares: <><circle cx="6" cy="12" r="2.5" /><circle cx="18" cy="6" r="2.5" /><circle cx="18" cy="18" r="2.5" /><path d="m8.2 10.8 7.6-3.6M8.2 13.2l7.6 3.6" /></>,
  account: <><circle cx="12" cy="8" r="4" /><path d="M4 20c1.5-3.5 4.5-5 8-5s6.5 1.5 8 5" /></>,
  lock: <><rect x="5" y="11" width="14" height="10" rx="2" /><path d="M8 11V8a4 4 0 0 1 8 0v3" /></>,
  server: <><rect x="4" y="4" width="16" height="7" rx="1.5" /><rect x="4" y="13" width="16" height="7" rx="1.5" /><path d="M8 7.5h0M8 16.5h0" /></>,
  system: <><rect x="3" y="4" width="18" height="12" rx="2" /><path d="M8 20h8M12 16v4M7 12l3-3 2 2 4-4" /></>,
  about: <><circle cx="12" cy="12" r="9" /><path d="M12 11v5M12 8h0" /></>,
};

function SettingsIcon({ id }) {
  return (
    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {SETTINGS_ICON_PATHS[id] || SETTINGS_ICON_PATHS.general}
    </svg>
  );
}

/** 一組設定：小標題 + 一串設定列。 */
function SettingsGroup({ title, children, id }) {
  return (
    <section id={id} className="ra-set-group">
      {title ? <h4 className="ra-set-group-title">{title}</h4> : null}
      {children}
    </section>
  );
}

/**
 * 一列設定：左邊名稱與說明，右邊控制項。
 * htmlFor 有值時整列是 <label>，點文字也會切換開關；stack 讓控制項換到下一行（文字框、長表單）。
 */
function SettingRow({ name, badge, hint, hintId, htmlFor, control, stack = false, sub = false, disabled = false, children }) {
  const Tag = htmlFor ? 'label' : 'div';
  return (
    <Tag htmlFor={htmlFor} className={`ra-set-row${stack ? ' stack' : ''}${sub ? ' sub' : ''}`} data-disabled={disabled ? 'true' : undefined}>
      <span className="ra-set-text">
        {name ? <span className="ra-set-name">{name}{badge}</span> : null}
        {hint ? <span id={hintId} className="ra-set-hint">{hint}</span> : null}
      </span>
      {control ? <span className="ra-set-control">{control}</span> : null}
      {children}
    </Tag>
  );
}

function SettingBadge({ tone = 'warn', children }) {
  return <span className={`ra-set-badge ${tone}`}>{children}</span>;
}

/** 開關：仍是原生 checkbox（onChange 讀 e.target.checked），只換外觀並加 role="switch"。 */
function SettingSwitch({ id, checked, disabled, onChange, describedBy }) {
  return (
    <input id={id} type="checkbox" role="switch" className="ra-switch"
      checked={checked} disabled={disabled} onChange={onChange} aria-describedby={describedBy} />
  );
}

// 手機第一層的分組；桌面側欄同順序，組與組之間加一條分隔線。
const SETTINGS_NAV_GROUPS = [
  { title: '偏好', ids: ['general', 'appearance', 'notify'] },
  { title: 'Agent', ids: ['profiles', 'instructions', 'automation', 'schedules', 'mcp', 'plugins'] },
  { title: '分享與安全', ids: ['shares', 'lock'] },
  { title: '系統', ids: ['server', 'system', 'about'] },
];

function settingsNavGroups(sections) {
  const byId = new Map(sections.map((s) => [s.id, s]));
  return SETTINGS_NAV_GROUPS
    .map((g) => ({ title: g.title, items: g.ids.map((id) => byId.get(id)).filter(Boolean) }))
    .filter((g) => g.items.length > 0);
}
