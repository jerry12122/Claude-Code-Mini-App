/** 以發訊者與收件者呈現工作室訊息。助理正文沿用已消毒的 Markdown。 */

// dangerouslySetInnerHTML 插入的 DOM 沒有 React 事件：用事件委派處理程式碼區塊的複製鍵（同 ChatView 的作法）。
function roomProseClick(e) {
  const btn = e.target.closest ? e.target.closest('.code-copy-btn') : null;
  if (!btn) return;
  e.stopPropagation();
  let text = '';
  try { text = decodeURIComponent(escape(atob(btn.getAttribute('data-copy-b64') || ''))); } catch (_) { return; }
  copyText(text).then((ok) => showToast(ok ? '已複製程式碼' : '複製失敗', ok ? undefined : { error: true }));
}

function roomDeliveryExcerpt(text) {
  if (text.length <= 500) return '';
  // ponytail: 只摘錄明確的 Markdown 摘要段落；沒有摘要欄位的舊訊息保留原文。
  const blocks = marked.lexer(text);
  const heading = blocks.findLastIndex((block) => block.type === 'heading' &&
    /^(?:(?:最後|最終)?交付摘要|最終結果|final (?:delivery|summary|result))[：:]?$/i.test(block.text.trim()));
  if (heading < 0) return '';
  const end = blocks.findIndex((block, i) => i > heading && block.type === 'heading');
  const excerpt = blocks.slice(heading + 1, end === -1 ? blocks.length : end).map(block => block.raw).join('').trim();
  return excerpt.length > 320 ? excerpt.slice(0, 319).trimEnd() + '…' : excerpt;
}

function RoomCopyFull({ text }) {
  return (
    <button type="button" className="room-copy-full rounded-md hover:bg-ra-raised" aria-label="複製全文" title="複製全文"
      onClick={() => copyText(text).then((ok) => showToast(ok ? '已複製全文' : '複製失敗', ok ? undefined : { error: true }))}>
      <svg className="icon-copy" viewBox="0 0 24 24" width="14" height="14" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
        <rect x="9" y="9" width="12" height="12" rx="2" /><path d="M5 15V5a2 2 0 0 1 2-2h10" />
      </svg>
    </button>
  );
}

function RoomMessageBody({ excerpt, full, pending, onReadDetails, children }) {
  if (!excerpt) return <>{children}{!pending && full.length > 500 ? <RoomCopyFull text={full} /> : null}</>;
  return (
    <>
      <p className="room-wrap whitespace-pre-wrap">{excerpt}</p>
      <details className="group room-wrap">
        <summary className="room-disclosure text-xs font-semibold" onClick={onReadDetails}>
          <span className="group-open:hidden">展開全文</span><span className="hidden group-open:inline">收合全文</span>
        </summary>
        {children}
        <RoomCopyFull text={full} />
      </details>
    </>
  );
}

function roomMessageEvent(m, meta) {
  if (meta.sourceKind === 'job') return { status: m.author || 'PM 派工', label: [meta.sender, meta.recipient].filter(Boolean).join(' → '), body: meta.body };
  if (meta.side !== 'system' && meta.sourceKind !== 'report') return null;
  const first = meta.body.split('\n', 1)[0];
  if (meta.side === 'system') return { status: meta.sender, label: first, body: meta.body };
  const report = /^派工 (#\d+)｜(.+?)｜(已完成|執行失敗|已中斷)(?:｜執行者：(.*))?$/.exec(first);
  if (!report) return { status: '派工回報', label: meta.sender, body: meta.body };
  const [, id, title, status, name] = report;
  return { status, label: `${name || meta.sender} · 派工 ${id} ${title}`, body: meta.body.slice(first.length).trimStart(), original: first };
}

/** 排隊輸入的原地編輯表單。原生 textarea：Enter 換行、IME 組字照原生；儲存只由按鈕／表單送出。 */
function RoomQueueEditor({ edit, note, reveal, api }) {
  const id = 'room-queue-edit-' + String(edit.msgId).replace('-', 'n');
  const formRef = useRef(null);
  const inputRef = useRef(null);
  const saving = edit.status === 'saving';
  const bytes = roomUtf8Bytes(edit.draft);
  useEffect(() => { if (inputRef.current) inputRef.current.focus(); }, [edit.msgId, edit.focusTick]);
  useEffect(() => { if (reveal && formRef.current) formRef.current.scrollIntoView({ block: 'nearest' }); }, [reveal]);
  return (
    <form ref={formRef} data-room-queue-edit={String(edit.msgId)} noValidate
      onSubmit={(event) => { event.preventDefault(); api.onSave(); }}
      className="room-read w-full max-w-full min-w-0 rounded-lg border border-ra-line-soft bg-ra-card px-3 py-2.5 text-sm text-ra-t2">
      {note ? <p className="mb-2 text-xs text-amber-300" role="status">{note}</p> : null}
      <label htmlFor={id} className="block text-xs font-semibold text-ra-t2">編輯排隊訊息</label>
      <textarea id={id} ref={inputRef} name="content" rows={4} value={edit.draft} readOnly={saving}
        aria-invalid={edit.invalid ? 'true' : undefined} aria-describedby={id + '-count' + (edit.error ? ' ' + id + '-error' : '')}
        onChange={(event) => api.onDraft(event.target.value)}
        className="mt-1 w-full resize-y rounded-lg border border-ra-line bg-ra-bg p-2 text-base text-ra-t1" />
      <p id={id + '-count'} className={'mt-1 text-xs ' + (bytes > ROOM_QUEUE_EDIT_MAX_BYTES ? 'text-rose-400' : 'text-ra-t3')}>{bytes} / {ROOM_QUEUE_EDIT_MAX_BYTES} bytes（UTF-8）</p>
      {edit.error ? <p id={id + '-error'} role="alert" className="my-1 text-sm text-rose-400">{edit.error}</p> : null}
      <div className="mt-2 flex flex-wrap gap-1.5">
        <button type="submit" disabled={saving} style={{ minWidth: 44 }} className="min-h-[44px] rounded-md bg-violet-600 px-3 text-sm text-white disabled:opacity-60">{saving ? '儲存中…' : '儲存修改'}</button>
        <button type="button" disabled={saving} style={{ minWidth: 44 }} className="min-h-[44px] px-3 text-sm text-ra-t2 disabled:opacity-60" onClick={api.onCancel}>取消</button>
        {edit.error && !saving ? <button type="button" disabled={edit.reloading} style={{ minWidth: 44 }} className="min-h-[44px] px-3 text-sm text-ra-t2 disabled:opacity-60" onClick={api.onReload}>{edit.reloading ? '載入中…' : '重新載入'}</button> : null}
      </div>
    </form>
  );
}

// editPm：目前可開始編輯的 PM session（正在編輯別則時傳空字串）；editState 只傳給正在編輯的那一則，避免其他氣泡跟著重繪。
const RoomMessageBubble = React.memo(function RoomMessageBubble({ m, grouped, sourceAgent, sourceRole, onPreview, onReadDetails, editPm, editState, editApi }) {
  const meta = roomMessageMeta(m);
  const event = !m.queued && !m.local ? roomMessageEvent(m, meta) : null;
  const assistant = meta.side === 'assistant';
  const report = meta.sourceKind === 'report';
  const text = event?.body ?? meta.body;
  const full = m.text || text;
  const markdown = assistant || report;
  const html = useMemo(() => markdown && text ? parseMarkdown(text, { streaming: meta.pending })
    .replaceAll('<div class="table-wrap">', '<div class="table-wrap" tabindex="0" role="region" aria-label="訊息表格">') : null,
    [markdown, text, meta.pending]);
  const excerpt = useMemo(() => markdown && !meta.pending && !meta.interrupted && text ? roomDeliveryExcerpt(text) : '',
    [markdown, meta.pending, meta.interrupted, text]);
  const side = event ? 'center' : meta.mine ? 'right' : 'left';
  const time = meta.time ? <time className="ra-msg-time shrink-0 tabular-nums text-ra-t3" dateTime={m.created_at}>{meta.time}</time> : null;
  const body = text ? (html
    ? <div className="room-wrap prose" onClick={roomProseClick} dangerouslySetInnerHTML={{ __html: html }} />
    : <div className="room-wrap whitespace-pre-wrap">{text}</div>) : null;
  const attachments = m.attachments?.length ? <div className="room-chat-attachments"><MessageAttachments items={m.attachments} onPreview={onPreview} /></div> : null;
  if (editState) {
    return (
      <article className="flex w-full min-w-0 justify-end" data-room-msg-id={m.id} data-side={meta.side} data-align="right" data-queued="true" data-editing="true">
        <div className="room-message flex w-full min-w-0 flex-col items-end"><RoomQueueEditor edit={editState} api={editApi} /></div>
      </article>
    );
  }
  if (event) {
    const headline = <>
      <strong className={/失敗|中斷/.test(event.status) ? 'room-event-warning' : undefined}>{event.status}</strong>
      <span className="min-w-0 flex-1 truncate">{event.label}</span>{time}
    </>;
    const details = <>{event.original ? <p className="room-wrap">{event.original}</p> : null}{body}{attachments}</>;
    return (
      <div className="room-event mx-auto w-full" data-room-msg-id={m.id} data-side={meta.side} data-align={side}>
        {excerpt ? <>
          <div className="room-event-line">{headline}</div>
          <div className="room-event-detail"><RoomMessageBody excerpt={excerpt} full={full} onReadDetails={onReadDetails}>{details}</RoomMessageBody></div>
        </> : (
          <details>
            <summary className="room-event-line room-disclosure" onClick={onReadDetails}>{headline}</summary>
            <div className="room-event-detail">{details}{report && text ? <RoomCopyFull text={full} /> : null}</div>
          </details>
        )}
      </div>
    );
  }
  const canEdit = !!editPm && roomQueueEditTarget(m, editPm) !== null;
  const fallback = assistant && !meta.pending && !text && !attachments && !meta.interrupted && !m.queued && !m.local;
  const agent = assistant ? m.agent_type : sourceAgent;
  const role = assistant ? meta.memberRoleLabel : ROOM_ROLE_LABEL[sourceRole];
  const recipient = meta.recipient && (meta.mine ? !grouped : meta.recipient !== '工作室') ? meta.recipient : '';
  return (
    <article className={'room-chat-row flex w-full min-w-0 ' + (meta.mine ? 'justify-end' : 'justify-start')}
      data-room-msg-id={m.id} data-side={meta.side} data-align={side}
      aria-label={grouped ? meta.sender : undefined}
      data-request-id={m.input_request_id || undefined} data-status={m.status || undefined}
      data-queued={m.queued ? 'true' : undefined} data-delivery={m.local ? (m.delivery || 'sending') : undefined}>
      <div className={'room-message room-chat-message flex min-w-0 flex-col ' + (meta.mine ? 'items-end' : 'items-start')}>
        {!grouped || recipient || meta.time ? (
          <header className="room-chat-meta flex min-w-0 flex-wrap items-baseline gap-x-2">
            {!grouped ? <>
              {agent ? (
                <span className={'room-chat-avatar inline-flex h-[22px] w-[22px] items-center justify-center rounded-md ' + getAgentBadgeClass(agent)} aria-hidden="true">
                  <AgentBadgeIcon agentType={agent} />
                </span>
              ) : null}
              <strong className="room-wrap text-ra-t2">{meta.sender}</strong>
              {role ? <span className="text-ra-t3">{role}</span> : null}
              {meta.sourceRoom ? <span className="room-wrap text-ra-t3">來自 {meta.sourceRoom}</span> : null}
            </> : null}
            {recipient ? <span className="room-wrap text-ra-t3"><span aria-hidden="true">→ </span><span className="sr-only">傳給 </span>{recipient}</span> : null}
            {time}
          </header>
        ) : null}
        <div className={'room-chat-bubble w-fit max-w-full min-w-0 ' + (meta.mine ? 'bubble-user' : 'room-read')}>
          {text ? <RoomMessageBody excerpt={excerpt} full={full} pending={meta.pending} onReadDetails={onReadDetails}>{body}</RoomMessageBody> : null}
          {meta.transfer ? <details className="mt-1">
            <summary className="room-disclosure text-xs font-semibold text-ra-t3" onClick={onReadDetails}>傳遞資訊</summary>
            <pre className="room-wrap whitespace-pre-wrap text-xs text-ra-t3">{meta.transfer}</pre>
            {meta.sourceSessionID ? <p className="room-wrap mt-1 text-xs text-ra-t4">已記錄的來源 session：{meta.sourceSessionID}</p>
              : <p className="mt-1 text-xs text-ra-t4">這段文字來自訊息原文，沒有經過驗證的來源紀錄。</p>}
          </details> : null}
          {attachments ? <div className={text ? 'mt-1' : ''}>{attachments}</div> : null}
          {meta.pending ? <span className="streaming-tail select-none" aria-hidden="true">...</span> : null}
          {fallback ? <div className="flex gap-1 py-1" aria-label="載入中"><span className="dot" /><span className="dot" /><span className="dot" /></div> : null}
          {(m.local || m.queued) ? <div className="mt-1 flex items-center gap-2">
            <p className={'text-xs ' + (m.delivery === 'failed' ? 'font-semibold' : '')} role="status">{m.delivery === 'failed' ? '傳送失敗' : m.delivery === 'sending' ? '傳送中' : '已排隊'}</p>
            {canEdit ? <button type="button" aria-label="編輯排隊訊息" title="編輯排隊訊息" onClick={() => editApi.onBegin(m)} style={{ minWidth: 24, minHeight: 24 }} className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-white hover:bg-white/10">
              <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" className="h-4 w-4"><path d="m16 3 5 5M4 20l4-1L21 6l-5-5L3 14l-1 7Z" /></svg></button> : null}
          </div> : null}
        </div>
        {meta.interrupted ? <div className="room-event-warning mt-1 text-xs">已中斷</div> : null}
      </div>
    </article>
  );
});
