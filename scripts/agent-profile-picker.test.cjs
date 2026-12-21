// #67：只有一個 Agent 帳號時也要顯示帳號選單，並把伺服器預設登入列為選項。
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/hooks/agentProfiles.js'), 'utf8');
const context = vm.createContext({ console, window: { addEventListener() {}, removeEventListener() {}, dispatchEvent() {} }, Event: class {} });
vm.runInContext(source, context);
const { agentProfileOptions, agentProfileCurrent, sessionProfileValue, agentIdentityText } = context;
const SERVER = '@server';

const agents = [{ agent_type: 'claude', default_login: 'yes' }, { agent_type: 'codex', default_login: 'no' }];

test('沒有帳號、也讀不到伺服器預設登入的資訊時不顯示選單', () => {
  const unknown = [{ agent_type: 'claude', default_login: 'no', default_identity: {} }];
  assert.strictEqual(agentProfileOptions({ profiles: [], agents: unknown }, 'claude').length, 0);
  assert.strictEqual(agentProfileOptions(null, 'claude').length, 0);
  assert.strictEqual(agentProfileOptions({ profiles: [], agents }, 'cursor').length, 0);
});

test('沒有帳號但讀得到伺服器預設登入：只列伺服器預設登入，帶 email', () => {
  const withId = [{ agent_type: 'claude', default_login: 'yes', default_identity: { email: 'me@example.com', plan: 'max', method: 'oauth' } }];
  const opts = agentProfileOptions({ profiles: [], agents: withId }, 'claude');
  assert.deepStrictEqual([...opts.map((o) => o.name)], [SERVER]);
  assert.strictEqual(agentIdentityText(opts[0].identity), 'me@example.com · Max');
  // 只看得出已登入、讀不到 email 時也列出
  const loginOnly = [{ agent_type: 'codex', default_login: 'yes', default_identity: {} }];
  assert.strictEqual(agentProfileOptions({ profiles: [], agents: loginOnly }, 'codex').length, 1);
});

test('登入資訊文字', () => {
  assert.strictEqual(agentIdentityText(null), '');
  assert.strictEqual(agentIdentityText({}), '');
  assert.strictEqual(agentIdentityText({ method: 'api_key' }), 'API key');
  assert.strictEqual(agentIdentityText({ email: 'a@b.c', method: 'oauth' }), 'a@b.c');
  assert.strictEqual(agentIdentityText({ plan: 'plus', method: 'oauth' }), 'Plus');
  assert.strictEqual(agentIdentityText({ method: 'oauth' }), '已用訂閱登入');
});

test('只有一個帳號、沒勾預設：伺服器預設登入排第一且是預設', () => {
  const data = { profiles: [{ agent_type: 'claude', name: 'work', label: '公司', default: false }], agents };
  const opts = agentProfileOptions(data, 'claude');
  assert.deepStrictEqual([...opts.map((o) => o.name)], [SERVER, 'work']);
  assert.strictEqual(opts[0].label, '伺服器預設登入');
  assert.strictEqual(opts[0].default, true);
  assert.strictEqual(opts[0].login, 'yes');
  assert.strictEqual(agentProfileCurrent(opts, ''), SERVER, '新會話沒選時應顯示伺服器預設登入');
  assert.strictEqual(agentProfileCurrent(opts, 'work'), 'work');
});

test('帳號勾了預設：選單預設選那個帳號，伺服器預設登入仍可選', () => {
  const data = { profiles: [{ agent_type: 'claude', name: 'work', default: true }, { agent_type: 'codex', name: 'x' }], agents };
  const opts = agentProfileOptions(data, 'claude');
  assert.deepStrictEqual([...opts.map((o) => o.name)], [SERVER, 'work']);
  assert.strictEqual(opts[0].default, false);
  assert.strictEqual(agentProfileCurrent(opts, ''), 'work');
  assert.strictEqual(agentProfileCurrent(opts, SERVER), SERVER);
});

test('其他 agent 的帳號不算', () => {
  const data = { profiles: [{ agent_type: 'codex', name: 'x' }], agents };
  // claude 沒有帳號，伺服器預設登入看得出已登入，所以只列它
  assert.deepStrictEqual([...agentProfileOptions(data, 'claude').map((o) => o.name)], [SERVER]);
  assert.strictEqual(agentProfileOptions(data, 'codex')[0].login, 'no');
});

test('既有會話的空帳號是伺服器預設登入', () => {
  assert.strictEqual(sessionProfileValue(''), SERVER);
  assert.strictEqual(sessionProfileValue(undefined), SERVER);
  assert.strictEqual(sessionProfileValue('work'), 'work');
});
