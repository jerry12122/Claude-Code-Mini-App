// ── 設定 → 一般、Agent 指令、權限與自動化：三頁共用同一份 /settings/general，開關即時 PUT ─────────
//   一般：模型清單（放最上面，新模型沒出現時找得到）、主題空間上限、佇列送出方式、開機自動啟動（僅桌面版）、VS Code。
//   Agent 指令：全域指令、回答附上可點的選項。
//   權限與自動化：無人看管時的自動繼續、額度守門、危險指令審查與 Telegram 授權按鈕（兩者開啟前在頁內確認）。
// 必須在 SettingsModal.js 之前載入。

function GlobalInstructionSettings() {
  const id = React.useId();
  const [instruction, setInstruction] = useState(null);
  const [saving, setSaving] = useState(false);
  const [status, setStatus] = useState('');

  useEffect(() => {
    const controller = new AbortController();
    apiFetch('/settings/global-instruction', { signal: controller.signal })
      .then((res) => {
        if (!res.ok) throw new Error();
        return res.json();
      })
      .then(setInstruction)
      .catch(() => {
        if (!controller.signal.aborted) setStatus('無法讀取全域指令設定');
      });
    return () => controller.abort();
  }, []);

  const update = (event) => {
    const { name, value } = event.target;
    setInstruction((current) => ({ ...current, [name]: value }));
    setStatus('');
  };

  const save = async (event) => {
    event.preventDefault();
    setSaving(true);
    setStatus('');
    try {
      const res = await apiFetch('/settings/global-instruction', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(instruction),
      });
      const result = await res.json();
      if (!res.ok) throw new Error(result.error || '無法儲存全域指令設定');
      setInstruction(result);
      setStatus('已儲存全域指令');
    } catch (err) {
      setStatus(err.message || '無法儲存全域指令設定');
    } finally {
      setSaving(false);
    }
  };

  return (
    <form onSubmit={save} aria-labelledby={`${id}-title`} className="ra-set-row stack">
      <span className="ra-set-text">
        <label id={`${id}-title`} htmlFor={`${id}-text`} className="ra-set-name">全域指令</label>
        <span id={`${id}-help`} className="ra-set-hint">套用到之後建立的 Agent 會話。最多 16,384 UTF-8 bytes。</span>
      </span>
      <textarea
        id={`${id}-text`}
        name="text"
        aria-describedby={`${id}-help`}
        value={instruction?.text ?? ''}
        onChange={update}
        rows={4}
        disabled={!instruction || saving}
        className={`${settingsControlCls} w-full resize-y`}
      />
      <fieldset disabled={!instruction || saving} className="flex min-w-0 flex-col gap-1 border-0 p-0">
        <legend className="ra-set-name">注入模式</legend>
        {[
          ['first', '會話第一則訊息'],
          ['every', '每則訊息'],
          ['native', '僅原生支援（Claude、Codex、Antigravity）'],
        ].map(([value, label]) => (
          <div key={value} className="flex min-h-12 items-center gap-3 text-sm text-ra-t1 sm:min-h-10">
            <input type="radio" id={`${id}-${value}`} name="mode" value={value}
              checked={(instruction?.mode ?? 'native') === value} onChange={update} className="h-4 w-4" />
            <label htmlFor={`${id}-${value}`}>{label}</label>
          </div>
        ))}
      </fieldset>
      <div className="flex flex-wrap items-center gap-3">
        <button type="submit" disabled={!instruction || saving} className={settingsPrimaryCls}>
          {saving ? '儲存中…' : '儲存全域指令'}
        </button>
        <span role="status" className="ra-set-hint">{status}</span>
      </div>
    </form>
  );
}

// 開啟「危險指令先自動審查」前的說明；改在頁內確認卡顯示，不再用瀏覽器的 confirm 視窗。
const AUTO_ALLOW_ASK_WARNING = '開啟後，判斷為無害的刪除、對外連線和密文指令會直接執行，不再先問你。判斷的是規則和另一個 AI，有可能看錯；包在腳本裡的動作也看不到。每次放行都會記在那則回覆下方。確定要開啟？';

const TELEGRAM_BUTTONS_WARNING = '開啟後，指令、檔案內容等完整的授權內容會經過 Telegram 的伺服器，並留在聊天紀錄裡。啟用 App 鎖定時，在 Telegram 上只能拒絕。確定要開啟？';

/** 接收狀態的說明。還沒讀到狀態、或剛開啟還在連線時都顯示連線中。 */
function telegramButtonsStatusText(status) {
  if (!status) return '正在讀取接收狀態…';
  if (status.state === 'conflict') return '收不到按鈕：這個 bot 已設定 webhook，或有另一個程式正在接收更新。授權通知會先照原本的方式送出，每分鐘重試一次；App 內的授權不受影響。';
  if (status.state === 'error') return '暫時連不上 Telegram，正在自動重試。App 內的授權不受影響。';
  if (status.state !== 'ok') return '正在連線到 Telegram…';
  return status.app_lock ? '已連線。App 鎖定已啟用，在 Telegram 上只能拒絕。' : '已連線，可以在 Telegram 回答。';
}

function TelegramButtonsSetting({ enabled, busy, onChange }) {
  const [status, setStatus] = useState(null);
  const [confirming, setConfirming] = useState(false);

  // 接收端在背景重試，狀態隨時會變，所以開啟期間每 3 秒重讀一次。
  useEffect(() => {
    const controller = new AbortController();
    let timer = 0;
    const load = async () => {
      try {
        const res = await apiFetch('/settings/telegram-buttons', { signal: controller.signal });
        if (res.ok) setStatus(await res.json());
      } catch (_) {}
      if (enabled && !controller.signal.aborted) timer = setTimeout(load, 3000);
    };
    load();
    return () => { controller.abort(); clearTimeout(timer); };
  }, [enabled]);

  const unavailable = !!status && !status.available;
  return (
    <>
      <SettingRow htmlFor="telegram-permission-buttons" name="在 Telegram 通知回答授權" hintId="telegram-permission-buttons-hint" disabled={unavailable}
        hint={unavailable
          ? '尚未設定 bot token，無法使用。'
          : '回合中途要求授權時，通知會附上完整內容與「允許一次」「拒絕」。內容太長或看不到完整內容時只能拒絕。預設關閉。'}
        control={<SettingSwitch id="telegram-permission-buttons" describedBy="telegram-permission-buttons-hint" checked={enabled} disabled={busy || !status || (unavailable && !enabled)}
          onChange={(e) => {
            if (!e.target.checked) { onChange(false); return; }
            e.target.checked = false; // 受控元件：等待確認時先彈回，且不送 PUT。
            setConfirming(true);
          }} />} />
      {confirming && !enabled && (
        <div className="ra-set-confirm" role="group" aria-label="確認開啟 Telegram 授權按鈕">
          <p>{TELEGRAM_BUTTONS_WARNING}</p>
          <div>
            <button type="button" autoFocus className="ra-btn" onClick={() => setConfirming(false)}>取消</button>
            <button type="button" className="ra-btn ra-btn-primary" disabled={busy} onClick={() => { setConfirming(false); onChange(true); }}>開啟</button>
          </div>
        </div>
      )}
      {enabled && !unavailable && (
        <SettingRow sub stack name="接收狀態">
          <span role="status" className="ra-set-hint">{telegramButtonsStatusText(status)}</span>
        </SettingRow>
      )}
    </>
  );
}

/** 「一般」設定頁：開關即時 PUT，與外觀設定分開存。 */
function formatQuotaPercent(value) {
  const n = Number(value);
  return Number.isFinite(n) ? String(n) : '';
}

// input 只改草稿。enter 不送出，只要求離開欄位；blur 才決定要不要 PUT。未完成的小數（結尾是 .）不送。
function quotaGuardPercentEvent(type, draft, accepted) {
  const text = String(draft);
  if (type === 'input') return { put: false, blur: false, draft: text };
  if (type === 'enter') return { put: false, blur: true, draft: text };
  const trimmed = text.trim();
  const acceptedNumber = Number(accepted);
  const acceptedText = Number.isFinite(acceptedNumber) ? String(acceptedNumber) : '';
  const unfinished = trimmed === '' || trimmed === '.' || trimmed === '-' || trimmed === '-.' || trimmed.endsWith('.');
  if (unfinished) return { put: false, blur: false, draft: acceptedText, value: acceptedNumber };
  const n = Number(trimmed);
  if (!Number.isFinite(n)) return { put: false, blur: false, draft: acceptedText, value: acceptedNumber };
  if (n === acceptedNumber) return { put: false, blur: false, draft: String(n), value: n };
  return { put: true, blur: false, draft: String(n), value: n };
}

// 主題上限只接受 1 到 20 的整數。Enter 只離開欄位；不合法時還原並說明。
function taskLimitEvent(type, draft, accepted) {
  const text = String(draft);
  if (type === 'input') return { put: false, blur: false, draft: text, invalid: false };
  if (type === 'enter') return { put: false, blur: true, draft: text, invalid: false };
  const trimmed = text.trim();
  const acceptedNumber = Number(accepted);
  const acceptedText = Number.isFinite(acceptedNumber) ? String(acceptedNumber) : '';
  if (trimmed === String(acceptedNumber) && Number.isInteger(acceptedNumber)) {
    return { put: false, blur: false, draft: acceptedText, value: acceptedNumber, invalid: false };
  }
  if (!/^[0-9]+$/.test(trimmed)) {
    return { put: false, blur: false, draft: acceptedText, value: acceptedNumber, invalid: true, error: '請輸入 1 到 20 的整數' };
  }
  const n = Number(trimmed);
  if (!Number.isInteger(n) || n < 1 || n > 20) {
    return { put: false, blur: false, draft: acceptedText, value: acceptedNumber, invalid: true, error: '請輸入 1 到 20 的整數' };
  }
  if (n === acceptedNumber) return { put: false, blur: false, draft: String(n), value: n, invalid: false };
  return { put: true, blur: false, draft: String(n), value: n, invalid: false };
}

async function settleGeneralSave(previous, next, put) {
  try {
    return { general: await put(next), error: '' };
  } catch (e) {
    return { general: previous, error: (e && e.message) || '伺服器未存到' };
  }
}

// 只改 patch 裡的欄位，其餘原樣保留。ask 由關變開要先確認；取消則不 PUT。關閉不確認。
function generalPatch(general, patch, confirm) {
  const turningAskOn = patch.claudeAutoAllowAsk === true && !general.claudeAutoAllowAsk;
  if (turningAskOn && !confirm()) return { put: false, next: general };
  return { put: true, next: { ...general, ...patch } };
}

// part：'general' 一般頁、'instructions' Agent 指令頁、'automation' 權限與自動化頁。三頁共用同一份設定與同一個錯誤訊息。
function GeneralSection({ part = 'general' } = {}) {
  const [general, setGeneral] = useState(() => ({ ...GENERAL_DEFAULTS }));
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [refreshingModels, setRefreshingModels] = useState(false);
  const [percentDraft, setPercentDraft] = useState('');
  const [taskGlobalDraft, setTaskGlobalDraft] = useState('');
  const [taskPerAgentDraft, setTaskPerAgentDraft] = useState('');
  const [taskLimitInvalid, setTaskLimitInvalid] = useState('');
  const [askConfirm, setAskConfirm] = useState(false);
  const busy = loading || saving;

  useEffect(() => {
    let alive = true;
    getGeneralSettings().then((g) => {
      if (alive) {
        setGeneral(g);
        setLoading(false);
      }
    });
    return () => { alive = false; };
  }, []);

  useEffect(() => {
    setPercentDraft(formatQuotaPercent(general.quotaGuardPercent));
  }, [general.quotaGuardPercent]);

  useEffect(() => {
    setTaskGlobalDraft(String(general.taskGlobalLimit ?? 3));
    setTaskPerAgentDraft(String(general.taskPerAgentLimit ?? 2));
  }, [general.taskGlobalLimit, general.taskPerAgentLimit]);

  const saveGeneral = async (next, taskField = '') => {
    const previous = general;
    setError('');
    setTaskLimitInvalid('');
    setSaving(true);
    setGeneral(next);
    const settled = await settleGeneralSave(previous, next, putGeneralSettings);
    setGeneral(settled.general);
    setError(settled.error);
    if (settled.error && taskField) setTaskLimitInvalid(taskField);
    // 已開著的聊天頁跟著更新回覆選項保底按鈕。
    if (!settled.error) window.dispatchEvent(new CustomEvent('miniapp:general-settings', { detail: settled.general }));
    setSaving(false);
  };

  const commitPercent = () => {
    const decision = quotaGuardPercentEvent('blur', percentDraft, general.quotaGuardPercent);
    setPercentDraft(decision.draft);
    if (!decision.put || loading || saving) return;
    return saveGeneral({ ...general, quotaGuardPercent: decision.value });
  };

  const commitTaskLimit = (which) => {
    const draft = which === 'global' ? taskGlobalDraft : taskPerAgentDraft;
    const accepted = which === 'global' ? general.taskGlobalLimit : general.taskPerAgentLimit;
    const decision = taskLimitEvent('blur', draft, accepted);
    if (which === 'global') setTaskGlobalDraft(decision.draft);
    else setTaskPerAgentDraft(decision.draft);
    if (decision.invalid) {
      setError(decision.error);
      setTaskLimitInvalid(which);
      return;
    }
    if (!decision.put || loading || saving) return;
    const next = { ...general };
    if (which === 'global') {
      next.taskGlobalLimit = decision.value;
      next.saveTaskGlobalLimit = true;
    } else {
      next.taskPerAgentLimit = decision.value;
      next.saveTaskPerAgentLimit = true;
    }
    return saveGeneral(next, which);
  };

  const toggle = (checked) => {
    const decision = generalPatch(general, { vscodeNoAdmin: checked }, () => true);
    if (!decision.put) return;
    return saveGeneral(decision.next);
  };

  // 由關變開要先確認：這是唯一會讓原本要問的指令不問就執行的設定。關閉不確認。
  // 第一次切換只打開頁內確認卡（confirmed=false 時 generalPatch 不 PUT），按卡上的「開啟」才真的存。
  const toggleAutoAllow = (checked, confirmed = false) => {
    const decision = generalPatch(general, { claudeAutoAllowAsk: checked }, () => confirmed);
    if (!decision.put) { setAskConfirm(true); return; }
    setAskConfirm(false);
    return saveGeneral(decision.next);
  };

  // 抓取與提示共用 uiAtoms 的 refreshModelOptions（聊天的模型選單也有同一個入口）。
  const refreshModels = async () => {
    setRefreshingModels(true);
    try { await refreshModelOptions(); } finally { setRefreshingModels(false); }
  };
  const [deliveryDraft, setDeliveryDraft] = useState(general.queueDelivery === 'each' ? 'each' : 'batch');
  useEffect(() => { setDeliveryDraft(general.queueDelivery === 'each' ? 'each' : 'batch'); }, [general.queueDelivery]);
  const saveDelivery = (event) => {
    event.preventDefault();
    saveGeneral({ ...general, queueDelivery: deliveryDraft });
  };

  const errorNote = error ? <div id="quota-guard-error" role="alert" className="mb-4 text-[13px] leading-5 text-red-400">{error}</div> : null;

  if (part === 'automation') return (
    <div className="ra-set-body">
      {errorNote}
      <SettingsGroup title="無人看管時">
        <SettingRow htmlFor="auto-resume-on-quota" name="額度重置後自動繼續" badge={<SettingBadge>無人看管</SettingBadge>} hintId="auto-resume-hint"
          hint="5 小時額度重置後，伺服器會在沒人看著時自動繼續執行。會話多半以跳過授權（bypassPermissions）運行，開啟等於沒有人在場時仍會改檔與執行指令。預設關閉。"
          control={<SettingSwitch id="auto-resume-on-quota" describedBy="auto-resume-hint" checked={!!general.autoResumeOnQuota} disabled={busy}
            onChange={(e) => {
              const decision = generalPatch(general, { autoResumeOnQuota: e.target.checked }, () => true);
              if (decision.put) saveGeneral(decision.next);
            }} />} />
        <SettingRow htmlFor="quota-guard-enabled" name="額度守門" hintId="quota-guard-enabled-hint"
          hint="自動啟動佇列前檢查額度：任一有百分比的額度視窗已用達門檻時暫停佇列。直接送出與按「繼續」不受影響。"
          control={<SettingSwitch id="quota-guard-enabled" describedBy="quota-guard-enabled-hint" checked={!!general.quotaGuardEnabled} disabled={busy}
            onChange={(e) => {
              const decision = generalPatch(general, { quotaGuardEnabled: e.target.checked }, () => true);
              if (decision.put) saveGeneral(decision.next);
            }} />} />
        <SettingRow sub htmlFor="quota-guard-percent" name="門檻百分比" hintId="quota-guard-hint" disabled={!general.quotaGuardEnabled}
          hint="守門關閉時不能改。離開欄位或按 Enter 才儲存。"
          control={<input
            id="quota-guard-percent"
            name="quotaGuardPercent"
            type="number"
            inputMode="decimal"
            step="any"
            value={percentDraft}
            disabled={busy || !general.quotaGuardEnabled}
            aria-describedby={error ? 'quota-guard-hint quota-guard-error' : 'quota-guard-hint'}
            aria-invalid={error ? true : undefined}
            onChange={(e) => setPercentDraft(quotaGuardPercentEvent('input', e.target.value, general.quotaGuardPercent).draft)}
            onBlur={commitPercent}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.repeat || e.isComposing) return;
              const decision = quotaGuardPercentEvent('enter', percentDraft, general.quotaGuardPercent);
              if (!decision.blur) return;
              e.preventDefault();
              e.currentTarget.blur();
            }}
            className="ra-set-input w-28"
          />} />
      </SettingsGroup>
      <SettingsGroup title="授權">
        <SettingRow htmlFor="claude-auto-allow-ask" name="危險指令先自動審查" badge={<SettingBadge tone="danger">注意</SettingBadge>} hintId="claude-auto-allow-ask-hint"
          hint="刪除檔案、對外連線、用密文執行指令之前，先由規則和另一個 AI 檢查：無害就直接執行，有疑慮才問你，並附上白話說明。適用於「跳過授權」與「自動審查」模式的 Claude 會話，以及所有 AI 使用密文時；其他模式照樣由你決定，只多了說明。審查會用一點 Claude 額度。關閉時，設了 ask 規則的指令和密文指令每次都問你。"
          control={<SettingSwitch id="claude-auto-allow-ask" describedBy="claude-auto-allow-ask-hint" checked={!!general.claudeAutoAllowAsk} disabled={busy}
            onChange={(e) => {
              const want = e.target.checked;
              // 受控元件：等待確認時把瀏覽器先勾上的狀態彈回，且不送 PUT。
              if (want && !general.claudeAutoAllowAsk) e.target.checked = false;
              toggleAutoAllow(want);
            }} />} />
        {askConfirm && !general.claudeAutoAllowAsk && (
          <div className="ra-set-confirm" role="group" aria-label="確認開啟危險指令自動審查">
            <p>{AUTO_ALLOW_ASK_WARNING}</p>
            <div>
              <button type="button" autoFocus className="ra-btn" onClick={() => setAskConfirm(false)}>取消</button>
              <button type="button" className="ra-btn ra-btn-danger" disabled={busy} onClick={() => toggleAutoAllow(true, true)}>開啟</button>
            </div>
          </div>
        )}
        <TelegramButtonsSetting enabled={!!general.telegramPermissionButtons} busy={busy}
          onChange={(on) => saveGeneral({ ...general, telegramPermissionButtons: on })} />
      </SettingsGroup>
    </div>
  );

  if (part === 'instructions') return (
    <div className="ra-set-body">
      {errorNote}
      <SettingsGroup title="指令">
        <GlobalInstructionSettings />
      </SettingsGroup>
      <SettingsGroup title="回答">
        <SettingRow htmlFor="reply-options" name="回答附上可點的選項" hintId="reply-options-hint"
          hint="agent 要你從幾個做法挑一個時，在回答最後附上選項，聊天畫面顯示成按鈕，點了直接送出。Room 與 Shell 不適用。"
          control={<SettingSwitch id="reply-options" describedBy="reply-options-hint" checked={!general.replyOptionsDisabled} disabled={busy}
            onChange={(e) => {
              const decision = generalPatch(general, { replyOptionsDisabled: !e.target.checked }, () => true);
              if (decision.put) saveGeneral(decision.next);
            }} />} />
      </SettingsGroup>
    </div>
  );

  return (
    <div className="ra-set-body">
      {errorNote}
      <SettingsGroup title="模型">
        <SettingRow name="模型清單" hint="選單裡沒看到新模型時按這裡，不必重啟。聊天的模型選單最下面也有同一項。"
          control={<button type="button" onClick={refreshModels} disabled={refreshingModels} className={settingsBtnCls}>
            <RaIcon name="refresh" className={`w-4 h-4${refreshingModels ? ' animate-spin motion-reduce:animate-none' : ''}`} />
            {refreshingModels ? '更新中…' : '重新抓取模型清單'}
          </button>} />
      </SettingsGroup>
      <SettingsGroup title="主題空間" id="task-mode-settings">
        <p className="ra-set-hint">同一個資料夾一次仍只跑一個。範圍 1 到 20，離開欄位或按 Enter 儲存，改完立刻生效。</p>
        <SettingRow htmlFor="task-global-limit" name="同時執行的主題" hintId="task-global-limit-hint"
          hint="全部空間合計。"
          control={<input
            id="task-global-limit"
            name="taskGlobalLimit"
            type="number"
            inputMode="numeric"
            min="1"
            max="20"
            step="1"
            value={taskGlobalDraft}
            disabled={busy}
            aria-describedby={taskLimitInvalid === 'global' ? 'task-global-limit-hint quota-guard-error' : 'task-global-limit-hint'}
            aria-invalid={taskLimitInvalid === 'global' ? true : undefined}
            onChange={(e) => setTaskGlobalDraft(taskLimitEvent('input', e.target.value, general.taskGlobalLimit).draft)}
            onBlur={() => commitTaskLimit('global')}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.repeat || e.isComposing) return;
              const decision = taskLimitEvent('enter', taskGlobalDraft, general.taskGlobalLimit);
              if (!decision.blur) return;
              e.preventDefault();
              e.currentTarget.blur();
            }}
            className="ra-set-input w-28"
          />} />
        <SettingRow htmlFor="task-per-agent-limit" name="每種 agent 同時執行" hintId="task-per-agent-limit-hint"
          hint="同一種 agent 最多同時跑幾個。"
          control={<input
            id="task-per-agent-limit"
            name="taskPerAgentLimit"
            type="number"
            inputMode="numeric"
            min="1"
            max="20"
            step="1"
            value={taskPerAgentDraft}
            disabled={busy}
            aria-describedby={taskLimitInvalid === 'perAgent' ? 'task-per-agent-limit-hint quota-guard-error' : 'task-per-agent-limit-hint'}
            aria-invalid={taskLimitInvalid === 'perAgent' ? true : undefined}
            onChange={(e) => setTaskPerAgentDraft(taskLimitEvent('input', e.target.value, general.taskPerAgentLimit).draft)}
            onBlur={() => commitTaskLimit('perAgent')}
            onKeyDown={(e) => {
              if (e.key !== 'Enter' || e.repeat || e.isComposing) return;
              const decision = taskLimitEvent('enter', taskPerAgentDraft, general.taskPerAgentLimit);
              if (!decision.blur) return;
              e.preventDefault();
              e.currentTarget.blur();
            }}
            className="ra-set-input w-28"
          />} />
      </SettingsGroup>
      <SettingsGroup title="佇列">
        <form onSubmit={saveDelivery} className="ra-set-row stack">
          <fieldset className="min-w-0" style={{ border: 0, padding: 0 }}>
            <legend className="ra-set-name">佇列送出方式</legend>
            <p className="ra-set-hint">會話與工作室共用。等目前這輪跑完才生效，不會中斷執行中的回合。</p>
            <label htmlFor="queue-delivery-each" className="flex items-center gap-2 py-1 text-[15px]" style={{ minHeight: 44, minWidth: 44 }}><input id="queue-delivery-each" type="radio" name="queueDelivery" value="each" checked={deliveryDraft === 'each'} disabled={busy} onChange={() => setDeliveryDraft('each')} />逐筆送出</label>
            <label htmlFor="queue-delivery-batch" className="flex items-center gap-2 py-1 text-[15px]" style={{ minHeight: 44, minWidth: 44 }}><input id="queue-delivery-batch" type="radio" name="queueDelivery" value="batch" checked={deliveryDraft === 'batch'} disabled={busy} onChange={() => setDeliveryDraft('batch')} />一起送</label>
          </fieldset>
          <div><button type="submit" disabled={busy} className={settingsBtnCls}>儲存佇列送出方式</button></div>
        </form>
      </SettingsGroup>
      <DesktopAutostartRow />
      <SettingsGroup title="工具">
        <SettingRow htmlFor="vscode-no-admin" name="以一般使用者權限開啟 VSCode" badge={<SettingBadge>僅 Windows</SettingBadge>} hintId="vscode-no-admin-hint"
          hint={<>伺服器以系統管理員身分執行時，直接開 VSCode 會出現「already running as administrator」。開啟後改透過 <code className="ra-mono">explorer.exe</code> 用一般使用者權限啟動。</>}
          control={<SettingSwitch id="vscode-no-admin" describedBy="vscode-no-admin-hint" checked={general.vscodeNoAdmin} disabled={busy}
            onChange={(e) => toggle(e.target.checked)} />} />
      </SettingsGroup>
    </div>
  );
}

