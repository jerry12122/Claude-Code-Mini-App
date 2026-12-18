const test = require('node:test');
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// 只測純函式：hook 本身需要 React，這裡給空殼即可載入檔案。
const source = fs.readFileSync(path.join(__dirname, '../internal/static/js/hooks/useAppLock.js'), 'utf8');
const context = vm.createContext({ window: {}, console });
vm.runInContext(source, context);
const { appLockShouldLockAfterHide, appLockIdleExpired } = context;

test('切到背景回來：寬限期內不鎖', () => {
  assert.strictEqual(appLockShouldLockAfterHide('all', false, 10 * 1000), false);
  assert.strictEqual(appLockShouldLockAfterHide('all', false, 0), false);
});

test('切到背景回來：依設定決定', () => {
  const away = 60 * 1000;
  assert.strictEqual(appLockShouldLockAfterHide('telegram', true, away), true);
  assert.strictEqual(appLockShouldLockAfterHide('telegram', false, away), false);
  assert.strictEqual(appLockShouldLockAfterHide('all', false, away), true);
  assert.strictEqual(appLockShouldLockAfterHide('never', true, away), false);
});

test('閒置計時', () => {
  const now = 10 * 60 * 1000;
  assert.strictEqual(appLockIdleExpired(now - 4 * 60 * 1000, 5, now), false);
  assert.strictEqual(appLockIdleExpired(now - 6 * 60 * 1000, 5, now), true);
  assert.strictEqual(appLockIdleExpired(0, 0, now), false);
});
