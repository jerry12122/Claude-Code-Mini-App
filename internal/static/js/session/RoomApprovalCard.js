// 工作室裡等使用者回答的批准卡：列出要動的對象與後果，明確的「批准」「取消」兩顆鈕。
const ROOM_APPROVAL_LABELS = {
  delete_session: '刪除成員',
  delete_sessions: '刪除多位成員',
  reset_session: '重置成員對話',
  room_delete: '刪除這間工作室',
};

function RoomApprovalCard({ approval, busy, error, onAnswer }) {
  if (!approval) return null;
  const label = ROOM_APPROVAL_LABELS[approval.action] || approval.action;
  const targets = approval.targets || [];
  return <section role="region" aria-label="待你確認的操作" className="ra-enter-up shrink-0 border-t border-ra-line-soft bg-ra-card px-3 py-2 text-xs" style={{ maxHeight: '50vh', overflowY: 'auto' }}>
    <p role="alert" className="font-semibold text-ra-t1">PM 要求：{label}（{targets.length} 項），需要你批准；五分鐘內有效</p>
    <ul className="my-1 text-ra-t2">{targets.map(t => <li key={t.id} className="truncate" title={t.id}>{t.name || t.id}</li>)}</ul>
    <p className="text-ra-t3">{approval.consequence}</p>
    {error ? <p role="alert" className="text-rose-400">{error}</p> : null}
    <div className="mt-2 flex gap-2">
      <button type="button" disabled={busy} onClick={() => onAnswer('cancel')} className="min-h-11 rounded-lg border border-ra-line-strong px-3 py-2 text-ra-t2 disabled:opacity-40">取消</button>
      <button type="button" disabled={busy} onClick={() => onAnswer('approve')} className="min-h-11 rounded-lg bg-blue-700 px-3 py-2 text-white hover:bg-blue-600 disabled:opacity-40">{busy ? '送出中…' : '批准'}</button>
    </div>
  </section>;
}
