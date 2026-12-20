// 設定精靈的表單純函式。不碰 DOM。
// 這個檔會以傳統 script 載入，也會被 Node vm 載入；要給測試用的只能是 function 宣告。

function setupPasswordError(pw) {
  var text = String(pw == null ? '' : pw);
  if (text.trim() === '') return '密碼不可為空';
  if (text.trim() === 'change-me') return '密碼不可使用預設密碼';
  if (Array.from(text).length < 8) return '密碼至少需要 8 個字元';
  if (new TextEncoder().encode(text).length > 72) return '密碼不可超過 72 個 UTF-8 位元組';
  return '';
}

function generateSetupPassword() {
  // 排除 0 O o 1 l I。56 個字元不能整除 256，超過 224 的位元組丟掉，避免取餘數偏掉。
  var alphabet = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789';
  var out = '';
  var buf = new Uint8Array(32);
  while (out.length < 20) {
    crypto.getRandomValues(buf);
    for (var i = 0; i < buf.length && out.length < 20; i++) {
      if (buf[i] >= 224) continue;
      out += alphabet[buf[i] % 56];
    }
  }
  return out;
}

function parseWhitelist(text) {
  var raw = String(text == null ? '' : text);
  if (raw.trim() === '') return { ids: [], error: '' };
  var parts = raw.split(/[\s,]+/).filter(Boolean);
  var ids = [];
  var seen = {};
  for (var i = 0; i < parts.length; i++) {
    var item = parts[i];
    if (!setupWhitelistItemOK(item)) {
      return { ids: [], error: '「' + item + '」不是正整數' };
    }
    var n = Number(item);
    if (seen[n]) continue;
    seen[n] = true;
    ids.push(n);
  }
  return { ids: ids, error: '' };
}

function setupWhitelistItemOK(item) {
  if (!/^[1-9][0-9]*$/.test(item)) return false;
  var max = '9007199254740991';
  if (item.length > max.length) return false;
  if (item.length === max.length && item > max) return false;
  return true;
}

function defaultSetupForm(port) {
  return {
    password: '',
    port: port,
    db_path: './claude-miniapp.db',
    allow_lan: false,
    miniapp: { enabled: false, bot_token: '', whitelist_text: '' },
    // 自動找不到 Claude／Codex 設定資料夾時才填；空字串＝沿用自動偵測。
    agent_config_dirs: { claude: '', codex: '' },
    mcp: { install: false, agents: [] },
  };
}

// 設定資料夾只收絕對路徑（可用 ~/ 開頭）；空的不檢查。資料夾存不存在由伺服器檢查。
function setupConfigDirError(dir) {
  var text = String(dir == null ? '' : dir).trim();
  if (text === '') return '';
  if (/^~([\\/]|$)/.test(text) || text.charAt(0) === '/' || /^[A-Za-z]:[\\/]/.test(text) || /^\\\\/.test(text)) return '';
  return '設定資料夾必須是絕對路徑（可用 ~/ 開頭）';
}

// 有填的設定資料夾（去掉空白）；給送出與確認頁用。
function setupConfigDirEntries(form) {
  var dirs = (form && form.agent_config_dirs) || {};
  var out = {};
  for (var key in dirs) {
    var text = String(dirs[key] == null ? '' : dirs[key]).trim();
    if (text !== '') out[key] = text;
  }
  return out;
}

function validateSetupForm(form) {
  var errors = {};
  var passwordError = setupPasswordError(form.password);
  if (passwordError) errors.password = passwordError;
  var portError = setupPortError(form.port);
  if (portError) errors.port = portError;
  var dbError = setupDBPathError(form.db_path);
  if (dbError) errors.db_path = dbError;
  var dirs = form.agent_config_dirs || {};
  for (var agentType in dirs) {
    var dirError = setupConfigDirError(dirs[agentType]);
    if (dirError) errors['agent_config_dirs.' + agentType] = dirError;
  }
  var mini = form.miniapp || {};
  if (mini.enabled === true) {
    if (String(mini.bot_token == null ? '' : mini.bot_token).trim() === '') {
      errors['miniapp.bot_token'] = '開啟 Mini App 時 bot_token 不可為空';
    }
    var parsed = parseWhitelist(mini.whitelist_text);
    if (parsed.error) errors['miniapp.whitelist_tg_ids'] = parsed.error;
  }
  var mcp = form.mcp || {};
  if (mcp.install === true && setupMcpAgentList(mcp).length === 0) {
    errors['mcp.agents'] = '要安裝 MCP 時至少選一個 agent';
  }
  return { ok: Object.keys(errors).length === 0, errors: errors };
}

function setupPortError(port) {
  var bad = '連接埠必須是 1 到 65535 的整數';
  if (typeof port === 'number') {
    if (Number.isInteger(port) && port >= 1 && port <= 65535) return '';
    return bad;
  }
  if (typeof port === 'string' && /^(0|[1-9][0-9]*)$/.test(port.trim())) {
    var n = Number(port.trim());
    if (n >= 1 && n <= 65535) return '';
  }
  return bad;
}

function setupDBPathError(dbPath) {
  var text = String(dbPath == null ? '' : dbPath).trim();
  if (text === '') return '資料庫路徑不可為空';
  if (text.endsWith('/') || text.endsWith('\\')) return '資料庫路徑請指定檔名，不要以斜線結尾';
  return '';
}

function buildSetupPayload(form) {
  var mini = form.miniapp || {};
  var payload = {
    password: form.password,
    port: setupPortNumber(form.port),
    db_path: String(form.db_path == null ? '' : form.db_path).trim(),
    allow_lan: form.allow_lan === true,
    miniapp: { enabled: false },
    mcp: { install: false, agents: [] },
  };
  var dirs = setupConfigDirEntries(form);
  if (Object.keys(dirs).length > 0) payload.agent_config_dirs = dirs;
  var mcp = form.mcp || {};
  if (mcp.install === true) {
    payload.mcp = { install: true, agents: setupMcpAgentList(mcp) };
  }
  if (mini.enabled === true) {
    var parsed = parseWhitelist(mini.whitelist_text);
    payload.miniapp = {
      enabled: true,
      bot_token: String(mini.bot_token == null ? '' : mini.bot_token).trim(),
      whitelist_tg_ids: parsed.ids,
    };
  }
  return payload;
}

function setupPortNumber(port) {
  if (typeof port === 'number') return port;
  if (typeof port === 'string') return Number(port.trim());
  return Number(port);
}

function readSetupToken(search) {
  var q = String(search == null ? '' : search);
  if (q.charAt(0) === '?') q = q.slice(1);
  if (q === '') return '';
  var parts = q.split('&');
  for (var i = 0; i < parts.length; i++) {
    var eq = parts[i].indexOf('=');
    var key = eq < 0 ? parts[i] : parts[i].slice(0, eq);
    if (key !== 'setup') continue;
    var token = eq < 0 ? '' : parts[i].slice(eq + 1);
    if (/^[0-9a-f]{64}$/.test(token)) return token;
    return '';
  }
  return '';
}

function stripSetupToken(href) {
  var raw = String(href == null ? '' : href);
  var hash = '';
  var hashAt = raw.indexOf('#');
  if (hashAt >= 0) {
    hash = raw.slice(hashAt);
    raw = raw.slice(0, hashAt);
  }
  var qAt = raw.indexOf('?');
  if (qAt < 0) return raw + hash;
  var kept = [];
  var parts = raw.slice(qAt + 1).split('&');
  for (var i = 0; i < parts.length; i++) {
    if (parts[i] === '') continue;
    var eq = parts[i].indexOf('=');
    var key = eq < 0 ? parts[i] : parts[i].slice(0, eq);
    if (key === 'setup') continue;
    kept.push(parts[i]);
  }
  if (kept.length === 0) return raw.slice(0, qAt) + hash;
  return raw.slice(0, qAt) + '?' + kept.join('&') + hash;
}

function shouldShowSetup(status) {
  return !!status && status.needs_setup === true;
}

// 狀態還沒回來時是 pending，不掛正常 App。查詢失敗不是首次設定，也不要空白。
function setupBootView(state) {
  if (!state || state.pending) return 'pending';
  if (state.error) return 'error';
  if (shouldShowSetup(state.status)) return 'wizard';
  if (state.status && state.status.needs_setup === false) return 'app';
  return 'error';
}

function setupTokenHint(token) {
  if (token) return '';
  return '請在這台電腦開啟啟動時印出的設定網址（網址裡有一次性憑證）。沒有憑證就不能儲存。';
}

function setupCliAdvisory(tools) {
  var list = Array.isArray(tools) ? tools : [];
  var any = false;
  for (var i = 0; i < list.length; i++) {
    if (list[i] && list[i].found) any = true;
  }
  return {
    blockSave: false,
    recommend: !any,
    message: any ? '' : '這台電腦還沒找到代理程式。仍可先完成設定；建立對話前建議至少安裝一個。',
  };
}

// 歡迎頁能不能往下：只看有填的設定資料夾格式。
function setupWelcomeReady(form) {
  var errors = validateSetupForm(form).errors;
  for (var key in errors) {
    if (key.indexOf('agent_config_dirs.') === 0) return false;
  }
  return true;
}

function setupAccountReady(form) {
  return setupPasswordError(form.password) === '' && setupPortError(form.port) === '' && setupDBPathError(form.db_path) === '';
}

function setupCanSave(form) {
  return validateSetupForm(form).ok === true;
}

function setupApplyGeneratedPassword(form) {
  var next = {};
  for (var key in form) next[key] = form[key];
  next.password = generateSetupPassword();
  return next;
}

function setupSaveOutcome(status, body) {
  var data = body || {};
  var mcp = Array.isArray(data.mcp) ? data.mcp : [];
  if (status === 200 && data.applied === 'switched') return { kind: 'switched', url: data.url || '/', mcp: mcp, resend: false };
  if (status === 200 && data.applied === 'restart_required') return { kind: 'restart', url: data.url || '', mcp: mcp, resend: false };
  if (status === 500 && data.code === 'start_failed') {
    return { kind: 'start_failed', error: data.error || '', resend: false };
  }
  if (status === 400) return { kind: 'invalid', field: data.field || '', error: data.error || '' };
  if (status === 403) return { kind: 'forbidden', error: data.error || '' };
  if (status === 409) return { kind: 'exists', error: data.error || '設定檔已存在', resend: false };
  if (status === 500) return { kind: 'write_failed', error: data.error || '', resend: true };
  return { kind: 'error', error: data.error || '儲存失敗', resend: true };
}

function setupWizardSteps() {
  return ['welcome', 'account', 'miniapp', 'mcp', 'review'];
}

// ---- 「安裝 miniapp MCP」步驟 ----

// setupMcpAgentList 回傳去重後、依勾選順序的 agent 清單。
function setupMcpAgentList(mcp) {
  var list = mcp && Array.isArray(mcp.agents) ? mcp.agents : [];
  var out = [];
  for (var i = 0; i < list.length; i++) {
    if (typeof list[i] === 'string' && list[i] !== '' && out.indexOf(list[i]) < 0) out.push(list[i]);
  }
  return out;
}

// setupMcpDefaultAgents：第一次打開安裝時，預先勾選本機找得到 CLI、設定檔也讀得懂的 agent。
function setupMcpDefaultAgents(targets, tools, form) {
  var found = {};
  var t = Array.isArray(tools) ? tools : [];
  for (var i = 0; i < t.length; i++) {
    if (t[i] && t[i].found) found[t[i].agent_type] = true;
  }
  var out = [];
  var rows = Array.isArray(targets) ? targets : [];
  for (var j = 0; j < rows.length; j++) {
    var row = rows[j];
    if (row && found[row.agent] && !setupMcpTargetView(row, form).error) out.push(row.agent);
  }
  return out;
}

// setupMcpSetInstall 切換「安裝 MCP」。打開時若還沒選過 agent，就帶入預設勾選。
function setupMcpSetInstall(form, install, targets, tools) {
  var mcp = form.mcp || { install: false, agents: [] };
  var agents = setupMcpAgentList(mcp);
  if (install && agents.length === 0) agents = setupMcpDefaultAgents(targets, tools, form);
  var next = {};
  for (var key in form) next[key] = form[key];
  next.mcp = { install: install === true, agents: agents };
  return next;
}

// setupMcpToggleAgent 勾選或取消一個 agent，保持清單順序與 targets 一致。
function setupMcpToggleAgent(form, agent, checked, targets) {
  var mcp = form.mcp || { install: false, agents: [] };
  var chosen = {};
  var current = setupMcpAgentList(mcp);
  for (var i = 0; i < current.length; i++) chosen[current[i]] = true;
  if (checked) chosen[agent] = true; else delete chosen[agent];
  var agents = [];
  var rows = Array.isArray(targets) ? targets : [];
  for (var j = 0; j < rows.length; j++) {
    if (rows[j] && chosen[rows[j].agent]) { agents.push(rows[j].agent); delete chosen[rows[j].agent]; }
  }
  for (var k in chosen) agents.push(k);
  var next = {};
  for (var key in form) next[key] = form[key];
  next.mcp = { install: mcp.install === true, agents: agents };
  return next;
}

// setupMcpTargetView：第一頁指定了 Claude／Codex 設定資料夾時，MCP 會裝到那裡，
// 所以顯示的路徑跟著換；「已經有 miniapp」與檔案錯誤是舊位置的資訊，換了位置就不顯示。
var SETUP_MCP_CONFIG_FILE = { claude: '.claude.json', codex: 'config.toml' };
function setupMcpTargetView(row, form) {
  var r = row || {};
  var file = SETUP_MCP_CONFIG_FILE[r.agent];
  var dir = file ? setupConfigDirEntries(form)[r.agent] : '';
  if (!dir) return { path: r.path || '', installed: !!r.installed, error: r.error || '', picked: false };
  var sep = dir.indexOf('\\') >= 0 && dir.indexOf('/') < 0 ? '\\' : '/';
  var trimmed = dir.replace(/[\\/]+$/, '');
  return { path: (trimmed === '' ? dir : trimmed) + sep + file, installed: false, error: '', picked: true };
}

// setupMcpLabels 把 agent 代號換成顯示名稱，給總覽頁用。
function setupMcpLabels(agents, targets) {
  var names = {};
  var rows = Array.isArray(targets) ? targets : [];
  for (var i = 0; i < rows.length; i++) if (rows[i]) names[rows[i].agent] = rows[i].label || rows[i].agent;
  var out = [];
  var list = Array.isArray(agents) ? agents : [];
  for (var j = 0; j < list.length; j++) out.push(names[list[j]] || list[j]);
  return out;
}

// setupMcpOutcomeText 把安裝結果整理成一行一個 agent 的文字。
function setupMcpOutcomeText(result) {
  var r = result || {};
  var name = r.label || r.agent || '';
  if (r.ok) return name + '：已' + (r.replaced ? '更新' : '安裝') + '（' + (r.path || '') + '）';
  return name + '：沒有安裝，' + (r.error || '原因不明');
}
