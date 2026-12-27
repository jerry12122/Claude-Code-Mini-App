// Runs a page in the installed Edge/Chrome and returns what the page reports; no npm dependencies.
//
// The page reports its verdict to a loopback server instead of --dump-dom: as of
// Edge 157 / Chrome 158 that flag exits 0 while printing nothing.
//
// The browser is shut down over CDP (Browser.close), not by PID. On Windows the
// spawned executable is only a launcher: it exits with code 0 within ~60ms and
// the renderer, GPU and utility processes keep running detached, so the child's
// exit event says nothing about the page and taskkill /T cannot reach them.
// Killing by PID leaked a full process tree per run and kept the profile locked.
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const http = require('node:http');
const { spawn } = require('node:child_process');

const browser = [process.env.BROWSER_BIN,
  'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe',
  'C:/Program Files/Google/Chrome/Application/chrome.exe',
  '/usr/bin/chromium', '/usr/bin/google-chrome',
].find(p => p && fs.existsSync(p));

const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

/** Serves the page's verdict on GET /done?r=<result>. */
async function listenForVerdict() {
  let settle;
  const verdict = new Promise(resolve => { settle = resolve; });
  const server = http.createServer((req, res) => {
    res.writeHead(204).end();
    const url = new URL(req.url, 'http://127.0.0.1');
    if (url.pathname === '/done') settle(url.searchParams.get('r') ?? '(no result)');
  });
  await new Promise(resolve => server.listen(0, '127.0.0.1', resolve));
  return { server, verdict, port: server.address().port };
}

/**
 * Asks the browser to close its whole process tree over CDP. The endpoint comes
 * from DevToolsActivePort, which Chromium writes into the profile once
 * --remote-debugging-port=0 has picked a port. Returns false if it never could.
 * The socket closing only means the request landed; processes take longer to exit.
 */
async function closeBrowser(profile) {
  let port, wsPath;
  for (let i = 0; i < 50 && !wsPath; i++) {
    try { [port, wsPath] = fs.readFileSync(path.join(profile, 'DevToolsActivePort'), 'utf8').trim().split('\n'); }
    catch { await sleep(100); }
  }
  if (!wsPath) return false;
  try {
    const ws = new WebSocket(`ws://127.0.0.1:${port}${wsPath}`);
    await new Promise((resolve, reject) => { ws.onopen = resolve; ws.onerror = reject; });
    const closed = new Promise(resolve => { ws.onclose = resolve; });
    ws.send(JSON.stringify({ id: 1, method: 'Browser.close' }));
    await Promise.race([closed, sleep(5000)]);
    return true;
  } catch {
    return false;
  }
}

/**
 * Removes the temp dir once the browser lets go of it. After Browser.close the
 * process tree needs ~1-2s to exit and keeps profile files open until then
 * (EBUSY / ENOTEMPTY on Windows). fs.rmSync's own retries back off linearly and
 * spent ~40s here, so poll on a flat interval with a total deadline instead.
 */
async function removeWhenReleased(dir, deadlineMs = 15000) {
  const until = Date.now() + deadlineMs;
  for (;;) {
    try { fs.rmSync(dir, { recursive: true, force: true }); return; }
    catch (err) {
      if (!['EBUSY', 'ENOTEMPTY', 'EPERM'].includes(err.code) || Date.now() > until) throw err;
      await sleep(250);
    }
  }
}

/**
 * Opens url and resolves to the page's verdict (a promise settled by the caller's
 * server). Rejects if the browser cannot start or stays silent past timeoutMs.
 */
async function runPage(url, verdict, { timeoutMs = 30000, args = [] } = {}) {
  if (!browser) throw new Error('no Edge/Chrome found; set BROWSER_BIN');
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'miniapp-browser-'));
  const stderr = [];
  const child = spawn(browser, ['--headless', '--disable-gpu', '--no-first-run', '--remote-debugging-port=0',
    `--user-data-dir=${profile}`, ...args, url],
    { windowsHide: true, stdio: ['ignore', 'ignore', 'pipe'] });
  child.stderr.on('data', b => stderr.push(b));
  let timer;
  try {
    // Only a launch failure is decisive. A normal exit is not: on Windows the
    // launcher exits 0 almost at once while the page keeps running elsewhere.
    return await Promise.race([verdict, new Promise((_, reject) => {
      const fail = why => reject(new Error(why + '\n' + Buffer.concat(stderr).toString().slice(-2000)));
      child.on('error', err => fail('browser failed to start: ' + err.message));
      timer = setTimeout(() => fail(`no verdict within ${timeoutMs}ms`), timeoutMs);
    })]);
  } finally {
    clearTimeout(timer);
    if (child.pid) await closeBrowser(profile);
    await removeWhenReleased(profile);
  }
}

module.exports = { browser, listenForVerdict, runPage };
