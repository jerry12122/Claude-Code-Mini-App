// 額度用完時的提醒卡：可以開一個用其他帳號的新會話接手，或等額度恢復。
// 按下去只打開新建會話表單，不改原會話的帳號。
function AccountSwitchCard({ offer, onTakeover, onDismiss }) {
  const resetDate = offer.resets_at ? new Date(offer.resets_at) : null;
  const resetText = resetDate && !Number.isNaN(resetDate.getTime())
    ? `，${resetDate.toLocaleString([], { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit' })} 恢復`
    : '';

  return (
    <div role="status" className="mx-3 mb-2 rounded-lg border border-ra-line bg-ra-card px-3 py-2 text-xs text-ra-t2 sm:mx-7">
      <p className="text-ra-t1">「{offer.label || offer.account}」帳號的{offer.window || '額度'}用完了{resetText}。</p>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        {offer.candidates.map((c) => (
          <button key={c.name} type="button" onClick={() => onTakeover(c)} className="ra-btn ra-btn-primary">
            {`用「${c.label || c.name}」開新會話接手`}
            {c.percent != null ? `（已用 ${Math.round(c.percent)}%）` : ''}
          </button>
        ))}
        <button type="button" onClick={onDismiss} className="ra-btn">先不要</button>
      </div>
    </div>
  );
}
