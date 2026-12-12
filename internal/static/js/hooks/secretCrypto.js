// 臨時密文傳輸的前端加密：NaCl box（X25519 + XSalsa20-Poly1305，由 vendor/nacl-fast.min.js 提供）。
// 刻意不用 crypto.subtle：它只存在於安全環境，純 HTTP 就無法加密。
// 模式只決定卡片顯示的警告；兩種模式的加密流程相同，伺服器不需要分辨。

/** 'full'：HTTPS 或 localhost；'degraded'：純 HTTP，只擋被動偷看、不擋主動竄改（公鑰與頁面 JS 都未經驗證）。 */
function secretMode() {
  return window.isSecureContext ? 'full' : 'degraded';
}

function secretB64Encode(bytes) {
  let s = '';
  for (let i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
  return btoa(s);
}

function secretB64Decode(str) {
  const bin = atob(str);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/**
 * 用伺服器為這個提示產生的一次性公鑰加密 plaintext，回傳 secret_submit 要帶的三個欄位（皆為 base64）。
 * fixed 只給測試：指定客戶端金鑰對與 nonce，讓結果可重現。
 */
function encryptSecret(serverPublicKeyB64, plaintext, fixed) {
  const serverPub = secretB64Decode(serverPublicKeyB64);
  if (serverPub.length !== nacl.box.publicKeyLength) throw new Error('伺服器公鑰格式錯誤');
  const pair = (fixed && fixed.keyPair) || nacl.box.keyPair();
  const nonce = (fixed && fixed.nonce) || nacl.randomBytes(nacl.box.nonceLength);
  const msg = new TextEncoder().encode(plaintext);
  const ct = nacl.box(msg, nonce, serverPub, pair.secretKey);
  msg.fill(0);
  if (!fixed) pair.secretKey.fill(0);
  return {
    client_public_key: secretB64Encode(pair.publicKey),
    nonce: secretB64Encode(nonce),
    ciphertext: secretB64Encode(ct),
  };
}
