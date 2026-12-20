const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');
const { test } = require('node:test');

const targetFile = path.join(__dirname, '../internal/static/js/setup/setupForm.js');
const source = fs.readFileSync(targetFile, 'utf8');
const context = vm.createContext({ console, crypto: webcrypto, TextEncoder });
vm.runInContext(source, context);

const {
  setupPasswordError,
  generateSetupPassword,
  parseWhitelist,
  defaultSetupForm,
  validateSetupForm,
  buildSetupPayload,
  readSetupToken,
  stripSetupToken,
  shouldShowSetup,
} = context;

const alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789';
const hex64 = 'a'.repeat(64);

function validForm(overrides) {
  const form = defaultSetupForm(8080);
  form.password = 'longpassword';
  return Object.assign(form, overrides);
}

test('TestPasswordRules', () => {
  assert.notEqual(setupPasswordError(''), '');
  assert.notEqual(setupPasswordError('   \t'), '');
  assert.notEqual(setupPasswordError('change-me'), '');
  assert.notEqual(setupPasswordError('  change-me  '), '');
  assert.notEqual(setupPasswordError('一二三四五六七'), '');
  assert.equal(setupPasswordError('一二三四五六七八'), '');
  assert.equal(setupPasswordError('  longpassword  '), '');
});

test('Password byte limits and spaces preserve JSON bytes', () => {
  assert.equal(setupPasswordError(' 123456 '), '');
  assert.equal(setupPasswordError('x'.repeat(72)), '');
  assert.match(setupPasswordError('x'.repeat(73)), /72/);
  assert.equal(setupPasswordError('界'.repeat(24)), '');
  assert.match(setupPasswordError('界'.repeat(25)), /72/);
  const password = '  abcdefgh\'"\\#:$`!?中文  ';
  assert.equal(setupPasswordError(password), '');
  assert.equal(JSON.parse(JSON.stringify(buildSetupPayload(validForm({ password })))).password, password);
});

test('TestGeneratedPasswordValid', () => {
  const seen = new Set();
  for (let i = 0; i < 200; i++) {
    const pw = generateSetupPassword();
    assert.equal(setupPasswordError(pw), '');
    assert.equal(pw.length, 20);
    for (const ch of pw) {
      assert.ok(alphabet.includes(ch), ch);
    }
    seen.add(pw);
  }
  assert.ok(seen.size > 1);
});

test('TestPayloadMiniAppOff', () => {
  const form = validForm();
  form.miniapp.bot_token = '123:ABC';
  form.miniapp.whitelist_text = '7, 8';
  const payload = buildSetupPayload(form);
  const text = JSON.stringify(payload);
  assert.equal(payload.miniapp.enabled, false);
  assert.equal(Object.prototype.hasOwnProperty.call(payload.miniapp, 'bot_token'), false);
  assert.equal(Object.prototype.hasOwnProperty.call(payload.miniapp, 'whitelist_tg_ids'), false);
  assert.equal(text.includes('bot_token'), false);
  assert.equal(text.includes('whitelist_tg_ids'), false);
});

test('TestPayloadMiniAppOn', () => {
  const form = validForm();
  form.miniapp.enabled = true;
  form.miniapp.bot_token = '  123:ABC  ';
  form.miniapp.whitelist_text = '7, 8, 7';
  form.allow_lan = true;
  form.db_path = '  ./claude-miniapp.db  ';
  const payload = buildSetupPayload(form);
  assert.equal(payload.password, 'longpassword');
  assert.equal(payload.port, 8080);
  assert.equal(payload.db_path, './claude-miniapp.db');
  assert.equal(payload.allow_lan, true);
  assert.equal(payload.miniapp.enabled, true);
  assert.equal(payload.miniapp.bot_token, '123:ABC');
  assert.deepEqual(Array.from(payload.miniapp.whitelist_tg_ids), [7, 8]);
});

test('TestWhitelistParse', () => {
  const mixed = parseWhitelist('7, 8\n9\t7');
  assert.equal(mixed.error, '');
  assert.deepEqual(Array.from(mixed.ids), [7, 8, 9]);

  const empty = parseWhitelist('');
  assert.equal(empty.error, '');
  assert.deepEqual(Array.from(empty.ids), []);
  const blank = parseWhitelist('  \n, ');
  assert.equal(blank.error, '');
  assert.deepEqual(Array.from(blank.ids), []);

  for (const bad of ['01', '-3', '1.5', '9007199254740992', '0']) {
    const got = parseWhitelist('7, ' + bad);
    assert.notEqual(got.error, '', bad);
    assert.ok(got.error.includes(bad), got.error);
    assert.deepEqual(Array.from(got.ids), []);
  }
});

test('TestValidateSetupForm', () => {
  const off = validForm();
  off.miniapp.bot_token = '';
  off.miniapp.whitelist_text = '0';
  const offResult = validateSetupForm(off);
  assert.equal(offResult.ok, true);
  assert.equal(offResult.errors['miniapp.bot_token'], undefined);
  assert.equal(offResult.errors['miniapp.whitelist_tg_ids'], undefined);

  const on = validForm();
  on.miniapp.enabled = true;
  on.miniapp.bot_token = '   ';
  const onResult = validateSetupForm(on);
  assert.equal(onResult.ok, false);
  assert.ok(onResult.errors['miniapp.bot_token']);

  for (const port of [0, 65536, 1.5, '8080.0']) {
    const form = validForm({ port });
    const got = validateSetupForm(form);
    assert.equal(got.ok, false, String(port));
    assert.ok(got.errors.port, String(port));
  }

  const slash = validForm({ db_path: './data/' });
  const slashGot = validateSetupForm(slash);
  assert.equal(slashGot.ok, false);
  assert.ok(slashGot.errors.db_path);
  const back = validForm({ db_path: '.\\data\\' });
  assert.ok(validateSetupForm(back).errors.db_path);
});

test('TestReadSetupToken', () => {
  assert.equal(readSetupToken('?setup=' + hex64), hex64);
  assert.equal(readSetupToken('?x=1&setup=' + hex64), hex64);
  assert.equal(readSetupToken(''), '');
  assert.equal(readSetupToken('?setup=' + 'a'.repeat(63)), '');
  assert.equal(readSetupToken('?setup=' + 'A'.repeat(64)), '');
  assert.equal(readSetupToken('?setup=' + 'g'.repeat(64)), '');
  assert.equal(readSetupToken('?foo=1'), '');
});

test('TestStripSetupToken', () => {
  const token = '?setup=' + hex64;
  assert.equal(stripSetupToken('http://127.0.0.1:8080/' + token), 'http://127.0.0.1:8080/');
  assert.equal(
    stripSetupToken('http://127.0.0.1:8080/?x=1&setup=' + hex64 + '&y=2'),
    'http://127.0.0.1:8080/?x=1&y=2',
  );
  assert.equal(stripSetupToken('http://127.0.0.1:8080/?x=1'), 'http://127.0.0.1:8080/?x=1');
});

test('TestShouldShowSetup', () => {
  assert.equal(shouldShowSetup({ needs_setup: true }), true);
  assert.equal(shouldShowSetup({ needs_setup: false }), false);
  assert.equal(shouldShowSetup({ needs_setup: 'true' }), false);
  assert.equal(shouldShowSetup({}), false);
  assert.equal(shouldShowSetup(null), false);
  assert.equal(shouldShowSetup(undefined), false);
});

function callSetup(name, args, fallback) {
  const fn = context[name];
  if (typeof fn !== 'function') return fallback;
  return fn(...args);
}

test('TestSetupBootPending', () => {
  assert.equal(callSetup('setupBootView', [{ pending: true, status: { needs_setup: true } }], 'missing'), 'pending');
});

test('TestSetupBootWizard', () => {
  assert.equal(callSetup('setupBootView', [{ pending: false, status: { needs_setup: true, port: 8080 } }], 'missing'), 'wizard');
});

test('TestSetupBootNormal', () => {
  assert.equal(callSetup('setupBootView', [{ pending: false, status: { needs_setup: false } }], 'missing'), 'app');
  assert.equal(callSetup('setupBootView', [{ pending: false, status: { needs_setup: 'true' } }], 'missing'), 'error');
});

test('TestSetupBootError', () => {
  const view = callSetup('setupBootView', [{ pending: false, error: new Error('network') }], 'missing');
  assert.equal(view, 'error');
  assert.notEqual(view, 'wizard');
});

test('TestSetupTokenMissingHint', () => {
  const hint = callSetup('setupTokenHint', [''], '');
  assert.ok(hint.includes('這台電腦'));
  assert.ok(hint.includes('憑證'));
  assert.equal(callSetup('setupTokenHint', [hex64], 'nope'), '');
});

test('TestSetupCliMissingDoesNotBlock', () => {
  const tools = [
    { agent_type: 'claude', label: 'Claude', found: false, install_url: 'https://example.test/claude', note: '' },
  ];
  const hint = callSetup('setupCliAdvisory', [tools], null);
  assert.equal(hint && hint.blockSave, false);
  assert.equal(hint && hint.recommend, true);
  assert.ok(hint && hint.message);
});

test('TestSetupMiniAppOffCanSave', () => {
  const form = validForm();
  form.miniapp.bot_token = '';
  form.miniapp.whitelist_text = '';
  assert.equal(callSetup('setupCanSave', [form], false), true);
});

test('TestSetupGeneratePasswordAction', () => {
  const next = callSetup('setupApplyGeneratedPassword', [validForm({ password: '' })], null);
  assert.ok(next);
  assert.equal(setupPasswordError(next.password), '');
  assert.notEqual(next.password, '');
});

test('TestSetupSaveSwitched', () => {
  const out = callSetup('setupSaveOutcome', [200, { ok: true, applied: 'switched', url: 'http://127.0.0.1:8080/' }], null);
  assert.equal(out && out.kind, 'switched');
  assert.equal(out && out.url, 'http://127.0.0.1:8080/');
});

test('TestSetupSaveRestart', () => {
  const out = callSetup('setupSaveOutcome', [200, { ok: true, applied: 'restart_required', url: 'http://127.0.0.1:9090/' }], null);
  assert.equal(out && out.kind, 'restart');
  assert.equal(out && out.url, 'http://127.0.0.1:9090/');
  assert.equal(out && out.resend, false, '設定已儲存，重啟前不可再次送出');
});

test('TestSetupSaveStartFailed', () => {
  const out = callSetup('setupSaveOutcome', [500, { code: 'start_failed', error: 'DB 初始化失敗' }], null);
  assert.equal(out && out.kind, 'start_failed');
  assert.equal(out && out.resend, false);
  assert.ok(out && out.error.includes('DB'));
});

test('TestSetupNoAuthAbsent', () => {
  const wizard = fs.readFileSync(path.join(__dirname, '../internal/static/js/setup/SetupWizard.js'), 'utf8');
  assert.equal(wizard.includes('no_auth'), false);
  assert.equal(callSetup('setupWizardSteps', [], []).join(','), 'welcome,account,miniapp,mcp,review');
});

test('TestSetupExistingConfigStopsResend', () => {
  const out = callSetup('setupSaveOutcome', [409, { code: 'already_configured' }], null);
  assert.equal(out && out.resend, false);
});

test('TestIndexLoadsWizardBeforeApp', () => {
  const html = fs.readFileSync(path.join(__dirname, '../internal/static/index.html'), 'utf8');
  const formAt = html.indexOf('./js/setup/setupForm.js');
  const wizardAt = html.indexOf('./js/setup/SetupWizard.js');
  const appAt = html.lastIndexOf('./js/app.js');
  assert.ok(formAt >= 0 && wizardAt > formAt && appAt > wizardAt, 'setupForm、SetupWizard 要在 app.js 之前');
});

test('TestAppBootWaitsForStatus', () => {
  const src = fs.readFileSync(path.join(__dirname, '../internal/static/js/app.js'), 'utf8');
  const tail = src.slice(src.lastIndexOf('ReactDOM.createRoot'));
  assert.ok(tail.includes('SetupGate'), '狀態查完前不該直接掛上正常 App');
  assert.equal(/render\(\s*isGuestMode\s*\?/.test(tail), false);
});

test('TestSetupConfigDirsPayload', () => {
  const form = validForm();
  const plain = buildSetupPayload(form);
  assert.equal(Object.prototype.hasOwnProperty.call(plain, 'agent_config_dirs'), false, '沒填設定資料夾時不送，沿用自動偵測');
  form.agent_config_dirs = { claude: '  D:\\claude  ', codex: '   ' };
  const payload = buildSetupPayload(form);
  assert.deepEqual(JSON.parse(JSON.stringify(payload.agent_config_dirs)), { claude: 'D:\\claude' });
});

test('TestSetupConfigDirValidation', () => {
  const form = validForm();
  for (const ok of ['', '~/.claude', '~', '/home/me/.claude', 'C:\\Users\\me\\.claude', 'D:/claude', '\\\\nas\\share\\claude']) {
    form.agent_config_dirs = { claude: ok, codex: '' };
    assert.equal(validateSetupForm(form).ok, true, ok);
    assert.equal(callSetup('setupWelcomeReady', [form], false), true, ok);
  }
  form.agent_config_dirs = { claude: 'relative/claude', codex: '' };
  const res = validateSetupForm(form);
  assert.equal(res.ok, false);
  assert.ok(res.errors['agent_config_dirs.claude']);
  assert.equal(callSetup('setupWelcomeReady', [form], true), false, '格式不對時歡迎頁不能往下');
});

test('TestSetupMcpDefaultsOff', () => {
  const payload = JSON.parse(JSON.stringify(buildSetupPayload(validForm())));
  assert.deepEqual(payload.mcp, { install: false, agents: [] });
  assert.equal(validateSetupForm(validForm()).ok, true);
});

const mcpTargets = [
  { agent: 'claude', label: 'Claude Code', path: '/h/.claude.json' },
  { agent: 'codex', label: 'Codex', path: '/h/.codex/config.toml' },
  { agent: 'cursor', label: 'Cursor', path: '/h/.cursor/mcp.json', error: '設定檔無法解析' },
  { agent: 'kiroacp', label: 'Kiro', path: '/h/.kiro/settings/mcp.json' },
];
const mcpTools = [
  { agent_type: 'claude', found: true },
  { agent_type: 'codex', found: false },
  { agent_type: 'cursor', found: true },
  { agent_type: 'kiroacp', found: true },
];

test('TestSetupMcpInstallPreselectsFoundAgents', () => {
  const on = callSetup('setupMcpSetInstall', [validForm(), true, mcpTargets, mcpTools], null);
  // 有 CLI 而且設定檔讀得懂的才預選；Cursor 的設定檔壞了不選。
  assert.deepEqual(Array.from(on.mcp.agents), ['claude', 'kiroacp']);
  assert.equal(on.mcp.install, true);
  const payload = JSON.parse(JSON.stringify(buildSetupPayload(on)));
  assert.deepEqual(payload.mcp, { install: true, agents: ['claude', 'kiroacp'] });
  // 關掉再打開，保留原本的選擇。
  const withCodex = callSetup('setupMcpToggleAgent', [on, 'codex', true, mcpTargets], null);
  assert.deepEqual(Array.from(withCodex.mcp.agents), ['claude', 'codex', 'kiroacp']);
  const off = callSetup('setupMcpSetInstall', [withCodex, false, mcpTargets, mcpTools], null);
  assert.deepEqual(JSON.parse(JSON.stringify(buildSetupPayload(off))).mcp, { install: false, agents: [] });
  const back = callSetup('setupMcpSetInstall', [off, true, mcpTargets, mcpTools], null);
  assert.deepEqual(Array.from(back.mcp.agents), ['claude', 'codex', 'kiroacp']);
});

test('TestSetupMcpRequiresAgent', () => {
  const on = callSetup('setupMcpSetInstall', [validForm(), true, mcpTargets, []], null);
  assert.deepEqual(Array.from(on.mcp.agents), []);
  const result = validateSetupForm(on);
  assert.equal(result.ok, false);
  assert.ok(result.errors['mcp.agents']);
  const picked = callSetup('setupMcpToggleAgent', [on, 'codex', true, mcpTargets], null);
  assert.equal(validateSetupForm(picked).ok, true);
  const unpicked = callSetup('setupMcpToggleAgent', [picked, 'codex', false, mcpTargets], null);
  assert.equal(validateSetupForm(unpicked).ok, false);
});

test('TestSetupMcpLabelsAndOutcome', () => {
  assert.equal(callSetup('setupMcpLabels', [['codex', 'claude'], mcpTargets], []).join('、'), 'Codex、Claude Code');
  const out = callSetup('setupSaveOutcome', [200, { ok: true, applied: 'switched', url: '/', mcp: [{ agent: 'codex', label: 'Codex', ok: true, path: '/p' }] }], null);
  assert.equal(out.kind, 'switched');
  assert.equal(out.resend, false);
  assert.equal(out.mcp.length, 1);
  assert.ok(callSetup('setupMcpOutcomeText', [out.mcp[0]], '').includes('已安裝'));
  assert.ok(callSetup('setupMcpOutcomeText', [{ label: 'Kiro', ok: false, error: '壞了' }], '').includes('壞了'));
  const plain = callSetup('setupSaveOutcome', [200, { ok: true, applied: 'switched', url: '/' }], null);
  assert.equal(plain.mcp.length, 0);
});

test('TestSetupMcpTargetFollowsPickedConfigDir', () => {
  const form = validForm();
  const row = { agent: 'claude', label: 'Claude Code', path: '/h/.claude.json', installed: true, error: '壞了' };
  const plain = callSetup('setupMcpTargetView', [row, form], null);
  assert.equal(plain.path, '/h/.claude.json');
  assert.equal(plain.error, '壞了');
  form.agent_config_dirs = { claude: 'D:\\claude\\', codex: '' };
  const picked = callSetup('setupMcpTargetView', [row, form], null);
  assert.equal(picked.path, 'D:\\claude\\.claude.json');
  assert.equal(picked.picked, true);
  assert.equal(picked.installed, false);
  assert.equal(picked.error, '');
  form.agent_config_dirs = { claude: '', codex: '/srv/codex' };
  assert.equal(callSetup('setupMcpTargetView', [{ agent: 'codex', path: '/h/.codex/config.toml' }, form], null).path, '/srv/codex/config.toml');
  assert.equal(callSetup('setupMcpTargetView', [{ agent: 'cursor', path: '/h/.cursor/mcp.json' }, form], null).path, '/h/.cursor/mcp.json');
});
