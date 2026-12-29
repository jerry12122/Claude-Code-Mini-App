// 外觀才出現「還原預設／儲存」。一般設定維持各自的即時或表單儲存。
// 執行：node scripts/settings-appearance-actions.test.cjs
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

const modal = fs.readFileSync(path.join(__dirname, '../internal/static/js/ui/SettingsModal.js'), 'utf8');
const generalFile = fs.readFileSync(path.join(__dirname, '../internal/static/js/ui/GeneralSettings.js'), 'utf8');

function sliceBetween(source, startMark, endMark) {
  const start = source.indexOf(startMark);
  const end = source.indexOf(endMark, start + startMark.length);
  assert.ok(start >= 0 && end > start, `找不到區段 ${startMark}`);
  return source.slice(start, end);
}

assert.match(modal, /const showAppearanceActions = section === 'appearance'/);
assert.match(modal, /showAppearanceActions && \(\s*<button type="button" onClick=\{handleReset\}/);
assert.match(modal, /showAppearanceActions && \(\s*<button type="button" onClick=\{handleSave\}/);
assert.match(modal, /onClick=\{\(\) => dialogRef\.current\?\.close\(\)\}/);
assert.match(modal, /data-settings-section=\{s\.id\}/);
assert.match(modal, /onCancel=\{/);
assert.match(modal, /if \(mobile && mobileDetail\) \{ e\.preventDefault\(\); setMobileDetail\(false, true\); \}/);

const general = generalFile.slice(generalFile.indexOf('function GeneralSection'));
assert.doesNotMatch(general, /handleSave|還原預設/);
assert.match(general, /<GlobalInstructionSettings\s*\/>/);
assert.match(sliceBetween(generalFile, 'function GlobalInstructionSettings', 'function formatQuotaPercent'), /儲存全域指令/);
assert.match(general, /generalPatch\(\s*general,\s*\{\s*vscodeNoAdmin:\s*checked\s*\}/);

// 開啟「危險指令先自動審查」改在頁內確認卡按「開啟」才存，不再用瀏覽器 confirm。
assert.doesNotMatch(modal + generalFile, /window\.confirm/);
assert.match(general, /toggleAutoAllow\(true, true\)/);

// 左上角名稱與分頁標題：留空往前退（分頁 → 名稱 → MiniApp），只有空白也算留空。
const vm = require('node:vm');
const titlesFile = fs.readFileSync(path.join(__dirname, '../internal/static/js/hooks/appTitles.js'), 'utf8');
const stored = {};
const doc = {};
const { appTitles, setTabBadge, renderTabTitle, max } = vm.runInNewContext(
  `${titlesFile}\n({ appTitles, setTabBadge, renderTabTitle, max: APP_TITLE_MAX })`,
  { readStoredAppearance: () => stored, document: doc });
const titles = (a) => ({ ...appTitles(a) });
assert.deepEqual(titles(undefined), { name: 'MiniApp', tab: 'MiniApp' });
assert.deepEqual(titles({ appName: ' 家裡主機 ', tabTitle: '  ' }), { name: '家裡主機', tab: '家裡主機' });
assert.deepEqual(titles({ appName: '', tabTitle: '工作' }), { name: 'MiniApp', tab: '工作' });
// 改名稱不會洗掉未讀提示，未讀數變動也不會洗掉自訂標題。
setTabBadge('(3) ');
assert.equal(doc.title, '(3) MiniApp');
stored.tabTitle = '工作';
renderTabTitle();
assert.equal(doc.title, '(3) 工作');
setTabBadge('');
assert.equal(doc.title, '工作');
const goSettings = fs.readFileSync(path.join(__dirname, '../internal/db/settings.go'), 'utf8');
assert.equal(Number(goSettings.match(/maxTitleLen\s*=\s*(\d+)/)[1]), max, '前後端字數上限要一致');

console.log('settings appearance actions: ok');
