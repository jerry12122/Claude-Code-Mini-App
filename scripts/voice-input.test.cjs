// 語音輸入：錄音流程、草稿插入、顯示條件，以及外掛頁與設定頁的真瀏覽器操作。
// 執行：node --test scripts/voice-input.test.cjs（後半需要 go 轉 JSX、需要 Edge/Chrome）
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const path = require('node:path');
const vm = require('node:vm');
const { execFileSync } = require('node:child_process');
const { runPage } = require('./lib/headless-browser.cjs');

const repo = path.resolve(__dirname, '..');
const js = path.join(repo, 'internal/static/js');
const read = (file) => fs.readFileSync(path.join(js, file), 'utf8');

// ── 錄音器：假的麥克風、錄音器與伺服器 ─────────────────────────────
function harness({ mic, respond } = {}) {
  const calls = [], tracks = [], timers = [], listeners = {}, toasts = [], events = [];
  let recorder = null;
  const document = {
    hidden: false,
    addEventListener: (type, fn) => { listeners[type] = fn; },
    removeEventListener: (type, fn) => { if (listeners[type] === fn) delete listeners[type]; },
  };
  class MediaRecorder {
    constructor(stream) { this.stream = stream; this.state = 'inactive'; this.mimeType = 'audio/webm;codecs=opus'; recorder = this; }
    start() { this.state = 'recording'; }
    stop() {
      if (this.state === 'inactive') return;
      this.state = 'inactive';
      queueMicrotask(() => { this.ondataavailable?.({ data: new Blob(['聲音']) }); this.onstop?.(); });
    }
  }
  const store = new Map();
  const context = vm.createContext({
    console, AbortController, Blob, Map, Set, Promise, Date, JSON, queueMicrotask, document, MediaRecorder,
    React: {}, isGuestMode: false,
    CustomEvent: class { constructor(type, init) { this.type = type; this.detail = init?.detail; } },
    window: { isSecureContext: true, MediaRecorder, dispatchEvent: (e) => events.push(e), addEventListener() {}, removeEventListener() {} },
    navigator: { mediaDevices: { getUserMedia: async () => {
      if (mic) await mic();
      const track = { stopped: false, stop() { this.stopped = true; } };
      tracks.push(track);
      return { getTracks: () => [track] };
    } } },
    localStorage: { getItem: (k) => (store.has(k) ? store.get(k) : null), setItem: (k, v) => store.set(k, String(v)), removeItem: (k) => store.delete(k) },
    setTimeout: (fn, ms) => { timers.push({ fn, ms }); return timers.length; },
    clearTimeout: (id) => { if (timers[id - 1]) timers[id - 1].fn = null; },
    showToast: (message) => toasts.push(message),
    apiFetch: async (url, opts = {}) => {
      calls.push({ url, method: opts.method || 'GET', headers: opts.headers, body: opts.body });
      const reply = respond ? await respond(url, opts, calls) : null;
      const { status = 200, body = { text: '先不要 commit', ms: 5 } } = reply || {};
      return { ok: status < 400, status, json: async () => body };
    },
  });
  vm.runInContext(['hooks/composerDrafts.js', 'hooks/voiceSettings.js', 'hooks/useVoiceInput.js'].map(read).join('\n'), context);
  const settle = async () => { for (let i = 0; i < 30; i++) await Promise.resolve(); await new Promise(setImmediate); };
  return { context, calls, tracks, timers, listeners, toasts, events, document, store, settle, get recorder() { return recorder; },
    sent: () => calls.filter((c) => c.url === '/voice/transcriptions'), prepares: () => calls.filter((c) => c.url === '/voice/prepare').map((c) => c.method) };
}

test('錄音、結束、辨識：麥克風關閉，文字交出一次', async () => {
  const h = harness(), got = [];
  const rec = h.context.createVoiceRecorder((text) => got.push(text));
  const phases = [];
  rec.subscribe(() => phases.push(rec.getState().phase));
  rec.start(); await h.settle();
  assert.equal(rec.getState().phase, 'recording');
  assert.equal(h.tracks[0].stopped, false);
  rec.stop();
  assert.equal(h.tracks[0].stopped, true, '結束的當下就關麥克風');
  assert.equal(rec.getState().phase, 'working');
  rec.stop();
  await h.settle();
  assert.deepEqual(got, ['先不要 commit']);
  assert.equal(h.sent().length, 1);
  assert.equal(h.sent()[0].headers['Content-Type'], 'audio/webm;codecs=opus');
  assert.deepEqual(h.prepares(), ['POST']);
  assert.deepEqual([...new Set(phases)], ['asking', 'recording', 'working', 'idle']);
});

test('取消：不送錄音，放棄預備好的程序', async () => {
  const h = harness();
  const rec = h.context.createVoiceRecorder(() => assert.fail('不該有文字'));
  rec.start(); await h.settle();
  rec.cancel(); await h.settle();
  assert.equal(h.tracks[0].stopped, true);
  assert.equal(h.sent().length, 0);
  assert.deepEqual(h.prepares(), ['POST', 'DELETE']);
  assert.equal(rec.getState().phase, 'idle');
});

test('等待權限時取消：之後拿到的麥克風也要關掉', async () => {
  let allow; const h = harness({ mic: () => new Promise((r) => { allow = r; }) });
  const rec = h.context.createVoiceRecorder(() => {});
  rec.start(); await h.settle();
  assert.equal(rec.getState().phase, 'asking');
  rec.cancel(); allow(); await h.settle();
  assert.equal(h.tracks[0].stopped, true);
  assert.equal(rec.getState().phase, 'idle');
  assert.equal(h.recorder, null);
});

test('權限被拒：說明原因並回到閒置', async () => {
  const h = harness({ mic: () => { throw Object.assign(new Error('x'), { name: 'NotAllowedError' }); } });
  const rec = h.context.createVoiceRecorder(() => {});
  rec.start(); await h.settle();
  assert.equal(rec.getState().phase, 'idle');
  assert.match(rec.getState().message, /麥克風權限/);
  assert.deepEqual(h.prepares(), ['POST', 'DELETE']);
});

test('預備失敗不影響錄音', async () => {
  const got = [];
  const h = harness({ respond: (url) => { if (url === '/voice/prepare') throw new TypeError('Failed to fetch'); } });
  const rec = h.context.createVoiceRecorder((text) => got.push(text));
  rec.start(); await h.settle(); rec.stop(); await h.settle();
  assert.deepEqual(got, ['先不要 commit']);
});

test('三分鐘自動結束並辨識', async () => {
  let release; const got = [];
  const h = harness({ respond: (url) => (url === '/voice/transcriptions' ? new Promise((r) => { release = r; }) : null) });
  const rec = h.context.createVoiceRecorder((text) => got.push(text));
  rec.start(); await h.settle();
  const limit = h.timers.find((t) => t.fn && t.ms === 180000);
  limit.fn(); await h.settle();
  assert.equal(rec.getState().phase, 'working');
  assert.match(rec.getState().message, /三分鐘/);
  assert.equal(h.tracks[0].stopped, true);
  release(null); await h.settle();
  assert.equal(got.length, 1);
});

test('切到背景：結束並辨識已錄到的部分', async () => {
  const h = harness(), got = [];
  const rec = h.context.createVoiceRecorder((text) => got.push(text));
  rec.start(); await h.settle();
  h.document.hidden = true; h.listeners.visibilitychange(); await h.settle();
  assert.equal(h.tracks[0].stopped, true);
  assert.equal(got.length, 1);
  assert.equal(h.listeners.visibilitychange, undefined, '監聽要拿掉');
});

test('失敗後重試送出同一份錄音', async () => {
  const got = [];
  const h = harness({ respond: (url, _o, calls) => (url === '/voice/transcriptions' && calls.filter((c) => c.url === url).length === 1
    ? { status: 503, body: { error: '辨識服務忙線，請重試', code: 'voice_busy' } } : null) });
  const rec = h.context.createVoiceRecorder((text) => got.push(text));
  rec.start(); await h.settle(); rec.stop(); await h.settle();
  assert.equal(rec.getState().phase, 'failed');
  assert.equal(rec.getState().message, '辨識服務忙線，請重試');
  assert.equal(rec.getState().settings, false);
  rec.retry(); await h.settle();
  assert.equal(h.sent().length, 2);
  assert.equal(h.sent()[0].body, h.sent()[1].body);
  assert.deepEqual(got, ['先不要 commit']);
});

test('捨棄後釋放錄音，重試不會再送', async () => {
  const h = harness({ respond: (url) => (url === '/voice/transcriptions' ? { status: 504, body: { error: '等太久', code: 'voice_timeout' } } : null) });
  const rec = h.context.createVoiceRecorder(() => {});
  rec.start(); await h.settle(); rec.stop(); await h.settle();
  rec.cancel(); await h.settle();
  assert.equal(rec.getState().phase, 'idle');
  rec.retry(); await h.settle();
  assert.equal(h.sent().length, 1);
});

test('key 無效、Antigravity 未登入、模型下架、尚未設定：指到語音設定', async () => {
  for (const [status, code] of [[502, 'voice_key_rejected'], [502, 'voice_login_required'], [502, 'voice_model_unavailable'], [409, 'voice_not_configured']]) {
    const h = harness({ respond: (url) => (url === '/voice/transcriptions' ? { status, body: { error: '原因', code } } : null) });
    const rec = h.context.createVoiceRecorder(() => {});
    rec.start(); await h.settle(); rec.stop(); await h.settle();
    assert.equal(rec.getState().phase, 'failed');
    assert.equal(rec.getState().settings, true, code);
  }
});

test('斷線時不顯示瀏覽器的英文錯誤', async () => {
  const h = harness({ respond: (url) => { if (url === '/voice/transcriptions') throw new TypeError('Failed to fetch'); } });
  const rec = h.context.createVoiceRecorder(() => {});
  rec.start(); await h.settle(); rec.stop(); await h.settle();
  assert.equal(rec.getState().phase, 'failed');
  assert.doesNotMatch(rec.getState().message, /fetch/);
});

test('空文字：說明沒聽到內容，不交出文字', async () => {
  const h = harness({ respond: (url) => (url === '/voice/transcriptions' ? { body: { text: '', ms: 3 } } : null) });
  const rec = h.context.createVoiceRecorder(() => assert.fail('不該有文字'));
  rec.start(); await h.settle(); rec.stop(); await h.settle();
  assert.equal(rec.getState().phase, 'idle');
  assert.match(rec.getState().message, /沒聽到內容/);
});

test('插在游標處、取代選取', () => {
  const { insertTranscript } = harness().context;
  assert.deepEqual({ ...insertTranscript('請用中文', 4, 4, '先不要 commit') }, { text: '請用中文先不要 commit', cursor: 14 });
  assert.deepEqual({ ...insertTranscript('改掉這段文字', 2, 4, '那') }, { text: '改掉那文字', cursor: 3 });
  assert.deepEqual({ ...insertTranscript('', 0, 0, '好') }, { text: '好', cursor: 1 });
});

test('辨識中換會話：接在原會話的草稿後面，別的會話不變', async () => {
  const h = harness();
  h.store.set('cc_draft_input:a', '請用中文'); h.store.set('cc_draft_input:b', '別動');
  const rec = h.context.voiceRecorderFor('a');
  assert.equal(h.context.voiceRecorderFor('a'), rec);
  rec.start(); await h.settle(); rec.stop();
  rec.leave(); await h.settle();
  assert.equal(h.store.get('cc_draft_input:a'), '請用中文先不要 commit');
  assert.equal(h.store.get('cc_draft_input:b'), '別動');
  assert.equal(h.toasts.length, 1);
});

test('錄音中換會話：取消並關閉麥克風', async () => {
  const h = harness();
  const rec = h.context.voiceRecorderFor('a');
  rec.start(); await h.settle(); rec.leave(); await h.settle();
  assert.equal(h.tracks[0].stopped, true);
  assert.equal(h.sent().length, 0);
});

test('麥克風按鈕只在條件齊全時出現', () => {
  const { voiceButtonVisible } = harness().context;
  const all = { settings: { enabled: true, ready: true }, guest: false, inputMode: 'agent', recordable: true };
  assert.equal(voiceButtonVisible(all), true);
  for (const off of [{ settings: null }, { settings: { enabled: false, ready: true } }, { settings: { enabled: true, ready: false } },
    { guest: true }, { inputMode: 'shell' }, { recordable: false }]) {
    assert.equal(voiceButtonVisible({ ...all, ...off }), false, JSON.stringify(off));
  }
  const h = harness();
  assert.equal(h.context.voiceRecordable(), true);
  h.context.window.isSecureContext = false;
  assert.equal(h.context.voiceRecordable(), false);
});

test('聲波音量：安靜是 0，越大聲越高，不超過 1', () => {
  const { voiceLevel } = harness().context;
  const wave = (a) => Array.from({ length: 64 }, (_, i) => 128 + (i % 2 ? a : -a));
  assert.equal(voiceLevel(wave(0)), 0);
  assert.equal(voiceLevel([]), 0);
  assert.ok(voiceLevel(wave(4)) > 0.15 && voiceLevel(wave(4)) < voiceLevel(wave(30)));
  assert.equal(voiceLevel(wave(127)), 1);
});

test('設定草稿：key 留空不送，詞彙一行一個', () => {
  const { voiceDraft, voicePatch, voiceDirty } = harness().context;
  const settings = { enabled: true, provider: 'gemini', ready: true, antigravity: { model: 'gemini-helium-low', installed: true },
    gemini: { model: 'gemini-transcribe-1', language: 'zh-TW', keySet: true, keyLast4: '1a2b' },
    openrouter: { model: 'q/w', language: 'zh', context: '情境', keySet: false, keyLast4: '' }, vocabulary: ['Codex', 'README'], taiwan: true };
  const draft = voiceDraft(settings);
  assert.equal(voiceDirty(settings, draft), false);
  const patch = JSON.parse(JSON.stringify(voicePatch({ ...draft, vocabulary: 'Codex\n\n 逾時 \n' })));
  assert.deepEqual(patch.vocabulary, ['Codex', '逾時']);
  assert.equal('enabled' in patch, false);
  assert.equal('apiKey' in patch.gemini, false);
  assert.equal(voicePatch({ ...draft, gemini: { ...draft.gemini, apiKey: ' k ' } }).gemini.apiKey, 'k');
  assert.equal(voiceDirty(settings, { ...draft, provider: 'openrouter' }), true);
});

test('試錄不可用時說明原因', () => {
  const { voiceTestBlock } = harness().context;
  const ok = { settings: { enabled: true, ready: true }, dirty: false, secure: true, recordable: true };
  assert.equal(voiceTestBlock(ok), '');
  assert.match(voiceTestBlock({ ...ok, secure: false }), /HTTPS/);
  assert.match(voiceTestBlock({ ...ok, dirty: true }), /先儲存/);
  assert.match(voiceTestBlock({ ...ok, settings: { enabled: false, ready: true } }), /開啟/);
  assert.match(voiceTestBlock({ ...ok, settings: { enabled: true, ready: false } }), /還沒設定好/);
  assert.match(voiceTestBlock({ ...ok, recordable: false }), /不支援錄音/);
});

test('ChatView 接上錄音器', () => {
  const chat = read('chat/ChatView.js');
  assert.match(chat, /useVoiceInput\(session\.id/);
  assert.match(chat, /<VoiceStatus /);
  assert.match(chat, /<VoiceButton /);
  assert.match(chat, /<VoiceBar /);
  assert.match(chat, /onKeyDown=\{voice\.active \? undefined : handleKeyDown\}/, '錄音中按 Enter 不會送出半則草稿');
  assert.ok(chat.indexOf('<VoiceButton') < chat.indexOf('onClick={handleInterrupt}'), '麥克風不在停止與送出中間，避免按錯');
});

// ── 真瀏覽器：外掛頁、設定頁、輸入框 ─────────────────────────────
test('外掛頁、設定頁與輸入框的實際操作', { timeout: 120000 }, async () => {
  const files = ['core/toast.js', 'hooks/composerFiles.js', 'hooks/composerDrafts.js', 'hooks/voiceSettings.js', 'ui/icons.js', 'ui/ConfirmDialog.js',
    'ui/SettingsParts.js', 'hooks/useVoiceInput.js', 'ui/VoiceControls.js', 'ui/VoiceSettings.js', 'ui/PluginSettings.js', 'hooks/useChatComposer.js'];
  const bundle = execFileSync('go', ['run', 'github.com/evanw/esbuild/cmd/esbuild', '--loader=jsx', '--target=es2020'],
    { cwd: repo, input: files.map(read).join('\n'), maxBuffer: 1 << 24 });
  const page = `<!doctype html><html lang="zh-TW"><meta charset="utf-8"><body><div id="host"></div>
<script src="/vendor/react.production.min.js"></script><script src="/vendor/react-dom.production.min.js"></script>
<script>${stubs}</script><script src="/bundle.js"></script><script>(${scenario.toString()})().then(
  (r) => fetch('/done', { method: 'POST', body: JSON.stringify(r) }),
  (e) => fetch('/done', { method: 'POST', body: JSON.stringify({ error: String(e && e.stack || e) }) }));</script></body></html>`;
  let report; const verdict = new Promise((r) => { report = r; });
  const server = http.createServer((req, res) => {
    if (req.url === '/done') { let body = ''; req.on('data', (c) => { body += c; }).on('end', () => { res.end(); report(body); }); return; }
    if (req.url === '/bundle.js') { res.setHeader('Content-Type', 'text/javascript; charset=utf-8'); res.end(bundle); return; }
    if (req.url.startsWith('/vendor/')) { res.setHeader('Content-Type', 'text/javascript; charset=utf-8'); res.end(fs.readFileSync(path.join(js, 'vendor', path.basename(req.url)))); return; }
    res.setHeader('Content-Type', 'text/html; charset=utf-8'); res.end(page);
  });
  await new Promise((r) => server.listen(0, '127.0.0.1', r));
  try {
    const result = JSON.parse(await runPage(`http://127.0.0.1:${server.address().port}/`, verdict, { timeoutMs: 60000 }));
    assert.equal(result.error, undefined, result.error);
    assert.deepEqual(result.failed, []);
    assert.ok(result.passed >= 40, `只跑了 ${result.passed} 項`);
  } finally { server.closeAllConnections(); server.close(); }
});

const stubs = `
const {useState,useRef,useCallback,useMemo,useEffect,useLayoutEffect}=React;
var isGuestMode=false,SHARE_TOKEN_FROM_URL='';
function readGuestAuth(){return null}
const settingsHintCls='hint',settingsControlCls='control',settingsBtnCls='ra-btn',settingsPrimaryCls='ra-btn ra-btn-primary';
const defaults=()=>({enabled:false,provider:'antigravity',antigravity:{model:'gemini-helium-low',installed:true},
  gemini:{model:'gemini-transcribe-1',language:'zh-TW',keySet:false,keyLast4:''},
  openrouter:{model:'qwen/a',language:'zh',context:'情境',keySet:true,keyLast4:'1a2b'},vocabulary:['Codex','README'],taiwan:true});
const fake={calls:[],settings:defaults(),pluginsFail:false,modelsFail:false,reject:null,transcript:{status:200,body:{text:'先不要 commit',ms:9}},
  plugins:[{name:'word-count',description:'算字數',runnable:true,enabled:false,unsupported:[]}]};
const reply=(status,body)=>({ok:status<400,status,json:async()=>JSON.parse(JSON.stringify(body))});
async function apiFetch(url,opts={}){
  const method=opts.method||'GET';fake.calls.push({url,method,body:opts.body});
  const s=fake.settings;
  const view=()=>({...s,ready:s.provider==='antigravity'?s.antigravity.installed:s[s.provider].keySet});
  if(url==='/settings/plugins')return fake.pluginsFail?reply(500,{error:'讀不到外掛資料夾'}):reply(200,{dir:'C:/plugins',plugins:fake.plugins});
  if(url.startsWith('/settings/plugins/')){fake.plugins[0].enabled=JSON.parse(opts.body).enabled;return reply(200,{dir:'C:/plugins',plugins:fake.plugins});}
  if(url==='/settings/voice/models')return fake.modelsFail?reply(502,{error:'拿不到'}):reply(200,{models:[{id:'qwen/a',name:'Qwen A',keyterms:false},{id:'x/b',name:'B',keyterms:true}]});
  if(url==='/model-options/antigravity')return reply(200,[{model_id:'gemini-helium-low',label:'Helium'},{model_id:'gemini-neon-low',label:'Neon'},{model_id:'claude-x',label:'Claude'}]);
  if(url==='/settings/voice'){
    if(method==='PUT'){
      if(fake.reject)return reply(400,fake.reject);
      const p=JSON.parse(opts.body);
      for(const k of ['enabled','provider','vocabulary','taiwan'])if(k in p)s[k]=p[k];
      for(const k of ['antigravity','gemini','openrouter'])if(p[k]){const {apiKey,clearKey,...rest}=p[k];Object.assign(s[k],rest);
        if(clearKey)Object.assign(s[k],{keySet:false,keyLast4:''});if(apiKey)Object.assign(s[k],{keySet:true,keyLast4:apiKey.slice(-4)});}
    }
    return reply(200,view());
  }
  if(url==='/voice/transcriptions')return reply(fake.transcript.status,fake.transcript.body);
  return reply(204,{});
}
const fakeTracks=[];
navigator.mediaDevices.getUserMedia=async()=>{const t={stopped:false,stop(){this.stopped=true}};fakeTracks.push(t);return {getTracks:()=>[t]}};
window.MediaRecorder=class{constructor(){this.state='inactive';this.mimeType='audio/webm'}start(){this.state='recording'}
  stop(){if(this.state==='inactive')return;this.state='inactive';setTimeout(()=>{this.ondataavailable({data:new Blob(['x'])});this.onstop();},0)}};
`;

// 在頁面裡執行，不能用到這個檔案的其他變數。
async function scenario() {
  const failed = []; let passed = 0;
  const check = (ok, name) => { if (ok) passed += 1; else failed.push(name); };
  const host = document.getElementById('host');
  const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
  const until = async (fn, name) => { for (let i = 0; i < 100; i++) { const v = fn(); if (v) return v; await sleep(20); } failed.push('等不到：' + name); return null; };
  const button = (text, from = document) => [...from.querySelectorAll('button')].find((b) => b.textContent.trim() === text || b.getAttribute('aria-label') === text);
  const type = (el, value) => {
    const proto = { TEXTAREA: HTMLTextAreaElement, SELECT: HTMLSelectElement }[el.tagName] || HTMLInputElement;
    Object.getOwnPropertyDescriptor(proto.prototype, 'value').set.call(el, value);
    el.dispatchEvent(new Event(el.tagName === 'SELECT' ? 'change' : 'input', { bubbles: true }));
  };
  const puts = () => fake.calls.filter((c) => c.url === '/settings/voice' && c.method === 'PUT').map((c) => JSON.parse(c.body));
  const secure = (value) => Object.defineProperty(window, 'isSecureContext', { configurable: true, get: () => value });
  let root;
  const mount = async (el) => { if (root) root.unmount(); host.innerHTML = ''; root = ReactDOM.createRoot(host); root.render(el); await sleep(30); };
  const openPlugins = async () => { await mount(React.createElement(PluginSettings)); return until(() => document.getElementById('plugin-builtin-voice'), '語音開關'); };
  const openVoice = async () => { await openPlugins(); (await until(() => button('設定'), '設定按鈕')).click(); return until(() => host.querySelector('form'), '語音設定頁'); };

  // 外掛頁
  let toggle = await openPlugins();
  await until(() => document.getElementById('plugin-word-count'), '資料夾外掛');
  const titles = [...host.querySelectorAll('.ra-set-group-title')].map((n) => n.textContent);
  check(titles[0] === '內建外掛' && titles.includes('已放入的外掛'), '內建外掛在最上面');
  const builtin = host.querySelector('.ra-set-group');
  check(!/背景執行|伺服器帳號/.test(builtin.textContent), '資料夾外掛的說明不在內建那組');
  check(/背景執行/.test(host.textContent) && /伺服器帳號的權限/.test(host.textContent), '資料夾外掛的說明仍在');
  check(/Antigravity/.test(builtin.textContent) && /Google/.test(builtin.textContent), '列出目前服務與錄音去向');
  check(!toggle.checked, '預設關閉');
  toggle.click(); await until(() => fake.settings.enabled, '開啟');
  check(JSON.stringify(puts()) === '[{"enabled":true}]', '開關只送 enabled');
  check(!/還沒設定好/.test(builtin.textContent), '可用時不標未設定');
  await sleep(30); document.getElementById('plugin-builtin-voice').click(); await until(() => !fake.settings.enabled, '關閉');
  document.getElementById('plugin-word-count').click(); await until(() => fake.plugins[0].enabled, '資料夾外掛可開關');
  check(!fake.settings.enabled, '資料夾外掛不影響語音');

  fake.settings.enabled = true; fake.settings.antigravity.installed = false; fake.pluginsFail = true;
  toggle = await openPlugins();
  await until(() => /讀不到外掛資料夾/.test(host.textContent), '外掛資料夾錯誤');
  check(/還沒設定好/.test(host.textContent), '開了但未就緒');
  check(toggle.checked && !toggle.disabled, '讀不到資料夾時開關仍可用');
  toggle.click(); await until(() => !fake.settings.enabled, '讀不到資料夾時仍可關閉');

  // 設定頁：Antigravity
  let form = await openVoice();
  check(/agy/.test(form.textContent) && /找不到/.test(form.textContent), '沒安裝時說明');
  fake.pluginsFail = false; fake.settings.antigravity.installed = true; fake.settings.enabled = true;
  form = await openVoice();
  const radios = [...form.querySelectorAll('input[type=radio]')];
  check(radios.map((r) => r.value).join() === 'antigravity,gemini,openrouter', '服務順序');
  const cards = radios.map((r) => r.closest('label').textContent);
  check(/建議/.test(cards[0]) && /免費/.test(cards[1]) && /付費/.test(cards[2]), '服務標示');
  check(/不要/.test(cards[1]), 'Gemini 說明會漏字');
  check(/每週上限/.test(form.textContent) && /額度/.test(form.textContent), 'Antigravity 額度說明');
  await until(() => form.querySelector('#voice-antigravity-model option[value="gemini-neon-low"]'), 'Antigravity 模型');
  check(!form.querySelector('option[value="claude-x"]'), '只列 gemini 模型');
  check(!form.querySelector('#voice-openrouter-model') && !form.querySelector('#voice-gemini-apiKey'), '只顯示所選服務的欄位');

  // 切換服務、OpenRouter 模型清單
  radios[2].click();
  const model = await until(() => form.querySelector('select#voice-openrouter-model option[value="x/b"]'), 'OpenRouter 模型清單');
  check(!!model && !form.querySelector('#voice-antigravity-model'), 'OpenRouter 欄位');
  check(/1a2b/.test(form.textContent), '顯示末 4 碼');
  check(/OpenRouter/.test(form.querySelector('#voice-destination').textContent), 'OpenRouter 去向');
  check(form.querySelector('#voice-openrouter-apiKey').type === 'password', 'key 欄位遮住');
  check(/不是每個模型/.test(form.textContent), '情境句說明');
  await until(() => /先儲存/.test(form.textContent), '未儲存時試錄不可用');
  check(button('開始試錄').disabled, '未儲存時試錄停用');
  const context = form.querySelector('#voice-openrouter-context'); type(context, '新的情境');
  type(form.querySelector('#voice-vocabulary'), 'Codex\n逾時');
  button('儲存').click(); await until(() => fake.settings.provider === 'openrouter', '儲存');
  const last = puts().at(-1);
  check(last.openrouter.context === '新的情境' && last.vocabulary.join() === 'Codex,逾時' && !('apiKey' in last.openrouter), '送出內容');
  await until(() => /已儲存/.test(form.textContent), '已儲存');

  // 伺服器拒絕：標示欄位並移過去
  fake.reject = { error: '語言代碼不正確', field: 'openrouter.language' };
  type(form.querySelector('#voice-openrouter-language'), 'zh TW'); button('儲存').click();
  await until(() => /語言代碼不正確/.test(form.textContent), '欄位錯誤');
  check(form.querySelector('#voice-openrouter-language').getAttribute('aria-invalid') === 'true', '標示錯誤欄位');
  check(document.activeElement?.id === 'voice-openrouter-language', '焦點移到錯誤欄位');
  fake.reject = null;

  // 未儲存時返回要先問
  button('返回外掛').click();
  const ask = await until(() => document.querySelector('dialog[open]'), '放棄變更的詢問');
  button('取消', ask).click(); await until(() => !document.querySelector('dialog[open]'), '關閉詢問');
  check(!!host.querySelector('form'), '取消後留在設定頁');
  button('返回外掛').click(); await until(() => document.querySelector('dialog[open]'), '再次詢問');
  button('放棄變更', document.querySelector('dialog[open]')).click();
  await until(() => document.getElementById('plugin-builtin-voice'), '回到外掛頁');
  check(fake.settings.openrouter.language === 'zh', '放棄後沒有存');

  // 移除 key
  form = await openVoice();
  (await until(() => button('移除'), '移除 key')).click();
  button('移除', await until(() => document.querySelector('dialog[open]'), '移除確認')).click();
  await until(() => !fake.settings.openrouter.keySet, 'key 已移除');
  check(puts().at(-1).openrouter.clearKey === true && Object.keys(puts().at(-1)).length === 1, '只送移除');
  await until(() => /還沒設定好/.test(form.textContent), '沒有 key 時不能試錄');

  // 切換後看得到原本的值；沒有模型清單時可手動輸入
  fake.modelsFail = true; fake.settings.gemini.keySet = true; fake.settings.gemini.keyLast4 = '9z9z';
  form = await openVoice();
  const manual = await until(() => form.querySelector('input#voice-openrouter-model'), '手動輸入模型');
  check(manual.value === 'qwen/a', '保留目前模型');
  form.querySelector('input[value=gemini]').click(); await sleep(30);
  check(form.querySelector('#voice-gemini-model').value === 'gemini-transcribe-1' && /9z9z/.test(form.textContent), '切回 Gemini 看得到原值');
  check(/改進產品/.test(form.querySelector('#voice-destination').textContent), 'Gemini 免費版資料用途');

  // 試錄
  fake.settings.provider = 'antigravity';
  form = await openVoice();
  let before = fake.calls.length;
  button('開始試錄').click(); (await until(() => button('結束錄音'), '試錄中')).click();
  await until(() => /先不要 commit/.test(form.textContent), '試錄結果');
  check(/等待 [\d.]+ 秒/.test(form.textContent), '試錄等待時間');
  check(!fake.calls.slice(before).some((c) => /messages|draft/.test(c.url)) && !Object.keys(localStorage).some((k) => k.startsWith('cc_draft_input')), '試錄不碰草稿');
  fake.settings.enabled = false;
  form = await openVoice();
  check(button('開始試錄').disabled && /開啟/.test(form.textContent), '關閉時不能試錄');
  secure(false); fake.settings.enabled = true; fake.settings.provider = 'gemini';
  form = await openVoice();
  check(/HTTPS/.test(form.textContent) && form.querySelector('#voice-gemini-apiKey').disabled && button('開始試錄').disabled, 'HTTP 說明並停用');
  secure(true); fake.settings.provider = 'antigravity';

  // 輸入框
  function Composer({ id, inputMode = 'agent', guest = false }) {
    const ref = useRef(null);
    const { input, setInput } = useChatComposer(id, async () => {});
    const voice = useVoiceInput(id, { guest, inputMode, textareaRef: ref, setInput });
    return React.createElement('div', null, React.createElement(VoiceStatus, { voice }),
      React.createElement('textarea', { ref, value: input, onChange: (e) => setInput(e.target.value) }), voice.active ? React.createElement(VoiceBar, { voice }) : React.createElement(VoiceButton, { voice }));
  }
  const composer = async (props) => { await mount(React.createElement(Composer, props)); await sleep(60); };
  localStorage.setItem('cc_draft_input:s1', '請用中文');
  await composer({ id: 's1' });
  const box = () => host.querySelector('textarea');
  (await until(() => button('語音輸入'), '麥克風')).click();
  await until(() => button('結束錄音'), '錄音中');
  check(/0:0\d/.test(host.textContent) && !!button('取消') && host.querySelectorAll('.ra-voice-wave i').length > 20, '顯示聲波、秒數與取消');
  check(!button('語音輸入') && document.activeElement === button('結束錄音'), '焦點接到停止鈕');
  check(/錄音/.test(host.querySelector('[role=status]').textContent), '螢幕閱讀器讀到錄音中');
  button('結束錄音').click();
  await until(() => box().value === '請用中文先不要 commit', '插入草稿');
  check(localStorage.getItem('cc_draft_input:s1') === '請用中文先不要 commit', '存進草稿');
  check(!fake.calls.some((c) => c.url.includes('input')), '沒有自動送出');
  await sleep(60); box().setSelectionRange(0, 4); button('語音輸入').click();
  (await until(() => button('結束錄音'), '第二次錄音')).click();
  await until(() => box().value === '先不要 commit先不要 commit', '取代選取');
  check(box().selectionStart === 10, '游標在插入文字後面');
  button('語音輸入').click(); (await until(() => button('取消'), '可取消')).click(); await sleep(60);
  check(fakeTracks.at(-1).stopped && !!button('語音輸入') && box().value === '先不要 commit先不要 commit', '取消後草稿不變');

  fake.transcript = { status: 502, body: { error: 'API key 無效', code: 'voice_key_rejected' } };
  button('語音輸入').click(); (await until(() => button('結束錄音'), '第三次錄音')).click();
  await until(() => /API key 無效/.test(host.textContent) && button('重試') && button('捨棄'), '失敗提示');
  let opened = null; window.addEventListener('miniapp:open-settings', (e) => { opened = e.detail.section; });
  button('開啟設定').click(); check(opened === 'plugins', '指到外掛設定');
  fake.transcript = { status: 200, body: { text: '好', ms: 1 } };
  button('重試').click(); await until(() => box().value.includes('好'), '重試後插入');

  await composer({ id: 's1', inputMode: 'shell' }); check(!button('語音輸入'), 'Shell 模式不顯示');
  await composer({ id: 's1', guest: true }); check(!button('語音輸入'), '訪客不顯示');
  secure(false); await composer({ id: 's1' }); check(!button('語音輸入'), 'HTTP 不顯示'); secure(true);
  fake.settings.enabled = false; await composer({ id: 's1' }); check(!button('語音輸入'), '關閉時不顯示');
  return { failed, passed };
}
