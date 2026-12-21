// 帳號選擇：新建會話與切換啟動設定共用。第一個選項是伺服器預設登入，後面是設定頁加的帳號；
// 每個選項下面一行是讀得到的 email／方案。沒加帳號、也讀不到伺服器預設登入的資訊時不顯示。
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
          const idText = agentIdentityText(p.identity);
          return (
            <button
              key={p.name}
              type="button"
              role="radio"
              aria-checked={active}
              disabled={disabled}
              onClick={() => onChange(p.name)}
              className={`inline-flex min-w-0 max-w-full flex-col items-start rounded-[9px] border px-3 py-1.5 text-left text-xs font-semibold transition-colors ${
                active
                  ? 'border-violet-500/60 bg-violet-500/15 text-violet-200'
                  : 'border-ra-line bg-ra-card text-ra-t4 hover:text-ra-t2'
              }`}
            >
              <span>{agentProfileLabel(p)}{p.default && list.length > 1 ? '（預設）' : ''}</span>
              {idText && <span className="max-w-full break-all text-[11px] font-normal opacity-80">{idText}</span>}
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

// 既有會話目前用的帳號（唯讀）。不同帳號的 CLI 對話紀錄不相通，所以會話建立後不能換帳號，只顯示。
function AgentProfileCurrentAccount({ agentType, profile }) {
  const data = useAgentProfiles();
  const options = agentProfileOptions(data, agentType);
  const value = sessionProfileValue(profile);
  const p = options.find((o) => o.name === value) || (profile ? { name: profile } : null);
  if (!p) return null;
  const idText = agentIdentityText(p.identity);
  return (
    <div>
      <div className="text-[10px] uppercase tracking-wide text-gray-500 mb-1">帳號</div>
      <p className="text-xs text-ra-t2 break-all" data-launch-account>
        <span className="font-semibold">{agentProfileLabel(p) || p.name}</span>{idText ? ` · ${idText}` : ''}
      </p>
      <p className="text-xs text-ra-t4">不同帳號的對話紀錄不相通，會話建立後不能換帳號；要用別的帳號請開新會話。</p>
    </div>
  );
}
