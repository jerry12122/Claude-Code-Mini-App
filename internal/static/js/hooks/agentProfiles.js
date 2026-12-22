/**
 * Agent 帳號清單（設定 → Agent 帳號、新建會話、額度用完的切換卡共用）。
 * 伺服器只回帳號名稱、顯示名稱、設定目錄與登入狀態，不回環境變數的值。
 * 清單在模組內快取；設定頁改過後呼叫 notifyAgentProfilesChanged() 讓各處重讀。
 */
const AGENT_PROFILES_EVENT = 'ra-agent-profiles-changed';
let agentProfilesCache = null;
let agentProfilesInflight = null;

function loadAgentProfiles(force = false) {
  if (!force && agentProfilesCache) return Promise.resolve(agentProfilesCache);
  if (!force && agentProfilesInflight) return agentProfilesInflight;
  agentProfilesInflight = apiFetch('/agent-profiles')
    .then((res) => (res.ok ? res.json() : { profiles: [], agents: [] }))
    .catch(() => ({ profiles: [], agents: [] }))
    .then((data) => {
      agentProfilesCache = { profiles: data.profiles || [], agents: data.agents || [] };
      agentProfilesInflight = null;
      return agentProfilesCache;
    });
  return agentProfilesInflight;
}

function setAgentProfilesCache(data) {
  agentProfilesCache = { profiles: data.profiles || [], agents: data.agents || [] };
  window.dispatchEvent(new Event(AGENT_PROFILES_EVENT));
}

function notifyAgentProfilesChanged() {
  loadAgentProfiles(true).then(() => window.dispatchEvent(new Event(AGENT_PROFILES_EVENT)));
}

/** 某個 agent 的帳號清單（不含伺服器預設登入）。 */
function agentProfilesFor(profiles, agentType) {
  return (profiles || []).filter((p) => p.agent_type === agentType);
}

/** 帳號選單裡代表「伺服器預設登入」的值；伺服器存進會話時轉成空字串。帳號名稱只能小寫英數開頭，不會撞名。 */
const AGENT_SERVER_ACCOUNT = '@server';

/**
 * 帳號選單的選項：伺服器預設登入排第一，後面是這個 agent 的帳號。
 * 沒有加任何帳號時，只要讀得到伺服器預設登入的 email 或登入資訊，也列出它（讓人看得出會用哪個帳號）；
 * 兩者都沒有時回空陣列，介面不顯示選單。沒有帳號勾預設時，伺服器預設登入就是預設。
 */
function agentProfileOptions(data, agentType) {
  const list = agentProfilesFor(data && data.profiles, agentType);
  const meta = ((data && data.agents) || []).find((a) => a.agent_type === agentType);
  if (!meta && list.length === 0) return [];
  const identity = (meta && meta.default_identity) || {};
  const login = (meta && meta.default_login) || 'unknown';
  if (list.length === 0 && !agentIdentityText(identity) && login !== 'yes') return [];
  const server = {
    name: AGENT_SERVER_ACCOUNT, label: '伺服器預設登入', server: true,
    login, identity, default: !list.some((p) => p.default),
  };
  return [server, ...list];
}

/** 登入資訊的一行文字：email · 方案，或「API key」；讀不到時空字串。 */
function agentIdentityText(identity) {
  if (!identity) return '';
  if (identity.method === 'api_key') return 'API key';
  const parts = [];
  if (identity.email) parts.push(identity.email);
  if (identity.plan) parts.push(identity.plan.charAt(0).toUpperCase() + identity.plan.slice(1));
  if (parts.length === 0 && identity.method === 'oauth') parts.push('已用訂閱登入');
  return parts.join(' · ');
}

/** 選單目前選中的值：value 空字串＝跟著預設走（勾預設的帳號，沒有就是伺服器預設登入）。 */
function agentProfileCurrent(options, value) {
  if (value) return value;
  const d = (options || []).find((o) => o.default);
  return d ? d.name : AGENT_SERVER_ACCOUNT;
}

/** 會話換了帳號時（額度用完的切換卡）發出的事件；App 收到後更新手上的會話資料。 */
const SESSION_LAUNCH_EVENT = 'ra-session-launch-changed';

/**
 * 通知 App 某個會話的啟動設定變了。手機在聊天畫面時沒有掛側欄，不會重抓會話清單，
 * 不通知的話手上的會話資料會一直停在舊帳號。
 */
function notifySessionLaunchChanged(sessionId, agentProfile, workDir) {
  if (!sessionId) return;
  window.dispatchEvent(new CustomEvent(SESSION_LAUNCH_EVENT, {
    detail: { id: sessionId, agent_profile: agentProfile || '', work_dir: workDir || '' },
  }));
}

/** 既有會話存的帳號轉成選單值：空字串是伺服器預設登入，不是「跟著預設走」。 */
function sessionProfileValue(profile) {
  return profile || AGENT_SERVER_ACCOUNT;
}

function agentProfileLabel(p) {
  if (!p) return '';
  return p.label || p.name;
}

/** enabled 為 false 時不向伺服器要清單（訪客沒有權限讀帳號）。 */
function useAgentProfiles(enabled = true) {
  const [data, setData] = useState(agentProfilesCache || { profiles: [], agents: [] });
  useEffect(() => {
    if (!enabled) return undefined;
    let alive = true;
    const sync = () => { if (alive && agentProfilesCache) setData(agentProfilesCache); };
    loadAgentProfiles().then(sync);
    window.addEventListener(AGENT_PROFILES_EVENT, sync);
    return () => { alive = false; window.removeEventListener(AGENT_PROFILES_EVENT, sync); };
  }, [enabled]);
  return data;
}

/**
 * 既有會話用的帳號（唯讀）：不同帳號的 CLI 對話紀錄不相通，會話建立後不能換帳號，只顯示。
 * 回傳 { label, idText, text }；沒加帳號、也讀不到伺服器預設登入的資訊時回 null（不顯示）。
 */
function sessionAccountInfo(data, session, agentType) {
  if (!session) return null;
  const type = session.agent_type || agentType;
  if (!type || type === 'telegram') return null;
  const options = agentProfileOptions(data, type);
  const value = sessionProfileValue(session.agent_profile);
  const p = options.find((o) => o.name === value) || (session.agent_profile ? { name: session.agent_profile } : null);
  if (!p) return null;
  const label = agentProfileLabel(p) || p.name;
  const idText = agentIdentityText(p.identity);
  return { label, idText, text: idText ? `${label} · ${idText}` : label };
}
