const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/ui/desktopAutostart.js'), 'utf8');
const context = vm.createContext({});
vm.runInContext(source, context);

const {
  desktopAutostartHidden,
  desktopAutostartLoadErrorText,
  desktopAutostartView,
  desktopAutostartNextEnabled,
} = context;

assert.equal(desktopAutostartHidden(404), true);
assert.equal(desktopAutostartHidden(200), false);
assert.equal(desktopAutostartHidden(500), false);
assert.equal(desktopAutostartLoadErrorText(), '無法讀取開機自動啟動設定');

const off = desktopAutostartView({ state: 'off', enabled: false });
assert.equal(off.enabled, false);
assert.equal(off.hint, '登入 Windows 後在背景啟動，縮在系統匣。');

const on = desktopAutostartView({ state: 'on', enabled: true });
assert.equal(on.enabled, true);
assert.equal(on.hint, '登入 Windows 後在背景啟動，縮在系統匣。');

const stale = desktopAutostartView({ state: 'stale', enabled: true });
assert.equal(stale.enabled, true);
assert.equal(stale.hint, '開機項目指向的程式已移動或不是這一份。再按一次開關會改成目前這一份。');
assert.equal(desktopAutostartNextEnabled(stale, false), true);

const disabled = desktopAutostartView({ state: 'disabled_by_windows', enabled: false });
assert.equal(disabled.enabled, false);
assert.equal(disabled.hint, '已在 Windows 啟動應用程式中停用');
assert.equal(desktopAutostartNextEnabled(disabled, true), true);

const row = fs.readFileSync(path.join(__dirname, '../internal/static/js/ui/DesktopAutostartRow.js'), 'utf8');
assert.match(row, /desktopAutostartHidden/);
assert.match(row, /desktopAutostartLoadErrorText/);
assert.match(row, /\/desktop-autostart/);
