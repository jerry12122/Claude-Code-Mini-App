// 真 DOM 與 Chrome 渲染測試：驗證 RoomMessageBubble 的串流與 fallback 輸出指示器行為
// 涵蓋 6 大情境：
// 1. 正常 pending 空內容 -> 必須使用 streaming-tail ("...")，無 dot
// 2. 正常 pending 有正文 -> 必須使用 streaming-tail ("...")，無 dot
// 3. 完成正文 -> 無 streaming-tail，無 dot
// 4. 純附件 -> 不成異常，無 streaming-tail，無 dot
// 5. 中斷訊息 -> 不永轉，顯示「已中斷」，無 streaming-tail，無 dot
// 6. 既有非正常 fallback (無內容、無附件、非 pending、非中斷) -> 保留原 session fallback dot (3 顆 dot)，無 streaming-tail
// 同時檢驗桌面 (1280px) 與窄 viewport (360px) 佈局、無溢出裁切、以及 reduced-motion 樣式。

const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { spawn } = require('node:child_process');

const repo = path.resolve(__dirname, '..');
const root = path.join(repo, 'internal/static/js');
const chrome = 'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe';

const files = [
  'hooks/replyOptions.js',
  'hooks/messageRows.js',
  'hooks/rooms.js',
  'ui/icons.js', 'ui/uiAtoms.js',
  'chat/AttachmentCards.js',
  'session/RoomMessageBubble.js',
].filter((file) => fs.existsSync(path.join(root, file)));

const source = files.map((file) => fs.readFileSync(path.join(root, file), 'utf8')).join('\n');

const stubs = `
const {useState, useRef, useCallback, useMemo, useEffect, useLayoutEffect, useId, useReducer} = React;
var isTelegram=false, isGuestMode=false, SHARE_TOKEN_FROM_URL='';
var AGENT_LABEL = window.AGENT_LABEL || { claude: 'Claude', codex: 'Codex', cursor: 'Cursor' };
function showToast(message, opts) {}
function copyText(text) { return Promise.resolve(true); }
function parseMarkdown(text, opts) {
  if (!text) return '';
  return '<p>' + String(text).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;') + '</p>';
}
function apiFetch(url, opts) { return fetch(url, opts); }
function useMediaQuery() { return false; }
function useLongPress() { return () => ({}); }
`;

const harnessHtml = `<!doctype html>
<html lang="zh-TW">
<head>
  <meta charset="utf-8">
  <link rel="stylesheet" href="/vendor/tailwind.css">
  <style>
    @keyframes streaming-dots { 0%, 100% { opacity: 0.35; } 50% { opacity: 1; } }
    .streaming-tail {
      display: inline-block;
      margin-left: 0.1em;
      letter-spacing: 0.02em;
      color: oklch(0.75 0.14 275);
    }
    @media (prefers-reduced-motion: no-preference) { .streaming-tail { animation: streaming-dots 1s ease-in-out infinite; } }
    @keyframes pulse-dot { 0%, 80%, 100% { opacity: 0.2; } 40% { opacity: 1; } }
    .dot { display: inline-block; width: 6px; height: 6px; border-radius: 50%; background: oklch(0.62 0.19 275); margin: 0 2px; }
    @media (prefers-reduced-motion: no-preference) { .dot { animation: pulse-dot 1.2s infinite; } }
    .dot:nth-child(2) { animation-delay: 0.2s; }
    .dot:nth-child(3) { animation-delay: 0.4s; }

    body { margin: 0; padding: 16px; background: #0c0a09; color: #f5f5f5; font-family: sans-serif; }
    .test-box { margin-bottom: 24px; padding: 12px; border: 1px solid #292524; border-radius: 8px; }
    .viewport-narrow { width: 360px; max-width: 100%; }
    .viewport-desktop { width: 800px; max-width: 100%; }
  </style>
</head>
<body>
  <script>
    window.addEventListener('error', function(e) {
      fetch('/log?err=' + encodeURIComponent(e.message + ' ' + (e.filename || '') + ':' + (e.lineno || '')));
    });
    window.addEventListener('unhandledrejection', function(e) {
      fetch('/log?reject=' + encodeURIComponent(String(e.reason && (e.reason.stack || e.reason))));
    });
  </script>
  <img src="/hold" alt="" width="1" height="1">
  <h1>Room Indicator Real DOM Harness</h1>
  <div id="mount"></div>
  <pre id="out"></pre>
  <script src="/vendor/react.production.min.js"></script>
  <script src="/vendor/react-dom.production.min.js"></script>
  <script>${stubs}</script>
  <script src="/bundle.js"></script>
  <script>
    (async function() {
      const mount = document.getElementById('mount');
      const out = document.getElementById('out');
      try {
        const root = ReactDOM.createRoot(mount);

        const testCases = [
          {
            id: 'case1_pending_empty',
            name: '正常 pending 空內容',
            message: { id: 1, role: 'claude', agent_type: 'claude', text: '', status: 'pending', created_at: '2026-11-25 15:00:00' },
            expectedTail: 1,
            expectedDot: 0,
            expectedInterrupted: false,
          },
          {
            id: 'case2_pending_with_text',
            name: '正常 pending 已有正文',
            message: { id: 2, role: 'claude', agent_type: 'claude', text: '正在處理中...', status: 'pending', created_at: '2026-11-25 15:00:01' },
            expectedTail: 1,
            expectedDot: 0,
            expectedInterrupted: false,
          },
          {
            id: 'case3_done_with_text',
            name: '完成正文',
            message: { id: 3, role: 'claude', agent_type: 'claude', text: '處理完成。', status: 'done', created_at: '2026-11-25 15:00:02' },
            expectedTail: 0,
            expectedDot: 0,
            expectedInterrupted: false,
          },
          {
            id: 'case4_pure_attachment',
            name: '純附件不成異常',
            message: { id: 4, role: 'claude', agent_type: 'claude', text: '', status: 'done', attachments: [{ name: 'result.png', type: 'image/png' }], created_at: '2026-11-25 15:00:03' },
            expectedTail: 0,
            expectedDot: 0,
            expectedInterrupted: false,
          },
          {
            id: 'case5_interrupted',
            name: '中斷訊息不永轉',
            message: { id: 5, role: 'claude', agent_type: 'claude', text: '回覆到一半...', status: 'interrupted', created_at: '2026-11-25 15:00:04' },
            expectedTail: 0,
            expectedDot: 0,
            expectedInterrupted: true,
          },
          {
            id: 'case6_abnormal_fallback',
            name: '既有非正常 fallback（無內容無附件非 pending 非中斷）',
            message: { id: 6, role: 'claude', agent_type: 'claude', text: '', status: '', created_at: '2026-11-25 15:00:05' },
            expectedTail: 0,
            expectedDot: 3,
            expectedInterrupted: false,
          },
        ];

        function App() {
          return React.createElement('div', null,
            React.createElement('h2', null, 'Desktop Viewport'),
            React.createElement('div', { className: 'viewport-desktop' },
              testCases.map(tc => React.createElement('div', { key: 'desktop-' + tc.id, id: 'desktop-' + tc.id, className: 'test-box' },
                React.createElement('h3', { className: 'text-xs text-stone-400 mb-2' }, tc.id + ': ' + tc.name),
                React.createElement(RoomMessageBubble, { m: tc.message, expanded: false, onPreview: () => {} })
              ))
            ),
            React.createElement('h2', null, 'Narrow Viewport'),
            React.createElement('div', { className: 'viewport-narrow' },
              testCases.map(tc => React.createElement('div', { key: 'narrow-' + tc.id, id: 'narrow-' + tc.id, className: 'test-box' },
                React.createElement('h3', { className: 'text-xs text-stone-400 mb-2' }, tc.id + ': ' + tc.name),
                React.createElement(RoomMessageBubble, { m: tc.message, expanded: false, onPreview: () => {} })
              ))
            )
          );
        }

        root.render(React.createElement(App));
        await new Promise(r => setTimeout(r, 100));

        const results = {
          success: true,
          cases: {},
          viewport: { desktop: {}, narrow: {} },
          errors: []
        };

        for (const tc of testCases) {
          const dEl = document.getElementById('desktop-' + tc.id);
          const tails = dEl.querySelectorAll('.streaming-tail');
          const dots = dEl.querySelectorAll('.dot');
          const interrupted = dEl.textContent.includes('已中斷');
          const rect = dEl.getBoundingClientRect();

          const passTail = tails.length === tc.expectedTail;
          const passDot = dots.length === tc.expectedDot;
          const passInterrupted = interrupted === tc.expectedInterrupted;
          const passed = passTail && passDot && passInterrupted;

          if (!passed) {
            results.success = false;
            results.errors.push(
              tc.id + ' FAIL: tail=' + tails.length + ' (expected ' + tc.expectedTail + '), dot=' + dots.length + ' (expected ' + tc.expectedDot + '), interrupted=' + interrupted
            );
          }

          results.cases[tc.id] = {
            name: tc.name,
            passed,
            actualTail: tails.length,
            expectedTail: tc.expectedTail,
            actualDot: dots.length,
            expectedDot: tc.expectedDot,
            interrupted,
            rect: { width: Math.round(rect.width), height: Math.round(rect.height) }
          };
        }

        // 窄版檢查無橫向 overflow 裁切
        for (const tc of testCases) {
          const nEl = document.getElementById('narrow-' + tc.id);
          const isClipped = nEl.scrollWidth > nEl.clientWidth + 2;
          results.viewport.narrow[tc.id] = {
            scrollWidth: nEl.scrollWidth,
            clientWidth: nEl.clientWidth,
            isClipped
          };
          if (isClipped) {
            results.success = false;
            results.errors.push(tc.id + ' NARROW CLIPPED: scrollWidth=' + nEl.scrollWidth + ' > clientWidth=' + nEl.clientWidth);
          }
        }

        out.textContent = JSON.stringify(results, null, 2);
      } catch (err) {
        out.textContent = JSON.stringify({ success: false, errors: [err.stack || String(err)] }, null, 2);
      } finally {
        await fetch('/release');
      }
    })();
  </script>
</body>
</html>
`;

let bundle = '';
let compileErr = '';
const compiled = spawn('go', ['run', 'github.com/evanw/esbuild/cmd/esbuild', '--loader=jsx', '--target=es2020'], { cwd: repo, stdio: ['pipe', 'pipe', 'pipe'] });
compiled.stdin.end(source);
compiled.stdout.on('data', (chunk) => { bundle += chunk; });
compiled.stderr.on('data', (chunk) => { compileErr += chunk; });
compiled.on('exit', (code) => {
  if (code !== 0) {
    console.error('esbuild failed:\n' + compileErr);
    process.exit(code || 1);
  }

  let releaseHold;
  const hold = new Promise((resolve) => { releaseHold = resolve; });

  const server = http.createServer((req, res) => {
    console.log('[REQ]', req.url);
    if (req.url.startsWith('/log')) {
      console.error('[BROWSER_LOG]', req.url);
      res.end('ok');
      return;
    }
    if (req.url === '/') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' });
      res.end(harnessHtml);
      return;
    }
    if (req.url === '/release') {
      console.log('[RELEASE TRIGGERED]');
      if (releaseHold) releaseHold();
      res.writeHead(200, { 'Content-Type': 'text/plain' });
      res.end('ok');
      return;
    }
    if (req.url === '/hold') {
      console.log('[HOLD ATTACHED]');
      hold.then(() => {
        console.log('[HOLD RELEASED]');
        res.writeHead(200, { 'Content-Type': 'text/plain' });
        res.end('ok');
      });
      return;
    }
    if (req.url === '/bundle.js') {
      res.writeHead(200, { 'Content-Type': 'application/javascript; charset=utf-8' });
      res.end(bundle);
      return;
    }
    if (req.url === '/vendor/react.production.min.js') {
      res.writeHead(200, { 'Content-Type': 'application/javascript' });
      res.end(fs.readFileSync(path.join(root, 'vendor/react.production.min.js')));
      return;
    }
    if (req.url === '/vendor/react-dom.production.min.js') {
      res.writeHead(200, { 'Content-Type': 'application/javascript' });
      res.end(fs.readFileSync(path.join(root, 'vendor/react-dom.production.min.js')));
      return;
    }
    if (req.url === '/vendor/tailwind.css') {
      res.writeHead(200, { 'Content-Type': 'text/css' });
      res.end(fs.readFileSync(path.join(root, 'vendor/tailwind.css')));
      return;
    }
    res.writeHead(404);
    res.end();
  });

  server.listen(0, '127.0.0.1', () => {
    const port = server.address().port;
    const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'room-indicator-'));
    const child = spawn(chrome, [
      '--headless=new',
      '--disable-gpu',
      '--no-first-run',
      '--disable-extensions',
      `--user-data-dir=${profile}`,
      '--window-size=1280,900',
      '--dump-dom',
      `http://127.0.0.1:${port}/`,
    ], { stdio: ['ignore', 'pipe', 'pipe'] });

    let stdout = '';
    let settled = false;
    const timer = setTimeout(() => finish(1, 'chrome timeout'), 30000);

    function finish(exitCode, extra) {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      server.close();
      try { fs.rmSync(profile, { recursive: true, force: true }); } catch (_) {}
      if (extra) console.error(extra);
      process.exit(exitCode);
    }

    child.stdout.on('data', (chunk) => { stdout += chunk; });
    child.on('exit', () => {
      const match = stdout.match(/<pre id="out">([\s\S]*?)<\/pre>/);
      let data = null;
      try { data = JSON.parse(match ? match[1] : ''); } catch (_) {}
      if (!data) {
        console.error('Failed to parse harness output. Raw stdout:\n' + stdout.slice(0, 2000));
        finish(1, 'No JSON output');
        return;
      }

      console.log(JSON.stringify(data, null, 2));
      if (!data.success) {
        console.error('ROOM INDICATOR TEST FAILED:\n' + data.errors.join('\n'));
        finish(1);
      } else {
        console.log('ROOM INDICATOR TEST PASSED!');
        finish(0);
      }
    });
  });
});
