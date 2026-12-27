// 外掛面板的純狀態：只留目前會話最近一則已送出訊息的結果。沒送出過訊息時是 null。

/** 送出新訊息：清掉上一則的結果。重試同一則（同一個 request_id）時保留，外掛不會再跑一次。 */
function pluginSent(state, sessionId, requestId) {
  if (state && state.requestId === requestId) return state;
  return { sessionId, requestId, items: [] };
}

function pluginReduce(state, msg) {
  if (!state || msg.request_id !== state.requestId) return state;
  return { ...state, items: [...state.items, { name: msg.value, content: msg.content }] };
}

function pluginDismiss(state) {
  return state && { ...state, items: [] };
}

function pluginItems(state, sessionId) {
  return state && state.sessionId === sessionId ? state.items : [];
}

/**
 * 把外掛的純文字切成段落與條列，只供排版。
 * 條列是「• 」或「- 」開頭的行，可帶短標籤（「• 文法：…」）；緊接在條列上方的單行文字當成重點（lead）。
 */
function pluginBlocks(content) {
  const blocks = [];
  for (const line of String(content || '').split(/\r?\n/)) {
    const bullet = /^\s*[•-]\s+(.+)$/.exec(line);
    const last = blocks[blocks.length - 1];
    if (bullet) {
      const labelled = /^([^\s：:]{1,8})(?:：\s*|:\s+)(.+)$/.exec(bullet[1]);
      const row = labelled ? { label: labelled[1], text: labelled[2] } : { label: '', text: bullet[1] };
      if (last?.rows) last.rows.push(row);
      else {
        if (last) last.lead = !last.text.trim().includes('\n');
        blocks.push({ rows: [row] });
      }
    } else if (last && !last.rows) last.text += `\n${line}`;
    else if (line.trim()) blocks.push({ text: line, lead: false });
  }
  for (const b of blocks) if (b.text) b.text = b.text.trim();
  return blocks;
}
