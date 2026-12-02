// ── 工作室待批准卡的資料 hook（無 JSX）──────────────────────────────────────
// 刪除成員、重置、刪除工作室等操作要使用者在這裡批准：後端把一張卡放在工作室，PM 的工具最多等五分鐘。
// 輪詢 GET /rooms/:id/approval 取得卡片；回答走 POST。agent 憑證在後端被拒，所以只有使用者的連線答得了。

function useRoomApproval(roomId) {
  const [approval, setApproval] = useState(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const generation = useRef(0);
  const load = useCallback(async () => {
    const mine = ++generation.current;
    try {
      const res = await apiFetch(roomUrl(roomId) + '/approval');
      if (mine !== generation.current || !res.ok) return; // 失敗保留現狀，下一輪再問
      const data = await res.json();
      if (mine === generation.current) setApproval(data.approval || null);
    } catch (_) { /* 網路暫斷：下一輪輪詢再試 */ }
  }, [roomId]);
  useEffect(() => {
    setApproval(null); setError('');
    load();
    const stop = startRoomPoller({ tick: load });
    return () => { ++generation.current; stop(); };
  }, [load]);
  const answer = useCallback(async (decision) => {
    if (!approval || busy) return;
    setBusy(true); setError('');
    try {
      const res = await apiFetch(roomUrl(roomId) + '/approval', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: approval.id, decision }),
      });
      if (!res.ok) throw new Error(await roomApiError(res, '回答失敗，這張確認可能已逾時'));
      setApproval(null);
    } catch (err) {
      setError(err.message || '回答失敗');
      load();
    } finally { setBusy(false); }
  }, [roomId, approval, busy, load]);
  return { approval, busy, error, answer };
}
