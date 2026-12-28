// Telegram 授權按鈕的設定。執行：node scripts/telegram-permission-buttons.test.cjs
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const root = path.join(__dirname, '..');
const core = fs.readFileSync(path.join(root, 'internal/static/js/core/core.js'), 'utf8');
const ui = fs.readFileSync(path.join(root, 'internal/static/js/ui/GeneralSettings.js'), 'utf8');
const between = (s, a, b) => {
  const i = s.indexOf(a), j = s.indexOf(b, i + a.length);
  assert.ok(i >= 0 && j > i, `找不到區段 ${a}`);
  return s.slice(i, j);
};

const bodies = [];
const ctx = vm.createContext({ apiFetch: async (_url, opts) => { bodies.push(JSON.parse(opts.body)); return { ok: true, json: async () => JSON.parse(opts.body) }; } });
vm.runInContext(between(core, 'const GENERAL_DEFAULTS', 'async function hydrateAppearanceFromServer')
  + between(ui, 'function telegramButtonsStatusText', 'function TelegramButtonsSetting')
  + '\nthis.defaults = GENERAL_DEFAULTS;', ctx);

(async () => {
  assert.equal(ctx.defaults.telegramPermissionButtons, false, '預設關閉');
  await ctx.putGeneralSettings({ ...ctx.defaults, telegramPermissionButtons: true });
  await ctx.putGeneralSettings({ ...ctx.defaults });
  assert.deepEqual(bodies.map((b) => b.telegramPermissionButtons), [true, false], '每次儲存都要帶這個欄位，改別的設定才不會把它清掉');

  const text = ctx.telegramButtonsStatusText;
  assert.match(text(null), /讀取/);
  assert.match(text({ state: 'off' }), /連線/);
  assert.match(text({ state: 'conflict' }), /webhook/);
  assert.match(text({ state: 'error' }), /重試/);
  assert.match(text({ state: 'ok', app_lock: true }), /只能拒絕/);
  assert.match(text({ state: 'ok', app_lock: false }), /可以在 Telegram 回答/);

  const comp = between(ui, 'function TelegramButtonsSetting', '/** 「一般」設定頁');
  assert.match(comp, /setConfirming\(true\)/, '開啟前要先確認');
  assert.match(comp, /unavailable && !enabled/, '沒有 bot token 時不能開啟，但已開啟的可以關掉');
  assert.match(between(ui, 'const TELEGRAM_BUTTONS_WARNING', '\n\n'), /經過 Telegram 的伺服器.*App 鎖定/, '確認說明要提到內容會經過 Telegram 與 App 鎖定');
  console.log('telegram-permission-buttons: ok');
})().catch((err) => { console.error(err); process.exit(1); });
