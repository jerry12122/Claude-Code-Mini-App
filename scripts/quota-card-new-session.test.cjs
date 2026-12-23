const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const read = (name) => fs.readFileSync(path.join(__dirname, '../internal/static/js', name), 'utf8').replace(/\r\n/g, '\n');

function handler(source, start, end, globals, name) {
  const context = vm.createContext({ ...globals });
  const offset = source.indexOf(start);
  assert.ok(offset >= 0, start);
  vm.runInContext(source.slice(offset, source.indexOf(end, offset)) + `\nglobalThis.handler = ${name};`, context);
  return context.handler;
}

const card = read('chat/AccountSwitchCard.js');
assert.match(card, /開新會話接手/);
assert.doesNotMatch(card, /切到「/);
assert.doesNotMatch(card, /\/launch/);
assert.doesNotMatch(card, /apiFetch/);

const chat = read('chat/ChatView.js');
assert.match(chat, /openQuotaTakeoverComposer/);
assert.doesNotMatch(chat, /\/sessions\/.*\/launch/);
assert.doesNotMatch(chat, /onContinue/);

const app = read('app.js');
assert.doesNotMatch(app, /SESSION_LAUNCH_EVENT/);

let prefill;
handler(chat, '  const openQuotaTakeoverComposer =', '\n  const agentRunning', {
  accountOffer: {
    label: '公司',
    account: 'work',
    window: '5 小時',
    resend_text: '把測試跑完',
    mcp_enabled: false,
  },
  session: {
    id: 's1',
    name: '修 bug',
    work_dir: '/repo',
    agent_type: 'claude',
    permission_mode: 'acceptEdits',
    model: 'sonnet',
    effort: 'high',
    cli_extra_args: ['--verbose'],
    system_instruction: '用正體中文',
  },
  mode: 'acceptEdits',
  modelSel: 'sonnet',
  effortSel: 'high',
  messages: [{ role: 'user', content: '先看 git' }],
  queue: [],
  onOpenComposer: (value) => { prefill = value; },
  extractModelFromCliArgs: () => '',
  cliArgsWithoutModel: (value) => value,
  agentTypeForCreate: (value) => value,
  normalizePermMode: (_agent, value) => value,
  buildHandoffDraftMessage: (handoff, history) => `${handoff.last_prompt}|${history.length}|${handoff.reason}`,
}, 'openQuotaTakeoverComposer')({ name: 'personal', label: '私人' });

assert.equal(prefill.name, '修 bug（接手）');
assert.equal(prefill.workDir, '/repo');
assert.equal(prefill.agent, 'claude');
assert.equal(prefill.mode, 'acceptEdits');
assert.equal(prefill.model, 'sonnet');
assert.equal(prefill.effort, 'high');
assert.equal(prefill.systemInstruction, '用正體中文');
assert.equal(prefill.profile, 'personal');
assert.equal(prefill.cliExtra, '--verbose');
assert.match(prefill.message, /把測試跑完/);
assert.match(prefill.message, /5 小時用完/);

handler(chat, '  const openQuotaTakeoverComposer =', '\n  const agentRunning', {
  accountOffer: {
    label: '公司',
    account: 'work',
    window: '5 小時',
    resend_text: '',
    mcp_enabled: false,
  },
  session: {
    id: 's1',
    name: '修 bug',
    work_dir: '/repo',
    agent_type: 'claude',
    permission_mode: 'acceptEdits',
    model: 'sonnet',
    effort: 'high',
    cli_extra_args: [],
    system_instruction: '',
  },
  mode: 'acceptEdits',
  modelSel: 'sonnet',
  effortSel: 'high',
  messages: [{ role: 'user', content: '先看 git' }],
  queue: [{ content: '把測試跑完' }, { content: '再補文件' }],
  onOpenComposer: (value) => { prefill = value; },
  extractModelFromCliArgs: () => '',
  cliArgsWithoutModel: (value) => value,
  agentTypeForCreate: (value) => value,
  normalizePermMode: (_agent, value) => value,
  buildHandoffDraftMessage: (handoff) => `${handoff.last_prompt}|${handoff.reason}`,
}, 'openQuotaTakeoverComposer')({ name: 'personal', label: '私人' });

assert.match(prefill.message, /把測試跑完/);
assert.match(prefill.message, /再補文件/);
assert.match(prefill.message, /佇列還有未送出的訊息/);
assert.doesNotMatch(prefill.message, /沒有可接續/);

const socket = read('hooks/useChatSocket.js');
assert.ok(socket.indexOf('const accountOfferCache') < socket.indexOf('function useChatSocket'));
assert.match(socket, /\/\*\*\n \* ChatView 的 WebSocket 生命週期[\s\S]*?\*\/\n\nfunction useChatSocket/);
assert.doesNotMatch(socket, /setAccountOfferState\(\(prev\) => \{[\s\S]*writeAccountOfferCache/);
assert.match(socket, /writeAccountOfferCache\(session\.id, next\);\n    accountOfferRef\.current = next;/);
assert.match(socket, /laterTurnAfterOfferRef/);
assert.match(chat, /accountOfferExpired\(accountOffer\)/);

const cacheSrc = socket.slice(0, socket.indexOf('/**\n * ChatView 的 WebSocket 生命週期'));
const cacheCtx = vm.createContext({ Date });
vm.runInContext(`${cacheSrc}
globalThis.api = { accountOfferExpired, readAccountOfferCache, writeAccountOfferCache, accountOfferCache };`, cacheCtx);
const { accountOfferExpired, readAccountOfferCache, writeAccountOfferCache, accountOfferCache } = cacheCtx.api;

assert.equal(accountOfferExpired({ resets_at: '2020-01-01T00:00:00Z' }, Date.parse('2026-01-01T00:00:00Z')), true);
assert.equal(accountOfferExpired({ resets_at: '2099-01-01T00:00:00Z' }, Date.parse('2026-01-01T00:00:00Z')), false);
assert.equal(accountOfferExpired({ label: '公司' }), false);

writeAccountOfferCache('s1', { label: '公司', resets_at: '2020-01-01T00:00:00Z' });
assert.equal(accountOfferCache.has('s1'), false);
writeAccountOfferCache('s1', { label: '公司', resets_at: '2099-01-01T00:00:00Z' });
assert.equal(readAccountOfferCache('s1').label, '公司');
accountOfferCache.set('s1', { label: '公司', resets_at: '2020-01-01T00:00:00Z' });
assert.equal(readAccountOfferCache('s1'), null);
assert.equal(accountOfferCache.has('s1'), false);

const jsRoot = path.join(__dirname, '../internal/static/js');
const walk = (dir) => fs.readdirSync(dir, { withFileTypes: true }).flatMap((entry) => {
  const full = path.join(dir, entry.name);
  if (entry.isDirectory()) return entry.name === 'vendor' ? [] : walk(full);
  return entry.name.endsWith('.js') ? [full] : [];
});
for (const file of walk(jsRoot)) {
  const src = fs.readFileSync(file, 'utf8');
  assert.doesNotMatch(src, /\/sessions\/\$\{[^}]+\}\/launch/, `${path.relative(jsRoot, file)} 還在打 /launch`);
  assert.doesNotMatch(src, /\/sessions\/:id\/launch/, `${path.relative(jsRoot, file)} 還在打 /launch`);
}

console.log('quota card new session: card copy, takeover prefill, no /launch passed');
