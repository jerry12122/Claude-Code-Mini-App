// 設定 → MCP 的純函式：連線網址、給 agent 貼的設定範例、token 顯示文字。無 JSX，供 scripts/mcp-settings.test.cjs 直接載入。

/** token 範例的佔位字；產生 token 後才換成真的值。 */
const MCP_TOKEN_PLACEHOLDER = '<你的 token>';

/** 連線範例的頁籤。 */
const MCP_SNIPPET_KINDS = [
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'json', label: '通用 JSON' },
];

/** /mcp 的完整網址：用目前頁面的來源，與使用者開設定頁的網址一致。 */
function mcpEndpointUrl(origin, path = '/mcp') {
  return String(origin || '').replace(/\/+$/, '') + (path || '/mcp');
}

/** 給各家 agent 貼的連線設定。token 空白時放佔位字，避免把真 token 留在畫面上。 */
function mcpConnectSnippet(kind, url, token) {
  const t = token || MCP_TOKEN_PLACEHOLDER;
  if (kind === 'codex') {
    // Codex 從環境變數讀 Bearer token，token 不寫進 config.toml。
    return [
      '# ~/.codex/config.toml',
      '[mcp_servers.miniapp]',
      `url = "${url}"`,
      'bearer_token_env_var = "MINIAPP_MCP_TOKEN"',
      '',
      `# 再設定環境變數 MINIAPP_MCP_TOKEN=${t}`,
    ].join('\n');
  }
  if (kind === 'json') {
    return JSON.stringify({
      mcpServers: { miniapp: { type: 'http', url, headers: { Authorization: `Bearer ${t}` } } },
    }, null, 2);
  }
  return `claude mcp add --transport http miniapp ${url} \\\n  --header "Authorization: Bearer ${t}"`;
}

/** 最後使用時間的顯示文字；沒用過回「還沒用過」。 */
function mcpLastUsedText(iso, now = Date.now()) {
  if (!iso) return '還沒用過';
  const at = Date.parse(iso);
  if (!Number.isFinite(at)) return '還沒用過';
  const minutes = Math.floor(Math.max(0, now - at) / 60000);
  if (minutes < 1) return '剛剛';
  if (minutes < 60) return `${minutes} 分鐘前`;
  const hours = Math.floor(minutes / 60);
  if (hours < 24) return `${hours} 小時前`;
  return `${Math.floor(hours / 24)} 天前`;
}

/** 跳數輸入框失焦時的判斷：不合法就退回原值、不送出。 */
function mcpHopsDecision(draft, current, min = 1, max = 20) {
  const n = Number(String(draft).trim());
  if (!Number.isInteger(n) || n < min || n > max) return { put: false, draft: String(current) };
  return { put: n !== current, value: n, draft: String(n) };
}
