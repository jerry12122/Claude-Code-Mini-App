/**
 * Agent 帳號清單（設定 → Agent 帳號、新建會話、切換啟動設定共用）。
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

/** 某個 agent 的帳號清單；只有一個或沒有時介面不顯示帳號選擇。 */
function agentProfilesFor(profiles, agentType) {
  return (profiles || []).filter((p) => p.agent_type === agentType);
}

function agentProfileLabel(p) {
  if (!p) return '';
  return p.label || p.name;
}

function useAgentProfiles() {
  const [data, setData] = useState(agentProfilesCache || { profiles: [], agents: [] });
  useEffect(() => {
    let alive = true;
    const sync = () => { if (alive && agentProfilesCache) setData(agentProfilesCache); };
    loadAgentProfiles().then(sync);
    window.addEventListener(AGENT_PROFILES_EVENT, sync);
    return () => { alive = false; window.removeEventListener(AGENT_PROFILES_EVENT, sync); };
  }, []);
  return data;
}
