// 帳號選擇：新建會話與切換啟動設定共用。第一個選項是伺服器預設登入，後面是設定頁加的帳號；
// 這個 agent 一個帳號都沒有時不顯示。
// value 為空字串代表「跟著預設走」（伺服器決定）；AGENT_SERVER_ACCOUNT 代表伺服器預設登入。
function AgentProfilePicker({ agentType, value, onChange, disabled = false }) {
  const data = useAgentProfiles();
  const list = agentProfileOptions(data, agentType);
  if (list.length === 0) return null;
  const current = agentProfileCurrent(list, value);
  const chosen = list.find((p) => p.name === current);
  return (
    <div>
      <div className="text-[10px] uppercase tracking-wide text-gray-500 mb-1">帳號</div>
      <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="帳號">
        {list.map((p) => {
          const active = p.name === current;
          return (
            <button
              key={p.name}
              type="button"
              role="radio"
              aria-checked={active}
              disabled={disabled}
              onClick={() => onChange(p.name)}
              className={`inline-flex items-center gap-1.5 rounded-[9px] border px-3 py-1.5 text-xs font-semibold transition-colors ${
                active
                  ? 'border-violet-500/60 bg-violet-500/15 text-violet-200'
                  : 'border-ra-line bg-ra-card text-ra-t4 hover:text-ra-t2'
              }`}
            >
              {agentProfileLabel(p)}{p.default ? '（預設）' : ''}
            </button>
          );
        })}
      </div>
      {chosen && chosen.login === 'no' && (
        <p className="text-xs text-ra-t4">{chosen.server ? '伺服器預設登入' : '這個帳號'}還沒登入，送出前請先在伺服器上登入（設定 → Agent 帳號 有指令）。</p>
      )}
    </div>
  );
}
