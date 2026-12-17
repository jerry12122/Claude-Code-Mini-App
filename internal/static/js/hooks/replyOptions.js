// 回覆選項：agent 回覆最後的 ```miniapp-options 區塊（規則與注入見 internal/ws/reply_options.go）。
// 一行一個選項；畫面不顯示區塊本身（agentMarkdown），聊天頁把選項畫成按鈕，點了原文送出。
// 區塊要在回覆最後（後面只剩空白）才算；寫在中間就照一般程式碼顯示。

const REPLY_OPTIONS_LANG = 'miniapp-options';
const REPLY_OPTIONS_MAX = 6;
const REPLY_OPTION_MAX_CHARS = 200;

/** 拆出回覆結尾的選項區塊：{ body, options, closed }；沒有區塊回 null。closed＝圍欄已收尾（串流中可能還沒）。 */
function splitReplyOptions(text) {
  const source = String(text || '').replace(/\r\n|\r/g, '\n');
  if (!source.includes(REPLY_OPTIONS_LANG) || typeof marked === 'undefined' || !marked.lexer) return null;
  const tokens = marked.lexer(source);
  let at = tokens.length - 1;
  while (at >= 0 && tokens[at].type === 'space') at--;
  const block = tokens[at];
  if (!block || block.type !== 'code' || String(block.lang || '').trim().split(/\s+/)[0] !== REPLY_OPTIONS_LANG) return null;
  const fence = (/^ {0,3}(`{3,}|~{3,})/.exec(block.raw) || [])[1] || '```';
  const closed = new RegExp(`\\n {0,3}${fence[0] === '`' ? '`' : '~'}{${fence.length},}[ \\t]*\\n?$`).test(block.raw);
  const seen = new Set();
  const options = [];
  for (const line of String(block.text || '').split('\n')) {
    const label = line.trim().replace(/^(?:[-*+•]|\d{1,2}[.)])\s+/, '').trim();
    if (!label || label.length > REPLY_OPTION_MAX_CHARS || seen.has(label)) continue;
    seen.add(label);
    options.push(label);
    if (options.length === REPLY_OPTIONS_MAX) break;
  }
  const body = tokens.slice(0, at).map(t => t.raw).join('').trimEnd();
  return { body, options, closed };
}

/** 已收尾區塊裡的選項；沒有就回空陣列。 */
function replyOptionsFromText(text) {
  const parsed = splitReplyOptions(text);
  return parsed && parsed.closed ? parsed.options : [];
}

/** 複製、轉發與長按選單用的正文：去掉結尾選項區塊。 */
function stripReplyOptions(text) {
  const parsed = splitReplyOptions(text);
  return parsed ? parsed.body : text;
}

/** agent 回覆的 Markdown：結尾選項區塊不顯示（串流中未封閉時也先藏起來），由聊天頁畫成按鈕。 */
function agentMarkdown(text, options) {
  return parseMarkdown(stripReplyOptions(text), options);
}
