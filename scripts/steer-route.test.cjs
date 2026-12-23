const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const src = fs.readFileSync(path.join(__dirname, '..', 'internal', 'static', 'js', 'hooks', 'steerRoute.js'), 'utf8');
const ctx = {};
vm.createContext(ctx);
vm.runInContext(src, ctx);

test('支援插話的回合預設插話，改選排隊或等授權時不插話', () => {
  assert.equal(ctx.shouldSteerSend({ steerSupported: true, state: 'STREAMING', preferQueue: false }), true);
  assert.equal(ctx.shouldSteerSend({ steerSupported: true, state: 'THINKING', preferQueue: true }), false);
  assert.equal(ctx.shouldSteerSend({ steerSupported: true, state: 'AWAITING_CONFIRM', preferQueue: false }), false);
  assert.equal(ctx.shouldSteerSend({ steerSupported: false, state: 'STREAMING', preferQueue: false }), false);
});

test('輸入框說明區分可插話與不能插話', () => {
  assert.match(ctx.steerComposerHint({ steerSupported: true, state: 'STREAMING', preferQueue: false, canQueue: true }), /插話/);
  assert.match(ctx.steerComposerHint({ steerSupported: false, state: 'STREAMING', preferQueue: false, canQueue: true }), /不能插話/);
  assert.equal(ctx.steerComposerHint({ steerSupported: true, state: 'IDLE', preferQueue: false, canQueue: false }), '');
  assert.equal(ctx.steerSendLabel({ canQueue: true, steerSupported: true, state: 'STREAMING', preferQueue: false }), '插話');
  assert.equal(ctx.steerSendLabel({ canQueue: true, steerSupported: false, state: 'STREAMING', preferQueue: false }), '排入佇列');
});
