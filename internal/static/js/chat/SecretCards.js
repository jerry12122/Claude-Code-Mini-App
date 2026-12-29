// 臨時密文傳輸的兩張卡片：輸入密碼卡與指令核准卡。
// 密文只存在這個元件的 state，送出前就用 encryptSecret 加密，送出後立刻清掉；不寫入任何 storage。

const SECRET_TTL_CHOICES = [
  { seconds: 60, label: '1 分鐘' }, { seconds: 300, label: '5 分鐘' }, { seconds: 900, label: '15 分鐘' },
  { seconds: 3600, label: '1 小時' }, { seconds: 14400, label: '4 小時' },
];

function SecretPromptCard({ prompt, error, connected, send }) {
  const titleId = React.useId();
  const mode = secretMode();
  const defaultTtl = prompt.default_ttl_seconds > 0 ? prompt.default_ttl_seconds : 300;
  const choices = SECRET_TTL_CHOICES.some((c) => c.seconds === defaultTtl)
    ? SECRET_TTL_CHOICES : [...SECRET_TTL_CHOICES, { seconds: defaultTtl, label: `${Math.round(defaultTtl / 60)} 分鐘` }];
  const [value, setValue] = useState('');
  const [show, setShow] = useState(false);
  const [ttl, setTtl] = useState(defaultTtl);
  // 預設只用一次：多數情況只需要給一次，要重複用的人自己取消勾選。
  const [singleUse, setSingleUse] = useState(true);
  const [confirmed, setConfirmed] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [localError, setLocalError] = useState('');
  const remoteError = error && error.id === prompt.prompt_id ? error.message : '';
  // 伺服器拒絕（例如解密失敗）後解除送出中狀態；密文已清掉，使用者需重新輸入。
  useEffect(() => { if (remoteError) setSubmitting(false); }, [error]);
  // 斷線時不留著輸入中的密文。
  useEffect(() => { if (!connected) { setValue(''); setSubmitting(false); } }, [connected]);
  const degraded = mode === 'degraded';
  const canSubmit = connected && !submitting && value !== '' && (!degraded || confirmed);
  const submit = (event) => {
    event.preventDefault();
    if (!canSubmit) return;
    setLocalError('');
    let enc;
    try { enc = encryptSecret(prompt.server_public_key, value); }
    catch (err) { setLocalError(err.message || '加密失敗'); return; }
    if (send({ type: 'secret_submit', prompt_id: prompt.prompt_id, ...enc, ttl_seconds: ttl, single_use: singleUse })) {
      setValue(''); setShow(false); setSubmitting(true);
    } else setLocalError('連線中斷，請重連後再送出');
  };
  const cancel = () => { send({ type: 'secret_cancel', prompt_id: prompt.prompt_id }); };
  return (
    <form onSubmit={submit} aria-labelledby={titleId} className="ra-enter-up rounded-xl border border-amber-700 bg-amber-950/30 px-4 py-3 text-sm">
      <div id={titleId} className="text-amber-300 font-semibold mb-1">🔐 需要你提供密碼或 token</div>
      <div className="text-gray-100 whitespace-pre-wrap break-words">{prompt.description || prompt.secret_id}</div>
      <div className="text-xs text-gray-400 mb-2">
        名稱 <code>{prompt.secret_id}</code>
        {prompt.requester_session_id && <>　請求者會話（自報）<code>{prompt.requester_session_id}</code></>}
      </div>
      {degraded ? (
        <div role="note" className="rounded border border-red-700 bg-red-950/40 p-2 mb-2 text-xs text-red-200">
          <div className="font-semibold">降級模式：不防主動攻擊</div>
          目前不是 HTTPS 也不是 localhost。內容仍會加密，能擋住被動偷看；但公鑰與這個頁面的程式碼都沒有被驗證，
          在你與伺服器之間的人若能竄改頁面，就能拿到你輸入的內容。建議改用 HTTPS 或 localhost。
          <label className="flex items-center gap-2 mt-2 min-h-11">
            <input type="checkbox" checked={confirmed} onChange={(e) => setConfirmed(e.target.checked)} />
            <span>我了解風險，仍要送出</span>
          </label>
        </div>
      ) : (
        <div className="text-xs text-emerald-300 mb-2">完整模式：已用一次性金鑰加密，只有伺服器的記憶體能解開。</div>
      )}
      <div className="flex gap-2">
        <input type={show ? 'text' : 'password'} value={value} onChange={(e) => setValue(e.target.value)}
          aria-label="密碼或 token" autoComplete="off" autoCapitalize="none" spellCheck={false} maxLength={16000}
          disabled={!connected || submitting}
          className="flex-1 min-w-0 rounded bg-gray-900 border border-gray-600 p-2 text-gray-100" />
        <button type="button" onClick={() => setShow((v) => !v)} aria-pressed={show}
          className="min-h-11 px-3 rounded-lg bg-gray-700 hover:bg-gray-600 text-gray-100">{show ? '隱藏' : '顯示'}</button>
      </div>
      <div className="flex flex-wrap items-center gap-3 mt-2">
        <label className="flex items-center gap-2 text-xs text-gray-300">存活時間
          <select value={ttl} onChange={(e) => setTtl(Number(e.target.value))} disabled={submitting}
            className="rounded bg-gray-900 border border-gray-600 p-1 text-gray-100">
            {choices.map((c) => <option key={c.seconds} value={c.seconds}>{c.label}</option>)}
          </select>
        </label>
        <label className="flex items-center gap-2 text-xs text-gray-300 min-h-11">
          <input type="checkbox" checked={singleUse} onChange={(e) => setSingleUse(e.target.checked)} disabled={submitting} />
          只用一次
        </label>
      </div>
      {(remoteError || localError) && <div role="alert" className="text-red-300 mt-2">{remoteError || localError}</div>}
      <div className="flex gap-2 mt-3">
        <button type="submit" disabled={!canSubmit}
          className="min-h-11 px-3 py-2 bg-amber-700 hover:bg-amber-600 text-white rounded-lg disabled:opacity-40">
          {submitting ? '送出中…' : '加密送出'}
        </button>
        <button type="button" onClick={cancel} disabled={!connected}
          className="min-h-11 px-3 py-2 bg-gray-700 hover:bg-gray-600 text-gray-100 rounded-lg disabled:opacity-40">取消</button>
      </div>
    </form>
  );
}

function CommandApprovalCard({ approval, error, connected, send }) {
  const titleId = React.useId();
  const [sent, setSent] = useState(false);
  const remoteError = error && error.id === approval.approval_id ? error.message : '';
  useEffect(() => { if (remoteError) setSent(false); }, [error]);
  const decide = (allow, remember = false) => {
    if (sent || !connected) return;
    if (send({ type: 'command_approval_decision', approval_id: approval.approval_id, allow, remember })) setSent(true);
  };
  const injection = approval.injection === 'stdin' ? '從標準輸入餵入' : `放進環境變數 ${String(approval.injection || '').replace(/^env:/, '')}`;
  return (
    <div role="group" aria-labelledby={titleId} className="ra-enter-up rounded-xl border border-amber-700 bg-amber-950/30 px-4 py-3 text-sm">
      <div id={titleId} className="text-amber-300 font-semibold mb-2">⚠️ 要用密碼執行這個指令嗎？</div>
      <ReviewNote review={approval.review} />
      {!approval.review?.summary && approval.purpose && <div className="mb-1 text-gray-100 break-words">AI 的說明：{approval.purpose}</div>}
      <RawAction review={approval.review}>
      <div className="text-xs text-gray-400">密文 <code>{approval.secret_id}</code>，{injection}</div>
      <pre className="mt-2 rounded bg-gray-900 p-2 text-xs whitespace-pre-wrap break-all text-gray-100">
        {[approval.executable, ...(approval.args || [])].map((a) => JSON.stringify(a)).join(' ')}
      </pre>
      {approval.work_dir && <div className="text-xs text-gray-400 mt-1">工作目錄 <code className="break-all">{approval.work_dir}</code></div>}
      <div className="text-xs text-gray-400 mt-1">說明是 AI 寫的，可能有錯，請以指令為準。逾時視為拒絕。</div>
      </RawAction>
      {approval.remember && (
        <div className="text-xs text-gray-200 mt-2 break-words">「之後不再問」會放行（到這份密文失效為止）：<strong>{approval.remember}</strong></div>
      )}
      {remoteError && <div role="alert" className="text-red-300 mt-2">{remoteError}</div>}
      <div className="flex flex-wrap gap-2 mt-3">
        {approval.remember && (
          <button type="button" onClick={() => decide(true, true)} disabled={sent || !connected}
            className="min-h-11 px-3 py-2 bg-amber-700 hover:bg-amber-600 text-white rounded-lg disabled:opacity-40">核准，之後不再問</button>
        )}
        <button type="button" onClick={() => decide(true)} disabled={sent || !connected}
          className={`min-h-11 px-3 py-2 rounded-lg disabled:opacity-40 ${approval.remember ? 'bg-gray-700 hover:bg-gray-600 text-gray-100' : 'bg-amber-700 hover:bg-amber-600 text-white'}`}>核准一次</button>
        <button type="button" onClick={() => decide(false)} disabled={sent || !connected}
          className="min-h-11 px-3 py-2 bg-gray-700 hover:bg-gray-600 text-gray-100 rounded-lg disabled:opacity-40">拒絕</button>
      </div>
    </div>
  );
}

/** 聊天頁底部的密文卡片區；訪客收不到這些訊息，所以沒有卡片時什麼都不畫。 */
function SecretCards({ socket }) {
  const { secretState, connected, send } = socket;
  if (!secretState || (!secretState.prompts.length && !secretState.approvals.length)) return null;
  return (
    <div className="space-y-3">
      {secretState.prompts.map((p) => (
        <SecretPromptCard key={p.prompt_id} prompt={p} error={secretState.error} connected={connected} send={send} />
      ))}
      {secretState.approvals.map((a) => (
        <CommandApprovalCard key={a.approval_id} approval={a} error={secretState.error} connected={connected} send={send} />
      ))}
    </div>
  );
}
