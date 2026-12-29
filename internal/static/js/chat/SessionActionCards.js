function QuestionCard({ question, error, canAct, connected, send }) {
  const titleId = React.useId();
  const [answers, setAnswers] = useState(() => question.questions.map(() => ({ selected: [], text: '' })));
  const [submitting, setSubmitting] = useState(false);
  const [localError, setLocalError] = useState('');
  const lock = useRef(false);
  const remoteError = error?.request_id === question.request_id ? error.message : '';
  useEffect(() => { lock.current = false; setSubmitting(false); }, [error, connected, question]);
  useEffect(() => {
    if (!connected) setAnswers(prev => prev.map((answer, i) => question.questions[i].isSecret ? { selected: [], text: '' } : answer));
  }, [connected, question]);
  const update = (i, value) => setAnswers(prev => prev.map((answer, n) => n === i ? value : answer));
  const complete = answers.every(a => a.selected.length > 0 || a.text.trim());
  const disabled = !canAct || !connected || submitting;
  const submit = (event) => {
    event.preventDefault();
    if (disabled || !complete || lock.current) return;
    lock.current = true;
    setLocalError('');
    const payload = question.native
      ? answers.map((answer, i) => ({ ...answer, question_id: question.questions[i].question_id }))
      : answers;
    if (send({ type: 'question_answer', request_id: question.request_id, answers: payload })) setSubmitting(true);
    else { lock.current = false; setLocalError('連線中斷，請重連後再送出'); }
  };
  return (
    <form onSubmit={submit} aria-labelledby={titleId} className="ra-ask-card ra-enter-up">
      <h3 id={titleId} className="ra-ask-title"><RaIcon name="info" className="w-[18px] h-[18px]" />需要你的回答</h3>
      {question.questions.map((q, i) => (
        <fieldset key={q.question_id || i} disabled={disabled} className="min-w-0">
          <legend className="font-medium text-ra-t1 mb-2 whitespace-pre-wrap break-words">{q.question} {q.options && <span className="text-xs text-ra-t3">（{q.multiSelect ? '可複選' : '單選'}）</span>}</legend>
          {q.options?.map((option, n) => (
            <label key={n} htmlFor={`${titleId}-${i}-${n}`} className="flex min-h-11 items-start gap-2 p-2 rounded hover:bg-ra-raised cursor-pointer">
              <input id={`${titleId}-${i}-${n}`} type={q.multiSelect ? 'checkbox' : 'radio'} name={`${titleId}-${i}`}
                checked={answers[i].selected.includes(option.label)} className="mt-1"
                onChange={event => update(i, { text: q.multiSelect ? answers[i].text : '', selected: q.multiSelect
                  ? event.target.checked ? [...answers[i].selected, option.label] : answers[i].selected.filter(v => v !== option.label)
                  : [option.label] })} />
              <span className="min-w-0 break-words"><span className="text-ra-t1">{option.label}</span>
                {option.description && <span className="block text-xs text-ra-t3 whitespace-pre-wrap">{option.description}</span>}
                {option.preview && <pre className="mt-1 text-xs whitespace-pre-wrap break-words">{option.preview}</pre>}
              </span>
            </label>
          ))}
          {(!question.native || !q.options || q.isOther) && (() => {
            const id = `${titleId}-answer-${i}`;
            const props = {
              id, value: answers[i].text, maxLength: 16000, required: !q.options,
              onChange: event => update(i, { selected: q.multiSelect ? answers[i].selected : [], text: event.target.value }),
              className: "block mt-1 w-full rounded-lg bg-ra-bg border border-ra-line-strong p-2 text-sm text-ra-t1",
            };
            return <>
              <label htmlFor={id} className="block mt-2 text-xs text-ra-t3">
                {q.isSecret ? (q.options ? '其他機密回答' : '機密回答') : (q.options ? '其他回答' : '文字回答')}
                {q.multiSelect ? '（可補充）' : ''}
              </label>
              {q.isSecret
                ? <input {...props} type="password" autoComplete="off" autoCapitalize="none" spellCheck={false} enterKeyHint="done" />
                : <textarea {...props} rows={2} />}
            </>;
          })()}
        </fieldset>
      ))}
      {(remoteError || localError) && <div role="alert" className="text-ra-danger">{remoteError || localError}</div>}
      {!canAct ? <p className="text-ra-t3 text-xs">等待有權限的人回答…</p> : (
        <div className="ra-ask-actions">
          <button type="submit" disabled={disabled || !complete} className="ra-btn ra-btn-primary">
            {submitting ? '送出中…' : '送出回答'}
          </button>
        </div>
      )}
    </form>
  );
}

/** 授權類卡片的外框：標題直接問要做什麼，label 給螢幕報讀器與測試定位。 */
function ActionCard({ label, title, children }) {
  return (
    <section aria-label={label} className="ra-ask-card ra-enter-up">
      <h3 className="ra-ask-title"><RaIcon name="info" className="w-[18px] h-[18px] rotate-180" />{title}</h3>
      {children}
    </section>
  );
}

function permissionTitle(tools, autoReview) {
  if (autoReview) return '自動審查擋下了這些動作';
  if (tools.every((t) => typeof t.tool_input?.command === 'string')) return tools.length > 1 ? '要執行這些指令嗎？' : '要執行這個指令嗎？';
  if (tools.every((t) => EDIT_TOOL_NAMES.has(t.tool_name))) return '要修改檔案嗎？';
  return '要允許這個操作嗎？';
}

/** 聊天頁與工作室共用既有會話的授權／問答，不建立新的任務。 */
function SessionActionCards({ socket, canAct = true, isGuest = false }) {
  const { state, question, questionError, permTools, setPermTools, permRetryTools,
    shellPendingCmd, setShellPendingCmd, shellType, shellRequest, connected, send, commitPermMode, permNoAllow: autoReview } = socket;
  const [shellConfirmPending, setShellConfirmPending] = useState(false);
  const actionLock = useRef(false);
  const sendOrToast = (message) => {
    if (canAct && connected && send(message)) return true;
    showToast('連線中斷，操作未送出，請稍後再試', { error: true, duration: 3000 });
    return false;
  };
  // 「這一輪不再問」只有刪除、而且位置確定時伺服器才會提供。
  const turnDirs = [...new Set(permTools.flatMap(t => t.review?.turn_dirs || []))];
  const handleAllowOnce = (remember = false) => {
    if (actionLock.current) return;
    actionLock.current = true;
    if (!sendOrToast({ type: 'allow_once', tools: permTools.map(t => t.tool_name), remember })) {
      actionLock.current = false;
      return;
    }
    setPermTools([]);
  };

  const handleForceRetry = async () => {
    const ok = await askConfirm({
      title: '這一回合跳過授權重跑？',
      description: '重跑的這一回合完全不審查，Claude 做的任何動作都會直接執行，不限於上面列出的。下一回合恢復自動審查。',
      confirmLabel: '跳過授權重跑',
    });
    if (!ok || actionLock.current) return;
    actionLock.current = true;
    if (!sendOrToast({ type: 'force_retry' })) {
      actionLock.current = false;
      return;
    }
    setPermTools([]);
  };

  const handleDenyOnce = () => {
    if (actionLock.current) return;
    actionLock.current = true;
    if (!sendOrToast({ type: 'deny_once' })) {
      actionLock.current = false;
      return;
    }
    setPermTools([]);
  };

  /** 授權面板「允許並記住」：須立即寫入後端並重試 */
  const handlePermModeCommitNow = (newMode) => {
    if (actionLock.current) return;
    actionLock.current = true;
    if (!commitPermMode(newMode)) {
      actionLock.current = false;
      showToast('連線中斷，操作未送出，請稍後再試', { error: true, duration: 3000 });
      return;
    }
    setPermTools([]);
  };

  // 點了之後等伺服器回應：避免對 Shell 允許／拒絕連點（這三顆不會立刻收起面板）
  const sendShellConfirm = (type) => {
    if (!canAct || !connected || shellConfirmPending || actionLock.current) return;
    actionLock.current = true;
    if (sendOrToast({ type })) setShellConfirmPending(true);
    else actionLock.current = false;
  };

  const handleShellApprove = () => {
    if (actionLock.current) return;
    actionLock.current = true;
    if (!sendOrToast({ type: 'shell_approve' })) { actionLock.current = false; return; }
    setShellPendingCmd(null);
  };

  const handleShellCancel = () => {
    if (actionLock.current) return;
    actionLock.current = true;
    if (!sendOrToast({ type: 'shell_cancel' })) { actionLock.current = false; return; }
    setShellPendingCmd(null);
  };

  useEffect(() => { setShellConfirmPending(false); actionLock.current = false; }, [state, shellRequest, permTools.length]);
  // shell-confirm-timeout：同一請求先擋住連點；10 秒內狀態與請求都沒變，視為這次送出沒有完成，解鎖後可再送。
  useEffect(() => {
    if (!shellConfirmPending) return undefined;
    const t = setTimeout(() => {
      setShellConfirmPending(false);
      actionLock.current = false;
    }, 10000);
    return () => clearTimeout(t);
  }, [shellConfirmPending]);
  return (<>
        {/* Shell 指令批准對話框 */}
        {state === 'SHELL_AWAITING_APPROVAL' && shellPendingCmd && canAct && !isGuest && (
          <ActionCard label="確認 Shell 指令" title="要執行這個 Shell 指令嗎？">
            <div className="text-ra-t3 text-xs">
              <div>Shell：{shellPendingCmd.shell_type || shellType}</div>
              {shellPendingCmd.work_dir && (
                <div className="mt-1">目錄：<span className="font-mono text-ra-t2 break-all">{shellPendingCmd.work_dir}</span></div>
              )}
            </div>
            <pre className="ra-ask-code">{shellPendingCmd.command}</pre>
            <div className="ra-ask-actions">
              <button type="button" disabled={!connected} onClick={handleShellCancel} className="ra-btn">取消</button>
              <button type="button" disabled={!connected} onClick={handleShellApprove} className="ra-btn ra-btn-primary">確認執行</button>
            </div>
          </ActionCard>
        )}

        {question && (!question.native || (canAct && !isGuest)) && (
          <QuestionCard key={question.request_id} question={question} error={questionError}
            canAct={canAct} connected={connected} send={send} />
        )}

        {/* AI 授權確認 */}
        {state === 'AWAITING_CONFIRM' && permTools.length > 0 && (
          <ActionCard label="需要授權" title={permissionTitle(permTools, autoReview)}>
            {permTools.map((t, i) => <PermToolDetail key={i} tool={t} />)}
            {autoReview && (
              <div className="text-xs text-ra-t3">
                這個模式無法個別放行。{isGuest ? '需要由會話擁有者處理。' : '可以讓這一回合跳過授權重跑，或按「關閉」。'}
              </div>
            )}
            {permRetryTools && !autoReview && (
              <div className="text-xs text-ra-t3">
                允許後會重試任務，並在本次重試中放行以上工具，不限於畫面上的單一操作。這次允許不會永久記住。
              </div>
            )}
            {canAct && turnDirs.length > 0 && (
              <div className="text-xs text-ra-t2 break-words">
                選「這一輪刪這裡不再問」，直到這次回覆結束前，刪除下面資料夾裡的東西都直接執行：
                {turnDirs.map(d => <code key={d} className="block break-all">{d}</code>)}
              </div>
            )}
            {!canAct && <div className="text-xs text-ra-t3">等待有權限的人處理…</div>}
            <div className={canAct ? 'ra-ask-actions' : 'hidden'}>
              <button type="button" disabled={!connected} onClick={handleDenyOnce} className="ra-btn">
                {autoReview ? '關閉' : '拒絕'}
              </button>
              {autoReview && !isGuest && (
                <button type="button" disabled={!connected} onClick={handleForceRetry} className="ra-btn ra-ask-risky">
                  跳過授權重跑
                </button>
              )}
              {/* 切到 acceptEdits 只對編輯類工具有效；Bash 等會再被拒一次，所以只在全是編輯工具時顯示 */}
              {!autoReview && !isGuest && permTools.every((t) => EDIT_TOOL_NAMES.has(t.tool_name)) && (
                <button type="button" disabled={!connected} onClick={() => handlePermModeCommitNow('acceptEdits')} className="ra-btn">
                  允許並自動允許編輯
                </button>
              )}
              {!autoReview && turnDirs.length > 0 && <button type="button" disabled={!connected} onClick={() => handleAllowOnce(true)} className="ra-btn">
                允許，這一輪刪這裡不再問
              </button>}
              {!autoReview && <button type="button" disabled={!connected} onClick={() => handleAllowOnce()} className="ra-btn ra-btn-primary">
                {permRetryTools ? '允許工具並重試' : '允許一次'}
              </button>}
            </div>
          </ActionCard>
        )}

        {state === 'AWAITING_SHELL_CONFIRM' && shellRequest && canAct && !isGuest && (
          <ActionCard label="允許 Shell 指令" title="要允許這個 Shell 指令嗎？">
            <pre className="ra-ask-code">{shellRequest.line}</pre>
            <div className="text-ra-t3 text-xs">
              指令名稱：<span className="font-mono text-ra-t2">{shellRequest.command}</span>
              {shellRequest.workDirKey ? (
                <span className="block truncate mt-0.5" title={shellRequest.workDirKey}>目錄：<span className="font-mono">{shellRequest.workDirKey}</span></span>
              ) : null}
            </div>
            <div className="ra-ask-actions">
              <button type="button" onClick={() => sendShellConfirm('shell_deny')} disabled={!connected || shellConfirmPending} className="ra-btn">拒絕</button>
              <button type="button" onClick={() => sendShellConfirm('shell_allow_remember_workdir')} disabled={!connected || shellConfirmPending} className="ra-btn">允許並記住此目錄</button>
              <button type="button" onClick={() => sendShellConfirm('shell_allow_once')} disabled={!connected || shellConfirmPending} className="ra-btn ra-btn-primary">允許一次</button>
            </div>
          </ActionCard>
        )}

  </>);
}
