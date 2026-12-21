// #67：只有一個 Agent 帳號時也要顯示帳號選單，並把伺服器預設登入列為選項。
const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/hooks/agentProfiles.js'), 'utf8');
const context = vm.createContext({ console, window: { addEventListener() {}, removeEventListener() {}, dispatchEvent() {} }, Event: class {} });
vm.runInContext(source, context);
const { agentProfileOptions, agentProfileCurrent, sessionProfileValue } = context;
const SERVER = '@server';

const agents = [{ agent_type: 'claude', default_login: 'yes' }, { agent_type: 'codex', default_login: 'no' }];

test('沒有帳號時不顯示選單', () => {
  assert.strictEqual(agentProfileOptions({ profiles: [], agents }, 'claude').length, 0);
  assert.strictEqual(agentProfileOptions(null, 'claude').length, 0);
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
  assert.strictEqual(agentProfileOptions(data, 'claude').length, 0);
  assert.strictEqual(agentProfileOptions(data, 'codex')[0].login, 'no');
});

test('既有會話的空帳號是伺服器預設登入', () => {
  assert.strictEqual(sessionProfileValue(''), SERVER);
  assert.strictEqual(sessionProfileValue(undefined), SERVER);
  assert.strictEqual(sessionProfileValue('work'), 'work');
});
