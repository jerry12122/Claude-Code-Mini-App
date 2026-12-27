// Uses the real browser DOM and the vendored sanitizer; no npm dependencies.
const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { pathToFileURL } = require('node:url');

const { browser, listenForVerdict, runPage } = require('./lib/headless-browser.cjs');

test('Markdown strips executable HTML and preserves code, tables and Mermaid', { skip: !browser }, async () => {
  const root = path.resolve(__dirname, '../internal/static');
  const source = fs.readFileSync(path.join(root, 'js/core/core.js'), 'utf8');
  const parser = source.slice(source.indexOf('marked.setOptions('), source.indexOf('/** 顯示用：permission_mode'));
  assert.ok(parser.includes('parseMarkdown'), 'could not slice parseMarkdown out of core.js');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'miniapp-markdown-'));
  const { server, verdict, port } = await listenForVerdict();
  try {
    const scripts = ['marked.min.js', 'purify.min.js', 'highlight.min.js'].map(name =>
      `<script src="${pathToFileURL(path.join(root, 'js/vendor', name))}"></script>`).join('');
    const checks = () => {
      const check = (v, msg) => { if (!v) throw Error(msg); };
      Object.defineProperty(crypto, 'randomUUID', { value: undefined, configurable: true });
      const dirty = '<img src=x onerror="window.xss=1"><svg onload="window.xss=1"></svg>'
        + '<iframe srcdoc="x"></iframe><a href="javascript:alert(1)">bad</a>'
        + '<form id="DOMPurify"><input name="sanitize"></form>';
      const clean = parseMarkdown(dirty);
      const host = document.createElement('div'); host.innerHTML = clean; document.body.append(host);
      check(!host.querySelector('form,input,script'), 'active tags survived');
      for (const el of host.querySelectorAll('*')) for (const attr of el.attributes) {
        check(!/^on/i.test(attr.name), 'event handler survived');
        check(!/javascript:/i.test(attr.value), 'script URL survived');
      }
      // The payload above opens with <svg>, and parseMarkdown routes any block
      // containing <svg / <style / style= into the sandboxed <ra-html> preview
      // without calling DOMPurify at all. So the assertions above never exercise
      // the main sanitizer path or its FORBID_TAGS list. Cover that path with a
      // payload that has none of those triggers.
      const plain = document.createElement('div');
      plain.innerHTML = parseMarkdown('<form id="DOMPurify"><input name="sanitize"><textarea>t</textarea>'
        + '<select><option>o</option></select></form><img src=x onerror="window.xss=1">');
      check(!plain.querySelector('ra-html'), 'plain payload unexpectedly took the sandbox path');
      check(!plain.querySelector('form,input,textarea,select,script'), 'FORBID_TAGS not enforced on the main path');
      for (const el of plain.querySelectorAll('*')) for (const attr of el.attributes) {
        check(!/^on/i.test(attr.name), 'event handler survived the main path');
      }
      check(parseMarkdown('```js\nconst x = 1;\n```').includes('code-copy-btn'), 'code lost');
      check(parseMarkdown('| a | b |\n| - | - |\n| 1 | 2 |').includes('table-wrap'), 'table lost');
      const diagram = parseMarkdown('```mermaid\nflowchart TD\nA-->B\n```');
      check(diagram.includes('ra-mermaid') && diagram.includes('data-code-b64'), 'Mermaid lost');
      check(parseMarkdown('[safe](https://example.com)').includes('rel="noopener noreferrer"'), 'link protection lost');
      // Stable prefixes must not be sanitized again on every streamed delta.
      const sanitize = DOMPurify.sanitize;
      let calls = 0;
      DOMPurify.sanitize = (...args) => { calls++; return sanitize(...args); };
      const prefix = Array.from({length:1000}, (_,i) => `paragraph ${i} **bold**\n\n`).join('');
      parseMarkdown(prefix, {streaming:true});
      calls = 0;
      parseMarkdown(prefix + 'tail', {streaming:true});
      check(calls <= 2, 'stream re-sanitized the entire history: ' + calls);
      const code = '```html\n' + '<img src=x onerror="window.xss=1">'.repeat(3000);
      calls = 0;
      const codeHTML = parseMarkdown(code, {streaming:true});
      check(calls === 0 && !codeHTML.includes('<img src=x'), 'streamed code was not safely escaped');
      DOMPurify.sanitize = sanitize;
      check(parseMarkdown('[x][ref]\n\n[ref]: https://example.com').includes('href="https://example.com"'), 'reference link lost');
      check(!parseMarkdown('[x][ref]\n\n[ref]: javascript:alert(1)').includes('href="javascript:'), 'reference cache reused unsafe link');

      const styled = document.createElement('div');
      styled.innerHTML = parseMarkdown('<style>.box{color:rgb(255, 0, 0)}</style><div class="box" style="padding:12px">Styled</div>');
      document.body.append(styled);
      const preview = styled.querySelector('ra-html');
      check(preview, 'styled HTML lost its isolated preview');
      const frame = preview.querySelector('iframe');
      check(frame?.srcdoc.includes('padding:12px') && frame.srcdoc.includes('.box'), 'styles lost');
      const nonce = frame.srcdoc.match(/<script nonce="([0-9a-f]{32})">/)?.[1];
      check(nonce && frame.srcdoc.includes("script-src 'nonce-" + nonce + "'"), 'preview nonce must match its CSP');
      check(frame.sandbox.contains('allow-scripts') && !frame.sandbox.contains('allow-same-origin'), 'preview has console privileges');
      const height = frame.style.height;
      preview.onHeight({source:window,data:{previewHeight:9999}});
      check(frame.style.height === height, 'untrusted window resized a preview');
      window.addEventListener('message', event => {
        if (event.source !== frame.contentWindow) return;
        try {
          let isolated = false;
          try { void frame.contentWindow.document; } catch { isolated = true; }
          check(isolated, 'preview can share console origin');
          check(frame.style.height !== '150px', 'preview height did not adapt');
          check(!window.xss, 'script executed in console');
          report('passed');
        } catch (err) { report('failed:' + err.message); }
      });
    };
    const preview = `<script src="${pathToFileURL(path.join(root, 'js/chat/HTMLPreview.js'))}"></script>`;
    // report() keeps writing the dataset so the verdict stays visible when
    // debugging the page by hand, and pings the beacon for the test runner.
    const report = `const report = (r) => {
      if (document.body.dataset.securityResult) return;
      document.body.dataset.securityResult = r;
      new Image().src = 'http://127.0.0.1:${port}/done?r=' + encodeURIComponent(r);
    };`;
    const html = `${scripts}${preview}<body><script>${report}\n${parser}\ntry { (${checks})(); } catch (err) { report('failed:' + err.message); }</script></body>`;
    const file = path.join(dir, 'test.html'); fs.writeFileSync(file, html);
    assert.equal(await runPage(pathToFileURL(file).href, verdict), 'passed');
  } finally {
    await new Promise(resolve => server.close(resolve));
    assert.equal(path.dirname(dir), os.tmpdir());
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
