const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/hooks/mcpSettings.js'), 'utf8');
const context = vm.createContext({ console, JSON, Number, Date, String, Math });
vm.runInContext(source, context);
const { mcpEndpointUrl, mcpConnectSnippet, mcpLastUsedText, mcpHopsDecision } = context;
// const 不會掛在 vm 的全域物件上，這裡直接寫佔位字。
const MCP_TOKEN_PLACEHOLDER = '<你的 token>';

test('端點網址：去掉結尾斜線', () => {
  assert.strictEqual(mcpEndpointUrl('https://example.test/'), 'https://example.test/mcp');
  assert.strictEqual(mcpEndpointUrl('http://10.0.0.2:8080', '/mcp'), 'http://10.0.0.2:8080/mcp');
});

test('連線範例：沒 token 時放佔位字，有 token 時帶入', () => {
  const url = 'https://example.test/mcp';
  const claude = mcpConnectSnippet('claude', url, '');
  assert.ok(claude.includes(`claude mcp add --transport http miniapp ${url}`));
  assert.ok(claude.includes(`Bearer ${MCP_TOKEN_PLACEHOLDER}`));
  assert.ok(mcpConnectSnippet('claude', url, 'mcp_secret').includes('Bearer mcp_secret'));

  const codex = mcpConnectSnippet('codex', url, '');
  assert.ok(codex.includes('[mcp_servers.miniapp]'));
  assert.ok(codex.includes('bearer_token_env_var = "MINIAPP_MCP_TOKEN"'));

  const json = JSON.parse(mcpConnectSnippet('json', url, 'mcp_secret'));
  assert.deepStrictEqual(json.mcpServers.miniapp, { type: 'http', url, headers: { Authorization: 'Bearer mcp_secret' } });
});

test('最後使用時間', () => {
  const now = Date.parse('2026-12-19T12:00:00Z');
  assert.strictEqual(mcpLastUsedText(null, now), '還沒用過');
  assert.strictEqual(mcpLastUsedText('2026-12-19T11:59:40Z', now), '剛剛');
  assert.strictEqual(mcpLastUsedText('2026-12-19T11:45:00Z', now), '15 分鐘前');
  assert.strictEqual(mcpLastUsedText('2026-12-19T09:00:00Z', now), '3 小時前');
  assert.strictEqual(mcpLastUsedText('2026-12-16T12:00:00Z', now), '3 天前');
});

test('跳數輸入：範圍外或非整數退回原值', () => {
  assert.deepStrictEqual({ ...mcpHopsDecision('8', 5) }, { put: true, value: 8, draft: '8' });
  assert.deepStrictEqual({ ...mcpHopsDecision('5', 5) }, { put: false, value: 5, draft: '5' });
  assert.deepStrictEqual({ ...mcpHopsDecision('0', 5) }, { put: false, draft: '5' });
  assert.deepStrictEqual({ ...mcpHopsDecision('21', 5) }, { put: false, draft: '5' });
  assert.deepStrictEqual({ ...mcpHopsDecision('2.5', 5) }, { put: false, draft: '5' });
});
