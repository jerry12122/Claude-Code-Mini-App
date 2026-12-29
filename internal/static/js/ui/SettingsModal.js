// ── 設定彈窗（桌面左側分類＋右側內容；手機分組清單 → 內容 → 返回）──────────────
// 每頁只放一類東西，最常找的放最上面：
//   偏好：一般（模型清單、任務模式上限、佇列、開機自動啟動、VS Code）／外觀（主題、文字大小、名稱與分頁標題、Markdown 顏色、自訂 CSS，要按儲存）／通知（Telegram）。
//   Agent：Agent 帳號（AgentProfileSettings.js）／Agent 指令（全域指令、回答選項）／權限與自動化／MCP（MCPSettings.js）／外掛（PluginSettings.js）。
//     一般、Agent 指令、權限與自動化共用 GeneralSection（GeneralSettings.js）。
//   分享與安全：分享／登入與鎖定（App 鎖定、登入有效期、伺服器允許時的改密碼）。
//   系統：伺服器（ServerSettings.js）／系統資源與日誌／關於與更新（版本、更新、清除快取重新載入）。
// 外觀本機 localStorage 當快取；伺服器 SQLite 為準（見 core.js putAppearance / hydrateAppearanceFromServer）。
// 零件在 SettingsParts.js。

const SETTINGS_SECTIONS = [
  { id: 'general', label: '一般' },
  { id: 'appearance', label: '外觀' },
  { id: 'notify', label: '通知' },
  { id: 'profiles', label: 'Agent 帳號' },
  { id: 'instructions', label: 'Agent 指令' },
  { id: 'automation', label: '權限與自動化' },
  { id: 'schedules', label: '排程' },
  { id: 'mcp', label: 'MCP' },
  { id: 'plugins', label: '外掛' },
  { id: 'shares', label: '分享' },
  { id: 'lock', label: '登入與鎖定' },
  { id: 'server', label: '伺服器' },
  { id: 'system', label: '系統資源與日誌' },
  { id: 'about', label: '關於與更新' },
];

// 設定頁控制項比例。只組既有 ra token；窄螢幕 48px／16px，sm 以上 40px。
// 按鈕只有一種外觀（.ra-btn，有框），主要動作加 primary、刪除類加 danger；不用無框的文字按鈕。
const settingsLabelCls = 'text-[15px] font-medium leading-6 text-ra-t1';
const settingsHintCls = 'text-[13px] leading-5 text-ra-t3';
const settingsControlCls = 'min-h-12 rounded-lg border border-ra-line bg-ra-bg px-3 text-base text-ra-t1 placeholder:text-ra-t5 focus-visible:outline focus-visible:outline-2 focus-visible:outline-ra-accent-text disabled:opacity-40 sm:min-h-10';
const settingsBtnCls = 'ra-btn';
const settingsPrimaryCls = 'ra-btn ra-btn-primary';
// tailwind-keep: hover:bg-ra-t2 focus-visible:outline-offset-2 [&>*+*]:mt-6 [&>*+*]:border-t [&>*+*]:border-ra-line-soft [&>*+*]:pt-6
// tailwind-keep: [&_code]:break-all font-sans h-auto min-h-10 pt-6 px-0 sm:flex-none

/** 把任意合法 CSS 顏色轉成 <input type="color"> 要的 #rrggbb；解不出就回 fallback。 */
function cssColorToHex(css, fallback = '#808080') {
  const s = String(css || '').trim();
  if (/^#[0-9a-fA-F]{6}$/.test(s)) return s.toLowerCase();
  if (/^#[0-9a-fA-F]{8}$/.test(s)) return s.slice(0, 7).toLowerCase();
  if (/^#[0-9a-fA-F]{3}$/.test(s)) {
    return '#' + [...s.slice(1)].map((c) => c + c).join('').toLowerCase();
  }
  try {
    const ctx = document.createElement('canvas').getContext('2d');
    ctx.fillStyle = '#010203';
    ctx.fillStyle = s;
    const out = String(ctx.fillStyle);
    if (out === '#010203' && s.toLowerCase() !== '#010203') return fallback;
    if (/^#[0-9a-fA-F]{6}$/.test(out)) return out.toLowerCase();
    if (/^#[0-9a-fA-F]{3}$/.test(out)) {
      return '#' + [...out.slice(1)].map((c) => c + c).join('').toLowerCase();
    }
    const m = out.match(/rgba?\(\s*([\d.]+)[,\s]+([\d.]+)[,\s]+([\d.]+)/i);
    if (m) {
      const hex = (n) => Math.max(0, Math.min(255, Math.round(Number(n)))).toString(16).padStart(2, '0');
      return '#' + hex(m[1]) + hex(m[2]) + hex(m[3]);
    }
  } catch (_) {}
  return fallback;
}

/** 顏色輸入列：點色塊開系統調色盤，文字欄仍可貼 oklch / #hex。 */
function ColorField({ label, value, onChange, placeholder }) {
  const id = React.useId();
  const hex = cssColorToHex(value || placeholder);
  return (
    <div className="flex min-w-0 flex-col gap-2">
      <label htmlFor={id} className="text-sm font-medium leading-5 text-ra-t1">{label}</label>
      <div className="flex min-w-0 items-center gap-2">
        <label className="relative h-12 w-12 shrink-0 cursor-pointer rounded-lg border border-ra-line sm:h-10 sm:w-10" title="開啟調色盤">
          <span
            className="absolute inset-0 rounded-[7px]"
            style={{ background: value || placeholder }}
            aria-hidden
          />
          <input
            type="color"
            value={hex}
            onChange={(e) => onChange(e.target.value)}
            className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
            aria-label={`${label} 調色盤`}
          />
        </label>
        <input
          id={id}
          type="text"
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={placeholder}
          spellCheck={false}
          autoCorrect="off"
          autoCapitalize="none"
          className={`${settingsControlCls} min-w-0 flex-1 font-mono`}
        />
      </div>
    </div>
  );
}

const THEME_FIELD_OPTIONS = [
  { value: 'system', label: '跟隨系統' },
  { value: 'dark', label: '深色' },
  { value: 'light', label: '淺色' },
];

const SKIN_FIELD_OPTIONS = [
  { value: 'default', label: '預設' },
  { value: 'apple', label: '蘋果' },
  { value: 'glass', label: '液態玻璃' },
];

/** 主題與風格：每裝置 localStorage，點選即套用，不走「儲存」。 */
function DeviceChoiceField({ name, hint, options, read, write }) {
  const [current, setCurrent] = useState(read);
  const pick = (value) => {
    setCurrent(value);
    write(value);
  };
  return (
    <SettingRow name={name} hint={hint}
      control={<div role="radiogroup" aria-label={name} className="ra-set-seg">
        {options.map((opt) => (
          <button key={opt.value} type="button" role="radio" aria-checked={current === opt.value} onClick={() => pick(opt.value)}>
            {opt.label}
          </button>
        ))}
      </div>} />
  );
}

/** 風格：內建三種，加上 plugins/ 裡的自製主題。每次打開都重讀，改完主題檔切回這一頁就看得到。 */
function SkinField() {
  const [loaded, setLoaded] = useState(null);
  const themes = loaded || [];
  const [error, setError] = useState('');
  useEffect(() => { loadThemePacks().then(setLoaded, (err) => setError(err.message)); }, []);
  const usable = themes.filter((t) => !t.error);
  const broken = themes.filter((t) => t.error);
  const label = (t) => t.name + (t.modes.length === 1 ? (t.modes[0] === 'dark' ? '（只有深色）' : '（只有淺色）') : '');
  const pick = (value) => {
    const theme = usable.find((t) => t.id === value);
    if (theme) setThemePack(theme);
    else setSkin(value);
  };
  return (
    <>
      {/* 自製主題讀進來後重掛一次，正在用的那個被移除時才會跳回內建風格 */}
      <DeviceChoiceField key={loaded ? 'loaded' : 'loading'} name="風格" hint="只影響這個裝置，點選立即套用。深色和淺色都能用；液態玻璃的標題列和輸入框是半透明的，較舊的裝置可能比較吃力。也可以自己做主題，放進外掛資料夾就會出現在這裡。"
        options={[...SKIN_FIELD_OPTIONS, ...usable.map((t) => ({ value: t.id, label: label(t) }))]} read={readSkinChoice} write={pick} />
      {(error || broken.length > 0) && (
        <div role="status" className="ra-set-hint">
          {error}
          {broken.map((t) => <p key={t.id}>主題 {t.id} 不能用：{t.error}</p>)}
        </div>
      )}
    </>
  );
}

/** 對話文字大小：拖動即時套用並存本機（這個裝置專用），不走下方的「儲存」。 */
function ChatFontSizeField() {
  const [fs, setFs] = useState(readChatFontSize);
  const change = (v) => setFs(setChatFontSize(Number(v)));
  return (
    <div className="ra-set-row stack">
      <span className="ra-set-text">
        <label htmlFor="settings-chat-font" className="ra-set-name">對話文字大小</label>
        <span id="settings-chat-font-help" className="ra-set-hint">拖動立即套用，只影響這個裝置。手機輸入框不會小於 16px。</span>
      </span>
      <div className="flex items-center gap-3">
        <input
          id="settings-chat-font"
          type="range"
          min={CHAT_FS_MIN}
          max={CHAT_FS_MAX}
          step={1}
          value={fs}
          onChange={(e) => change(e.target.value)}
          aria-describedby="settings-chat-font-help"
          className="h-12 min-w-0 flex-1 sm:h-10"
        />
        <span className="w-12 shrink-0 text-right text-sm ra-mono text-ra-t2">{fs}px</span>
        <button type="button" onClick={() => change(CHAT_FS_DEFAULT)} disabled={fs === CHAT_FS_DEFAULT} className={settingsBtnCls}>
          重設
        </button>
      </div>
      <div className="rounded-lg border border-ra-line bg-ra-sunken px-3 py-3 text-ra-t2" style={{ fontSize: fs + 'px', lineHeight: 1.8 }}>
        預覽：這是一段對話文字 The quick brown fox 0123
      </div>
    </div>
  );
}

/** 左上角名稱／分頁標題的單行輸入；placeholder 是留空時實際會顯示的字。 */
function TitleField({ id, name, hint, value, onChange, placeholder }) {
  return (
    <div className="ra-set-row stack">
      <span className="ra-set-text">
        <label htmlFor={id} className="ra-set-name">{name}</label>
        <span id={`${id}-help`} className="ra-set-hint">{hint}</span>
      </span>
      <input id={id} type="text" value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder}
        maxLength={APP_TITLE_MAX} autoComplete="off" aria-describedby={`${id}-help`} className={`${settingsControlCls} w-full`} />
    </div>
  );
}

function AppearanceSection({ draft, setDraft }) {
  const set = (key) => (val) => setDraft((prev) => ({ ...prev, [key]: val }));
  return (
    <div className="ra-set-body">
      <SettingsGroup title="這個裝置（立即套用）">
        <DeviceChoiceField name="主題" hint="只影響這個裝置，點選立即套用。跟隨系統會依作業系統的淺色或深色設定切換。"
          options={THEME_FIELD_OPTIONS} read={readThemePref} write={setThemePref} />
        <SkinField />
        <ChatFontSizeField />
      </SettingsGroup>

      <SettingsGroup title="所有裝置（按下方儲存）">
        <TitleField id="settings-app-name" name="左上角名稱" hint="顯示在會話列表最上面，最多 60 個字。留空顯示 MiniApp。"
          value={draft.appName} onChange={set('appName')} placeholder={APP_NAME_DEFAULT} />
        <TitleField id="settings-tab-title" name="分頁標題" hint="瀏覽器分頁上的文字，最多 60 個字；前面仍會加上未讀數與等你處理的數量。留空就跟左上角名稱一樣。"
          value={draft.tabTitle} onChange={set('tabTitle')} placeholder={appTitles({ appName: draft.appName }).name} />
        {/* 只拿掉 fieldset 預設的外框，保留 .ra-set-row 的底線（Tailwind 的 border-0 會連底線一起拿掉） */}
        <fieldset className="ra-set-row stack min-w-0" style={{ borderTop: 0, borderLeft: 0, borderRight: 0, marginInline: 0, paddingInline: 0 }}>
          <legend className="sr-only">Markdown 顏色</legend>
          <span className="ra-set-text">
            <span className="ra-set-name" aria-hidden="true">Markdown 顏色</span>
            <span className="ra-set-hint">
              點色塊開調色盤，或直接貼 <code className="ra-mono">oklch(...)</code>、<code className="ra-mono">#hex</code>。
            </span>
          </span>
          <div className="flex flex-col gap-4">
            <ColorField label="標題（H1–H3）" value={draft.headingColor} onChange={set('headingColor')} placeholder={APPEARANCE_DEFAULTS.headingColor} />
            <ColorField label="粗體" value={draft.boldColor} onChange={set('boldColor')} placeholder={APPEARANCE_DEFAULTS.boldColor} />
            <ColorField label="行內程式碼" value={draft.codeColor} onChange={set('codeColor')} placeholder={APPEARANCE_DEFAULTS.codeColor} />
          </div>
        </fieldset>

        <div className="ra-set-row stack">
          <span className="ra-set-text">
            <label htmlFor="settings-custom-css" className="ra-set-name">自訂 CSS</label>
            <span id="settings-custom-css-help" className="ra-set-hint">
              按下儲存後套用到整個頁面；留空即不生效。範例：<code className="ra-mono">.prose blockquote {'{'} color: hotpink; {'}'}</code>
              {' '}只想在某個主題生效時可用 <code className="ra-mono">html[data-theme=&quot;light&quot;]</code> 或 <code className="ra-mono">html[data-theme=&quot;dark&quot;]</code> 限定，例如{' '}
              <code className="ra-mono">html[data-theme=&quot;light&quot;] .prose {'{'} color: #333; {'}'}</code>
            </span>
          </span>
          <textarea
            id="settings-custom-css"
            aria-describedby="settings-custom-css-help"
            value={draft.customCss}
            onChange={(e) => setDraft((prev) => ({ ...prev, customCss: e.target.value }))}
            placeholder=".prose h1 { text-decoration: underline; }"
            rows={8}
            spellCheck={false}
            autoCorrect="off"
            autoCapitalize="none"
            className={`${settingsControlCls} w-full resize-y font-mono leading-relaxed`}
          />
        </div>
      </SettingsGroup>
    </div>
  );
}

/** 關於與更新：版本資訊；桌面視窗，或主機是桌面版時的瀏覽器／Telegram 擁有者可安裝更新，其餘只顯示更新說明。 */
function AboutSection({ buildInfo, desktopUpdate }) {
  const controls = !!(desktopUpdate && desktopUpdate.controls);
  const [refreshing, setRefreshing] = useState(false);
  // 瀏覽器沒有清 HTTP 快取的 API；cache:'reload' 會繞過並覆寫該 URL 的快取，之後 reload 就拿到新檔。
  const reloadFresh = async () => {
    setRefreshing(true);
    const urls = [location.href, ...[...document.querySelectorAll('script[src],link[rel=stylesheet][href]')]
      .map((el) => el.src || el.href)]
      .filter((u) => new URL(u, location.href).origin === location.origin);
    await Promise.all(urls.map((u) => fetchWithTimeout(u, { cache: 'reload' }).catch(() => {})));
    location.reload();
  };
  return (
    <div className="ra-set-body">
      <SettingsGroup title="版本">
        <SettingRow name="版本" control={<span className="ra-mono select-text text-sm text-ra-t2">v{buildInfo?.version || '—'}</span>} />
        <SettingRow name="SHA" control={<span className="ra-mono select-text text-sm text-ra-t2" title={buildInfo?.sha || 'unknown'}>{buildInfo?.sha?.slice(0, 7) || '—'}</span>} />
      </SettingsGroup>
      {desktopUpdate ? (
        <SettingsGroup title="更新">
          <div className="ra-set-row stack">
            {controls ? (
              <DesktopUpdateSection
                status={desktopUpdate.status}
                laterVersion={desktopUpdate.laterVersion}
                request={desktopUpdate.request}
                later={desktopUpdate.later}
                showOffer={desktopUpdate.showOffer}
                remote={desktopUpdate.remote}
                hostUpdated={desktopUpdate.hostUpdated}
              />
            ) : <WebUpdateSection status={desktopUpdate.webStatus} />}
          </div>
        </SettingsGroup>
      ) : null}
      <SettingsGroup title="這個裝置">
        <SettingRow name="清除快取並重新載入" hint="更新後畫面沒變時用：重新下載本站的腳本與樣式，再重新載入頁面。"
          control={<button type="button" onClick={reloadFresh} disabled={refreshing} className={settingsBtnCls}>
            {refreshing ? '重新載入中…' : '重新載入'}
          </button>} />
      </SettingsGroup>
    </div>
  );
}

/** 登入與鎖定：App 鎖定、登入有效期；伺服器允許時多一組改網頁密碼（真正權限仍由伺服器驗證）。 */
function LoginLockSection({ passwordChange }) {
  return (
    <>
      <AppLockSettings />
      <RuntimePrefsSettings part="login" />
      {passwordChange && (
        <div className="ra-set-body">
          <SettingsGroup title="網頁密碼"><PasswordSettings /></SettingsGroup>
        </div>
      )}
    </>
  );
}

/** 系統資源與日誌合成一頁，上方切換。日誌自己管捲動，所以外層容器在日誌時不捲。 */
function SystemLogsSection({ view, setView }) {
  return (
    <div className={view === 'logs' ? 'flex h-full min-h-0 flex-col gap-3' : 'flex flex-col gap-3'}>
      <div role="tablist" aria-label="系統資源與日誌" className="ra-set-seg w-fit">
        {[['stats', '系統資源'], ['logs', '日誌']].map(([id, label]) => (
          <button key={id} type="button" role="tab" aria-selected={view === id} onClick={() => setView(id)}>{label}</button>
        ))}
      </div>
      {view === 'logs' ? <div className="min-h-0 flex-1"><LogsSection /></div> : <SystemStatsSection />}
    </div>
  );
}

function SettingsModal({ open, onClose, onJumpToSession = null, desktopUpdate = null, openTarget = null }) {
  const [section, setSection] = useState('general');
  const mobile = useMediaQuery('(max-width: 639px), (max-width: 1023px) and (pointer: coarse)');
  // ponytail: two modal levels only; keep navigation local rather than adding routes.
  const [mobileDetail, setMobileDetailState] = useState(false);
  // 手機兩層切換的滑入動畫只在使用者點進／返回時播（開啟設定時直接到位）
  const [mobileNavAnim, setMobileNavAnim] = useState(false);
  const setMobileDetail = (value, animate = false) => { setMobileNavAnim(animate); setMobileDetailState(value); };
  const [systemView, setSystemView] = useState('stats');
  const backRef = useRef(null);
  const updateOpenNonce = desktopUpdate ? desktopUpdate.openNonce : 0;
  const [draft, setDraft] = useState(() => readStoredAppearance());
  const [savedFlash, setSavedFlash] = useState(false);
  const [saveError, setSaveError] = useState('');
  const [saving, setSaving] = useState(false);
  const [buildInfo, setBuildInfo] = useState(null);

  // 開啟時重新從 localStorage 載入，避免上次關閉未存的草稿殘留。
  useEffect(() => {
    setMobileDetail(false);
    if (open) {
      setDraft(readStoredAppearance());
      setSaveError('');
      setSavedFlash(false);
      fetchServerConfig().then(setBuildInfo);
    }
  }, [open]);

  // 更新通知直接進入「關於與更新」；一般開啟仍從手機分類清單開始。
  useEffect(() => {
    if (updateOpenNonce > 0) {
      setSection('about');
      setMobileDetail(true);
    }
  }, [updateOpenNonce]);

  // 右側任務欄的入口直接打開「一般」，並捲到任務模式上限。
  useEffect(() => {
    if (!open || !openTarget || !openTarget.section) return undefined;
    setSection(openTarget.section);
    setMobileDetail(true);
    if (openTarget.focus !== 'task-limits') return undefined;
    let tries = 0;
    let timer = 0;
    const reveal = () => {
      const group = document.getElementById('task-mode-settings');
      const input = document.getElementById('task-global-limit');
      if (group) group.scrollIntoView({ block: 'nearest' });
      if (input && !input.disabled) {
        input.focus({ preventScroll: true });
        return;
      }
      if (tries++ < 20) timer = setTimeout(reveal, 50);
    };
    timer = setTimeout(reveal, 0);
    return () => clearTimeout(timer);
  }, [open, openTarget]);

  const dialogRef = useRef(null);
  // 原生 modal 提供對話框語意、焦點容納、Esc 關閉與關閉後的焦點還原。
  // 不要加 role="dialog"／aria-modal／焦點陷阱／Esc handler（見 docs/spec/frontend-architecture.md 第 5 節）。
  // 手機第二層的 Esc 要「返回分類」而不是關閉，改由 onCancel 攔截。
  useLayoutEffect(() => {
    if (!open) return undefined;
    const dialog = dialogRef.current;
    dialog.showModal();
    return () => dialog.close();
  }, [open]);

  // 手機版的刻意焦點轉移（進第二層移到返回鍵、回第一層移到剛才的分類）。
  // 桌面不處理：原生 modal 自己會把焦點放進對話框。
  useEffect(() => {
    if (!open || !mobile) return;
    const dialog = dialogRef.current;
    const target = mobileDetail ? backRef.current : dialog?.querySelector(`[data-settings-section="${section}"]`);
    target?.focus({ preventScroll: true });
  }, [open, mobile, mobileDetail]);

  if (!open) return null;

  const handleSave = async () => {
    setSaveError('');
    saveStoredAppearance(draft);
    applyAppearance(draft);
    setSaving(true);
    try {
      const saved = await putAppearance(draft);
      saveStoredAppearance(saved);
      setDraft(saved);
      setSavedFlash(true);
      setTimeout(() => setSavedFlash(false), 1500);
    } catch (e) {
      setSaveError((e && e.message) || '伺服器未存到');
    } finally {
      setSaving(false);
    }
  };

  const handleReset = () => {
    setDraft({ ...APPEARANCE_DEFAULTS });
    setSaveError('');
  };
  const sections = SETTINGS_SECTIONS;
  const enterSection = (id) => { setSection(id); setMobileDetail(true, true); };
  const showAppearanceActions = section === 'appearance';
  const sectionLabel = sections.find((s) => s.id === section)?.label;
  const logsView = section === 'system' && systemView === 'logs';
  const navButton = (s) => (
    <button
      key={s.id}
      type="button"
      data-settings-section={s.id}
      aria-current={!mobile && section === s.id ? 'page' : undefined}
      onClick={() => enterSection(s.id)}
      className="ra-set-nav-btn"
    >
      <SettingsIcon id={s.id} />
      <span className="min-w-0 flex-1 truncate">{s.label}</span>
      {s.id === 'about' && desktopUpdate?.hasUpdate && <span className="ra-set-dot" role="img" aria-label="有可用更新" />}
      {mobile && <span className="ra-set-chev" aria-hidden="true">›</span>}
    </button>
  );

  return (
    <dialog
      ref={dialogRef}
      className={`ra-dialog ra-dialog-settings overflow-hidden bg-ra-bg text-ra-t1 accent-[var(--ra-accent)] shadow-2xl shadow-black/40 ${mobile ? 'mobile flex-col' : 'rounded-xl border border-ra-line'}`}
      style={mobile ? { paddingBottom: 'max(env(safe-area-inset-bottom, 0px), var(--tg-safe-area-inset-bottom, 0px))' } : undefined}
      aria-labelledby="settings-modal-title"
      onClose={onClose}
      onCancel={(e) => {
        // 手機第二層：Esc／返回手勢先回到分類清單，不關閉整個設定
        if (mobile && mobileDetail) { e.preventDefault(); setMobileDetail(false, true); }
      }}
      onClick={(e) => {
        // 點 backdrop 時 target 也是 <dialog>（它的 padding 與子元素間隙同理），所以測指標位置而不是 target
        if (e.target !== e.currentTarget) return;
        const r = e.currentTarget.getBoundingClientRect();
        if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) e.currentTarget.close();
      }}
    >
        {mobile && <header className="flex shrink-0 items-center gap-2 border-b border-ra-line px-3 pb-2"
          style={{ paddingTop: 'calc(max(8px, env(safe-area-inset-top, 0px), var(--tg-safe-area-inset-top, 0px)) + var(--tg-content-safe-top, 0px))' }}>
          {mobileDetail && <button type="button" ref={backRef} aria-label="返回設定分類"
            className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised focus-visible:outline focus-visible:outline-2 focus-visible:outline-ra-accent-text"
            onClick={() => setMobileDetail(false, true)}>
            <svg viewBox="0 0 24 24" className="h-5 w-5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m14 6-6 6 6 6" /></svg>
          </button>}
          <h2 id="settings-modal-title" className="flex-1 px-2 text-lg font-medium text-ra-t1">{mobileDetail ? sectionLabel : '設定'}</h2>
          <button type="button" aria-label="關閉設定" onClick={() => dialogRef.current?.close()}
            className="flex h-12 w-12 shrink-0 items-center justify-center rounded-lg text-ra-t2 hover:bg-ra-raised focus-visible:outline focus-visible:outline-2 focus-visible:outline-ra-accent-text">
            <svg viewBox="0 0 24 24" className="h-5 w-5" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6" /></svg>
          </button>
        </header>}
        {/* 手機第一層：分組卡片 */}
        {mobile && !mobileDetail && <nav aria-label="設定分類" className={`${mobileNavAnim ? 'ra-slide-from-left ' : ''}app-scroll min-h-0 flex-1 overflow-y-auto overscroll-contain bg-ra-sunken p-3`}>
          {settingsNavGroups(sections).map((g) => (
            <div key={g.title} className="ra-set-m-group">
              <div className="ra-set-m-title">{g.title}</div>
              <div className="ra-set-m-card">{g.items.map(navButton)}</div>
            </div>
          ))}
        </nav>}
        {/* 桌面側欄：同樣的分組，系統組前加分隔線 */}
        {!mobile && <div className="flex w-48 min-h-0 shrink-0 flex-col border-r border-ra-line bg-ra-sunken">
          <div id="settings-modal-title" className="px-4 pb-3 pt-5 text-lg font-medium text-ra-t1">設定</div>
          <nav aria-label="設定分類" className="flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto overscroll-contain px-2 pb-3">
            {settingsNavGroups(sections).map((g, i) => (
              <React.Fragment key={g.title}>
                {i > 0 && <div className="ra-set-nav-sep" role="separator" />}
                {g.items.map(navButton)}
              </React.Fragment>
            ))}
          </nav>
        </div>}

        {/* 右側內容 */}
        {(!mobile || mobileDetail) && <div className={`${mobile && mobileNavAnim ? 'ra-slide-from-right ' : ''}flex min-h-0 min-w-0 flex-1 flex-col`}>
          {!mobile && <div className="shrink-0 border-b border-ra-line-soft px-6 py-3">
            <h3 className="text-lg font-medium leading-7 text-ra-t1">{sectionLabel}</h3>
          </div>}
          {/* 日誌自己管捲動（清單內捲、頂部工具列固定），所以外層不捲 */}
          <div className={`app-scroll min-h-0 min-w-0 flex-1 overscroll-contain px-6 ${logsView ? 'overflow-hidden py-4' : 'overflow-y-auto py-6'} ${mobile ? '[&_button]:min-h-12 [&_input[type=text]]:min-h-12 [&_input[type=number]]:min-h-12 [&_select]:min-h-12' : ''}`}>
            {section === 'general' && <GeneralSection />}
            {section === 'appearance' && <AppearanceSection draft={draft} setDraft={setDraft} />}
            {section === 'notify' && <RuntimePrefsSettings part="notify" />}
            {section === 'profiles' && <AgentProfileSettings />}
            {section === 'instructions' && <GeneralSection part="instructions" />}
            {section === 'automation' && <GeneralSection part="automation" />}
            {section === 'schedules' && <ScheduleSettings />}
            {section === 'mcp' && <MCPSettings />}
            {section === 'plugins' && <PluginSettings />}
            {section === 'shares' && <SharesSection onJumpToSession={onJumpToSession} />}
            {section === 'lock' && <LoginLockSection passwordChange={buildInfo?.password_change === true} />}
            {section === 'server' && <ServerSettings />}
            {section === 'system' && <SystemLogsSection view={systemView} setView={setSystemView} />}
            {section === 'about' && <AboutSection buildInfo={buildInfo} desktopUpdate={desktopUpdate} />}
          </div>
          {/* 底部列：每頁都有「關閉」；外觀頁多了還原預設與儲存（外觀要按儲存才存） */}
          <div className={`flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-ra-line px-6 py-3 ${mobile ? '[&_button]:min-h-12' : ''}`}>
            {showAppearanceActions && (
              <button type="button" onClick={handleReset} className={settingsBtnCls}>
                還原預設
              </button>
            )}
            <div className="ml-auto flex flex-wrap items-center justify-end gap-3">
              {showAppearanceActions && saveError && <span role="alert" className="min-w-0 text-[13px] leading-5 text-red-400">{saveError}</span>}
              {showAppearanceActions && !saveError && savedFlash && <span role="status" className="ra-set-saved">已儲存</span>}
              <button
                type="button"
                // 走原生 close()，onClose 由 close 事件觸發，瀏覽器才會把焦點還給開啟者
                onClick={() => dialogRef.current?.close()}
                className={settingsBtnCls}
              >
                關閉
              </button>
              {showAppearanceActions && (
                <button type="button" onClick={handleSave} disabled={saving} className={settingsPrimaryCls}>
                  {saving ? '儲存中…' : '儲存'}
                </button>
              )}
            </div>
          </div>
        </div>}
    </dialog>
  );
}
