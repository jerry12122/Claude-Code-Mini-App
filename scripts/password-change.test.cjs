const { test } = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');
const fs = require('node:fs');
const path = require('node:path');
const core = fs.readFileSync(path.join(__dirname, '../internal/static/js/core/core.js'), 'utf8');
const auth = core.slice(core.indexOf('// Session storage also works'), core.indexOf('// WebSocket：'));

test('Password change preserves raw JSON and clears login only after success', async () => {
  const calls = []; let status = 403, cleared = 0;
  const context = vm.createContext({ tgApp: {}, isTelegram: false, isGuestMode: false,
    WEB_SESSION_STORAGE_KEY: 'web', localStorage: { getItem: () => 'synthetic-web-token' },
    handleUnauthorized: () => {}, resolveApiUrl: p => p,
    clearWebSession: () => cleared++,
    fetchWithTimeout: async (url, opts) => { calls.push({url, ...opts}); return {ok: status === 200, status, json: async () => ({error: 'not saved', code: 'current_password_invalid'})}; },
  });
  vm.runInContext(auth, context);
  const current = '  Old#:$`中文  ', next = '  New\'"\\#:$`中文  ';
  context.current = current; context.next = next;
  await assert.rejects(vm.runInContext('changeWebPassword(current, next)', context), /not saved/);
  assert.equal(cleared, 0);
  assert.deepEqual(JSON.parse(calls[0].body), {current_password: current, new_password: next});
  assert.equal(calls[0].headers.Authorization, 'Bearer synthetic-web-token');
  assert.equal(calls[0].url, '/auth/password');
  assert.equal(calls[0].method, 'POST');
  status = 500;
  await assert.rejects(vm.runInContext('changeWebPassword(current, next)', context));
  assert.equal(cleared, 0);
  status = 200;
  await vm.runInContext('changeWebPassword(current, next)', context);
  assert.equal(cleared, 1);
});
