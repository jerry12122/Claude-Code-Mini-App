// 回覆選項：agent 回覆最後的 ```miniapp-options 區塊（規則與注入見 internal/ws/reply_options.go）。
// 一行一個選項；畫面不顯示區塊本身（agentMarkdown），聊天頁把選項畫成按鈕，點了原文送出。
// 區塊要在回覆最後（後面只剩空白）才算；寫在中間就照一般程式碼顯示。
// 保底：agent 沒附區塊、但回覆最後一句是是非問句時，補「好／先不要」（伺服器說這個會話可以補才補）。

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

/** 保底選項：agent 漏附區塊、最後一句又是是非問句時補上。 */
const REPLY_FALLBACK_OPTIONS = ['好', '先不要'];
/** 最後一句有這些字就是要使用者描述或從做法裡挑，「好／先不要」答不了，不補。 */
const REPLY_OPEN_QUESTION_RE = /什麼|甚麼|哪|怎麼|怎樣|如何|為什麼|為何|多少|誰|還是|或是|或者|\b(?:what|which|how|why|where|when|who|or)\b/i;

/** 回覆最後一段的最後一句是不是是非問句。只看最後一段文字；最後是程式碼、清單或表格都不算，行內程式碼裡的問號也不算。 */
function endsWithYesNoQuestion(text) {
  const source = String(text || '').replace(/\r\n|\r/g, '\n');
  if (!source.trim() || typeof marked === 'undefined' || !marked.lexer) return false;
  const tokens = marked.lexer(source);
  let at = tokens.length - 1;
  while (at >= 0 && tokens[at].type === 'space') at--;
  const last = tokens[at];
  if (!last || last.type !== 'paragraph') return false;
  const plain = String(last.text || '')
    .replace(/(`+)[\s\S]*?\1/g, ' ')
    .replace(/[*_~]+/g, '')
    .replace(/[\s)\]）」』"'”’]+$/, '');
  if (!/[?？]$/.test(plain)) return false;
  const head = plain.replace(/[?？]+$/, '');
  const cut = Math.max(...['。', '！', '!', '？', '?', '\n', '. '].map(mark => head.lastIndexOf(mark)));
  const sentence = head.slice(cut + 1).trim();
  return sentence !== '' && !REPLY_OPEN_QUESTION_RE.test(sentence);
}

/** 這則回覆要畫的按鈕：agent 附的選項優先；有區塊（即使是空的）就不補；fallback 開著且最後一句是是非問句才補「好／先不要」。 */
function replyButtonsFor(text, { fallback = false } = {}) {
  const parsed = splitReplyOptions(text);
  if (parsed) return parsed.closed ? parsed.options : [];
  return fallback && endsWithYesNoQuestion(text) ? [...REPLY_FALLBACK_OPTIONS] : [];
}
