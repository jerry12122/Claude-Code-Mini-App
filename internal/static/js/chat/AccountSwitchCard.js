// 額度用完時的提醒卡：可以一鍵切到同 agent 的另一個帳號繼續（帶著對話過去），或等額度恢復。
// 切換走 POST /sessions/:id/launch；成功後由呼叫端重送失敗的訊息或恢復佇列。
function AccountSwitchCard({ session, offer, onContinue, onDismiss }) {
  const [busy, setBusy] = useState('');
  const [error, setError] = useState('');
  const resetDate = offer.resets_at ? new Date(offer.resets_at) : null;
  const resetText = resetDate && !Number.isNaN(resetDate.getTime())
    ? `，${resetDate.toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })} 恢復`
    : '';

  const switchTo = async (c) => {
    if (busy) return;
    setBusy(c.name); setError('');
    try {
      const res = await apiFetch(`/sessions/${encodeURIComponent(session.id)}/launch`, {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ agent_profile: c.name, carry: true }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || '沒有切換成功');
      showToast(`已切到「${c.label || c.name}」${data.fresh ? '，對話紀錄沒帶過去，會附上最近的對話摘錄' : ''}`);
      onContinue(offer);
    } catch (err) {
      setError(err.message || '沒有切換成功');
      setBusy('');
    }
  };

  return (
    <div role="status" className="mx-3 mb-2 rounded-lg border border-ra-line bg-ra-card px-3 py-2 text-xs text-ra-t2 sm:mx-7">
      <p className="text-ra-t1">「{offer.label || offer.account}」帳號的{offer.window || '額度'}用完了{resetText}。</p>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        {offer.candidates.map((c) => (
          <button key={c.name} type="button" disabled={!!busy} onClick={() => switchTo(c)} className="ra-btn ra-btn-primary">
            {busy === c.name ? '切換中…' : `切到「${c.label || c.name}」繼續`}
            {c.percent != null && busy !== c.name ? `（已用 ${Math.round(c.percent)}%）` : ''}
          </button>
        ))}
        <button type="button" disabled={!!busy} onClick={onDismiss} className="ra-btn ra-btn-quiet">先不要</button>
      </div>
      {error ? <div role="alert" className="mt-1 text-xs text-red-300">{error}</div> : null}
    </div>
  );
}
