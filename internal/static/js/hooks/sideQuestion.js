// 側問（/btw）的純狀態：一次只有一則，答案只留在畫面上。沒在側問時是 null。

/** 是側問指令就回傳問題（可能是空字串），不是就回 null。 */
function sideCommand(text) {
  const m = /^\s*\/btw(?:\s+([\s\S]*))?$/i.exec(String(text || ''));
  return m ? (m[1] || '').trim() : null;
}

/** 這時不能側問的原因；可以就回空字串。 */
function sideRejectCopy(question, { supported, isGuest }) {
  if (isGuest) return '分享連線不能側問';
  if (!supported) return '這個 agent 不支援側問';
  return question ? '' : '請在 /btw 後面輸入問題';
}

function sideStart(sessionId, requestId, question) {
  return { sessionId, requestId, question, status: 'pending', text: '' };
}

/** 收到 side_answer；不是目前這一則就忽略。 */
function sideReduce(state, msg) {
  if (!state || state.status !== 'pending' || msg.request_id !== state.requestId) return state;
  return { ...state, status: msg.code ? 'error' : 'done', text: msg.content || '' };
}

/** 斷線：伺服器已經停掉這則側問，不會再有答案。 */
function sideDisconnected(state) {
  if (!state || state.status !== 'pending') return state;
  return { ...state, status: 'error', text: '連線中斷，側問已停止，請重新提問' };
}
