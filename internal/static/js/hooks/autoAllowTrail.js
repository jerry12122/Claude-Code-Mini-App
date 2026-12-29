// 自動允許紀錄的摘要與展開文字。不含 JSX，給 ChatView 的收合列使用。

const autoAllowOpen = new Map();

function autoAllowFirstLine(text) {
  const lines = String(text || '').split(/\r?\n/);
  for (const line of lines) {
    const trimmed = line.trim();
    if (trimmed) return trimmed;
  }
  return '';
}

function autoAllowToolHint(item) {
  if (!item) return '';
  if (item.tool === 'Bash' || item.tool === 'PowerShell') return autoAllowFirstLine(item.content);
  const raw = String(item.content || '').trim();
  if (!raw) return '';
  try {
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed === 'object') {
      for (const key of ['file_path', 'path', 'url']) {
        if (typeof parsed[key] === 'string' && parsed[key].trim()) return parsed[key].trim();
      }
    }
  } catch (_) {}
  return '';
}

function autoAllowSummary(items) {
  const list = Array.isArray(items) ? items : [];
  if (list.length === 0) return '';
  if (list.length > 1) return `已自動允許 ${list.length} 次`;
  const item = list[0] || {};
  const tool = item.tool || '';
  const hint = autoAllowToolHint(item);
  return hint ? `已自動允許 · ${tool} · ${hint}` : `已自動允許 · ${tool}`;
}

function autoAllowOpenKey(messageId) {
  return messageId == null ? '' : String(messageId);
}

function isAutoAllowOpen(messageId) {
  const key = autoAllowOpenKey(messageId);
  return key !== '' && autoAllowOpen.get(key) === true;
}

function setAutoAllowOpen(messageId, open) {
  const key = autoAllowOpenKey(messageId);
  if (!key) return;
  if (open) autoAllowOpen.set(key, true);
  else autoAllowOpen.delete(key);
}

function autoAllowRecordFromEvent(msg) {
  if (msg && msg.auto_allow && typeof msg.auto_allow === 'object') return msg.auto_allow;
  return null;
}

function autoAllowCountsFromMessages(messages) {
  const counts = new Map();
  for (const m of Array.isArray(messages) ? messages : []) {
    if (!m || m.id == null) continue;
    const n = Array.isArray(m.autoAllows) ? m.autoAllows.length
      : (Array.isArray(m.auto_allows) ? m.auto_allows.length : 0);
    if (n > 0) counts.set(m.id, n);
  }
  return counts;
}

function mergeAutoAllowCounts(counts, messages) {
  const next = counts instanceof Map ? counts : new Map();
  for (const [id, n] of autoAllowCountsFromMessages(messages)) next.set(id, n);
  return next;
}

// 用同步更新的筆數判斷有沒有漏，不看要等 render 才更新的畫面狀態。
function acceptAutoAllowCount(counts, msg) {
  const rec = autoAllowRecordFromEvent(msg);
  const count = Number(msg && msg.auto_allow_count) || 0;
  const id = msg && msg.id;
  if (!rec || count < 1 || id == null) return { ok: false, duplicate: false };
  const current = counts.get(id) || 0;
  if (count === current) return { ok: true, duplicate: true };
  if (count !== current + 1) return { ok: false, duplicate: false };
  counts.set(id, count);
  return { ok: true, duplicate: false };
}

function applyAutoAllowEvent(messages, msg) {
  const list = Array.isArray(messages) ? messages : [];
  const rec = autoAllowRecordFromEvent(msg);
  const count = Number(msg && msg.auto_allow_count) || 0;
  const id = msg && msg.id;
  if (!rec || count < 1) return { messages: list, needSync: true };
  let idx = -1;
  if (id != null) idx = list.findIndex((m) => m.id != null && m.id === id);
  if (idx < 0) {
    const last = list[list.length - 1];
    // 只退回還沒有 ID、而且正在串流的那一則；插話後最後是使用者訊息時不可猜前一則。
    if (last && last.role === 'claude' && last.id == null && last.streaming) idx = list.length - 1;
  }
  if (idx < 0) {
    if (count !== 1) return { messages: list, needSync: true };
    return {
      messages: [...list, {
        role: 'claude', content: '', html: null, streaming: true, status: 'pending',
        createdAt: new Date().toISOString(), autoAllows: [rec], id: id != null ? id : null,
      }],
      needSync: false,
    };
  }
  const current = Array.isArray(list[idx].autoAllows) ? list[idx].autoAllows : [];
  if (count === current.length) return { messages: list, needSync: false };
  if (count !== current.length + 1) return { messages: list, needSync: true };
  const copy = [...list];
  copy[idx] = {
    ...copy[idx],
    autoAllows: [...current, rec],
    id: copy[idx].id != null ? copy[idx].id : id,
  };
  return { messages: copy, needSync: false };
}
