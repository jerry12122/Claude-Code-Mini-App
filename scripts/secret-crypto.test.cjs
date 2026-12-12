// 臨時密文傳輸的前端加密輔助測試：模式判斷、加密往返，以及給 Go 測試用的固定金鑰 fixture。
// 執行：node scripts/secret-crypto.test.cjs            （比對 fixture）
//       node scripts/secret-crypto.test.cjs --write    （重新產生 internal/ws/testdata/secret_fixture.json）
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const ROOT = path.join(__dirname, '..');
const nacl = require(path.join(ROOT, 'internal/static/js/vendor/nacl-fast.min.js'));
const src = fs.readFileSync(path.join(ROOT, 'internal/static/js/hooks/secretCrypto.js'), 'utf8');
const FIXTURE = path.join(ROOT, 'internal/ws/testdata/secret_fixture.json');

function load(isSecureContext) {
  const ctx = vm.createContext({ nacl, window: { isSecureContext }, btoa, atob, TextEncoder, Uint8Array });
  vm.runInContext(src, ctx);
  return ctx;
}

const b64 = (u8) => Buffer.from(u8).toString('base64');
const fromB64 = (s) => new Uint8Array(Buffer.from(s, 'base64'));

// 模式判斷：只看 isSecureContext，不碰 crypto.subtle。
assert.equal(load(true).secretMode(), 'full');
assert.equal(load(false).secretMode(), 'degraded');
assert.ok(!/crypto\.subtle/.test(src.replace(/\/\/.*$/gm, '')), '加密輔助不得使用 crypto.subtle');

// 往返：伺服器私鑰解得回明文；密文不含明文；每次加密的金鑰與 nonce 都不同。
const ctx = load(false); // 降級模式也必須能加密
const server = nacl.box.keyPair();
const plain = 'hunter2-中文密碼';
const a = ctx.encryptSecret(b64(server.publicKey), plain);
const b = ctx.encryptSecret(b64(server.publicKey), plain);
const opened = nacl.box.open(fromB64(a.ciphertext), fromB64(a.nonce), fromB64(a.client_public_key), server.secretKey);
assert.ok(opened, '應能用伺服器私鑰解密');
assert.equal(Buffer.from(opened).toString('utf8'), plain);
assert.deepEqual(Object.keys(a).sort(), ['ciphertext', 'client_public_key', 'nonce']);
assert.ok(!JSON.stringify(a).includes('hunter2'), '送出的欄位不得含明文');
assert.ok(!Buffer.from(a.ciphertext, 'base64').includes(Buffer.from('hunter2')), '密文位元組不得含明文');
assert.notEqual(a.nonce, b.nonce);
assert.notEqual(a.client_public_key, b.client_public_key);

// 竄改一個位元組就解不開；錯誤的伺服器公鑰長度要丟錯。
const tampered = fromB64(a.ciphertext);
tampered[tampered.length - 1] ^= 1;
assert.equal(nacl.box.open(tampered, fromB64(a.nonce), fromB64(a.client_public_key), server.secretKey), null);
assert.throws(() => ctx.encryptSecret(b64(new Uint8Array(8)), 'x'), /公鑰/);

// 固定金鑰 fixture：Go 測試（go test ./internal/ws/ -run SecretFixture）用同一份檔案驗證跨語言互通。
const seq = (start, n) => Uint8Array.from({ length: n }, (_, i) => start + i);
const fixedServer = nacl.box.keyPair.fromSecretKey(seq(1, 32));
const fixedClient = nacl.box.keyPair.fromSecretKey(seq(101, 32));
const fixedNonce = seq(201, 24);
const plaintext = 'fixture-secret-中文';
const enc = ctx.encryptSecret(b64(fixedServer.publicKey), plaintext, { keyPair: fixedClient, nonce: fixedNonce });
const fixture = {
  _note: '僅供測試：固定金鑰，千萬不要用於真實密文。由 scripts/secret-crypto.test.cjs --write 產生。',
  server_public_key: b64(fixedServer.publicKey),
  server_secret_key: b64(fixedServer.secretKey),
  plaintext,
  ...enc,
};
const text = JSON.stringify(fixture, null, 2) + '\n';
if (process.argv.includes('--write')) fs.writeFileSync(FIXTURE, text);
else assert.equal(fs.readFileSync(FIXTURE, 'utf8').replace(/\r\n/g, '\n'), text, 'fixture 已過期，請執行 --write');

console.log('secret-crypto: ok');
