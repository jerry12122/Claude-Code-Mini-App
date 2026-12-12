// 臨時密文傳輸的畫面狀態：待處理的輸入卡與指令核准卡。純函式，無 React。
// 這份狀態只含伺服器送來的提示資料（公鑰、描述、指令），絕不含使用者輸入的密文。

const EMPTY_SECRET_STATE = { prompts: [], approvals: [], error: null };

const SECRET_MSG_TYPES = ['secret_prompt', 'secret_prompt_done', 'command_approval', 'command_approval_done', 'secret_error'];

function isSecretMsg(type) {
  return SECRET_MSG_TYPES.includes(type) || type === 'sync';
}

/** sync 代表重新連線或載入 session：清空舊卡，伺服器緊接著會重送仍待處理的提示。 */
function secretReduce(state, msg) {
  const upsert = (list, key, item) => [...list.filter((x) => x[key] !== item[key]), item];
  switch (msg.type) {
    case 'sync':
      return state.prompts.length || state.approvals.length || state.error ? EMPTY_SECRET_STATE : state;
    case 'secret_prompt':
      return { ...state, prompts: upsert(state.prompts, 'prompt_id', msg.secret_prompt) };
    case 'secret_prompt_done':
      return { ...state, prompts: state.prompts.filter((p) => p.prompt_id !== msg.secret_prompt.prompt_id) };
    case 'command_approval':
      return { ...state, approvals: upsert(state.approvals, 'approval_id', msg.approval) };
    case 'command_approval_done':
      return { ...state, approvals: state.approvals.filter((a) => a.approval_id !== msg.approval.approval_id) };
    case 'secret_error': {
      const id = msg.secret_prompt?.prompt_id || msg.approval?.approval_id || '';
      return { ...state, error: { id, message: msg.content || '操作失敗' } };
    }
    default:
      return state;
  }
}
