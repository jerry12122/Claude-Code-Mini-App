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
  if (item.tool === 'Bash') return autoAllowFirstLine(item.content);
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

function applyAutoAllowEvent(messages, msg) {
  const list = Array.isArray(messages) ? messages : [];
  const items = Array.isArray(msg && msg.auto_allows) ? msg.auto_allows : [];
  const id = msg && msg.id;
  let idx = -1;
  if (id != null) idx = list.findIndex((m) => m.id != null && m.id === id);
  if (idx < 0) {
    for (let i = list.length - 1; i >= 0; i--) {
      if (list[i].role === 'claude') {
        idx = i;
        break;
      }
    }
  }
  if (idx < 0) {
    return [...list, {
      role: 'claude', content: '', html: null, streaming: true, status: 'pending',
      createdAt: new Date().toISOString(), autoAllows: items, id: id != null ? id : null,
    }];
  }
  const copy = [...list];
  copy[idx] = { ...copy[idx], autoAllows: items, id: copy[idx].id != null ? copy[idx].id : id };
  return copy;
}
