// 按鈕用共用的 .ra-btn（index.html）。下列 token 仍留在產生的樣式檔裡，等之後重產樣式檔時再一起清。
// tailwind-keep: bg-red-600 hover:bg-red-500
/** 側欄的「工作室」區塊：列表、新增、更多操作（編輯／刪除）。訪客看不到（也打不到 /rooms，後端一律 403）。
 *  刪除工作室只移除分組與工作室資料，不會刪除成員 session。主題空間則會刪主題對話，總管會話保留。 */

function RoomDeleteDialog({ room, onClose, onDeleted }) {
  const tasksMode = roomIsTasksMode(room);
  const confirmDelete = async () => {
    try {
      const res = await apiFetch(roomUrl(room.id), { method: 'DELETE' });
      if (!res.ok && res.status !== 404) return await readApiError(res, '刪除工作室失敗');
    } catch (_) {
      return '網路錯誤，請稍後再試';
    }
    onDeleted(room);
    return '';
  };
  return (
    <ConfirmDialog
      title={`刪除工作室「${room.name}」？`}
      description={tasksMode
        ? <>會刪除這個主題空間裡的<strong className="text-ra-t1">主題和主題對話</strong>。總管的對話會保留，並回到左側會話列表。此動作無法復原。</>
        : <>只會移除這個工作室與成員分組，<strong className="text-ra-t1">不會刪除</strong>其中任何會話或對話紀錄。此動作無法復原。</>}
      confirmLabel="確認刪除"
      busyLabel="刪除中…"
      onConfirm={confirmDelete}
      onClose={onClose}
    />
  );
}

function RoomsSection({ sessions, activeRoomId, onOpenRoom, onOpenSession, onRoomDeleted, touch }) {
  const [rooms, setRooms] = useState([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState('');
  const [menu, setMenu] = useState(null);
  const [form, setForm] = useState(null);       // { room: null | detail }
  const [deleting, setDeleting] = useState(null);
  const closeMenu = useCallback(() => setMenu(null), []);
  const generation = useRef(0);

  const load = useCallback(async () => {
    const mine = ++generation.current;
    try {
      const res = await apiFetch(roomsUrl());
      if (mine !== generation.current) return;
      if (!res.ok) { setError(await readApiError(res, '載入工作室失敗')); return; }
      const data = await res.json();
      if (mine !== generation.current) return;
      const list = Array.isArray(data) ? data : [];
      rememberRoomModes(list);
      setRooms(list);
      setError(''); setLoaded(true);
    } catch (_) {
      if (mine === generation.current) setError('載入工作室失敗');
    }
  }, []);

  useEffect(() => {
    if (isGuestMode) return undefined;
    load();
    let debounce = null;
    const schedule = () => {
      clearTimeout(debounce);
      debounce = setTimeout(load, 150);
    };
    window.addEventListener(ROOMS_CHANGED_EVENT, schedule);
    window.addEventListener(TASKS_CHANGED_EVENT, schedule);
    window.addEventListener('miniapp:sessions-changed', schedule);
    return () => {
      ++generation.current;
      clearTimeout(debounce);
      window.removeEventListener(ROOMS_CHANGED_EVENT, schedule);
      window.removeEventListener(TASKS_CHANGED_EVENT, schedule);
      window.removeEventListener('miniapp:sessions-changed', schedule);
    };
  }, [load]);

  // session 被刪除會連帶移除成員，成員數要跟著更新。
  const sessionCount = sessions.length;
  useEffect(() => { if (!isGuestMode && loaded) load(); }, [sessionCount]);

  if (isGuestMode) return null;

  const notify = () => window.dispatchEvent(new Event(ROOMS_CHANGED_EVENT));
  const sessionMap = useMemo(
    () => new Map((Array.isArray(sessions) ? sessions : []).map((s) => [s.id, s])),
    [sessions]
  );
  const menuRoom = menu ? rooms.find((r) => r.id === menu.roomId) : null;

  // 蘋果與玻璃風格沒有工作室時不佔版面，改從列表的「更多」新增。
  const skin = useSkin();
  useEffect(() => {
    const create = () => setForm({ room: null });
    window.addEventListener(NEW_ROOM_EVENT, create);
    return () => window.removeEventListener(NEW_ROOM_EVENT, create);
  }, []);

  const openEdit = async (room) => {
    try {
      const res = await apiFetch(roomUrl(room.id));
      if (!res.ok) { showToast(await readApiError(res, '載入工作室失敗'), { error: true }); return; }
      setForm({ room: await res.json() });
    } catch (_) {
      showToast('載入工作室失敗', { error: true });
    }
  };

  const menuItems = menuRoom ? [
    { label: '編輯／交接 PM', onSelect: () => openEdit(menuRoom) },
    { label: '刪除', danger: true, onSelect: () => setDeleting(menuRoom) },
  ] : [];

  return (
    <>
    {/* 放在工作室區塊外：蘋果與玻璃風格沒有工作室時會藏起整個區塊。 */}
    <AttentionInbox rooms={rooms} sessions={sessions} onOpenRoom={onOpenRoom} onOpenSession={onOpenSession} />
    <section className="ra-rooms mt-2" data-empty={skin && loaded && !error && rooms.length === 0 ? '' : undefined} aria-label="工作室">
      <div className="flex items-center gap-1 px-2 py-1.5">
        <h2 className="flex min-w-0 flex-1 items-center gap-1.5 text-[12.5px] font-bold text-ra-t3">
          <svg viewBox="0 0 24 24" className="h-3.5 w-3.5 shrink-0" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="M4 18v-1a4 4 0 0 1 4-4h4a4 4 0 0 1 4 4v1m2-5a4 4 0 0 1 3 4v1M13 7a3 3 0 1 1-6 0 3 3 0 0 1 6 0Zm4-3a3 3 0 0 1 0 6" /></svg>
          工作室
        </h2>
        <button type="button" onClick={() => setForm({ room: null })} aria-label="新增工作室" title="新增工作室"
          className="shrink-0 rounded-md px-1.5 py-1 text-[13px] leading-none font-semibold text-violet-400 hover:bg-violet-500/10 hover:text-violet-300 focus:outline-none focus-visible:ring-2 focus-visible:ring-violet-500/50">＋</button>
      </div>
      {error ? <div role="alert" className="px-2 pb-1 text-[11px] text-red-300">{error}</div> : null}
      {loaded && rooms.length === 0 && !error ? <div className="px-3 pb-2 text-[11px] text-ra-t5">尚無工作室，點 ＋ 建立</div> : null}
      <ul className="ra-room-list ml-[18px] border-l border-ra-line-soft pl-2.5">
        {rooms.map((r) => {
          const active = r.id === activeRoomId;
          const tasksMode = roomIsTasksMode(r);
          const roomStatus = tasksMode ? (r.status || '') : roomAggregateStatus(r, sessionMap);
          const statusProxy = { status: roomStatus };
          const statusClass = sessionStatusDotClass(statusProxy);
          const statusLabel = sessionStatusLabel(statusProxy);
          const needsYou = Number(r.needs_you) || 0;
          const unread = Number(r.unread) || 0;
          return (
            <li key={r.id} className={'ra-session-card room-list-card group/card' + (active ? ' active' : '')}>
              <div className="flex min-w-0 items-center">
                <button type="button" onClick={() => onOpenRoom(r.id)} aria-current={active ? 'true' : undefined}
                  title={`${r.name}（${tasksMode ? '' : r.member_count + ' 位成員'}${statusLabel ? (tasksMode ? '' : ' · ') + statusLabel : ''}${needsYou ? ' · 等你 ' + needsYou : ''}${unread ? ' · 新結果' : ''}）`}
                  className="room-list-open flex min-w-0 flex-1 items-center gap-2 px-2.5 py-[7px] text-left focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400 rounded-lg">
                  {tasksMode ? null : (
                    <span className="inline-flex h-[22px] shrink-0 items-center justify-center gap-0.5 px-1 text-[11px] tabular-nums text-ra-t4" aria-label={`${r.member_count} 位成員`}><RaIcon name="users" className="w-3 h-3" />{r.member_count}</span>
                  )}
                  <span className="room-list-name min-w-0 flex-1 truncate text-[13.5px] font-medium leading-snug text-ra-t3">{r.name}</span>
                  {needsYou > 0 ? (
                    <span className="shrink-0 rounded-full bg-amber-500/15 px-1.5 text-[11px] font-semibold text-amber-300" aria-label={`等你 ${needsYou}`}>等你 {needsYou}</span>
                  ) : null}
                  {unread > 0 ? (
                    <span className="ra-status-dot unread" title="有新結果" aria-label="有新結果" />
                  ) : null}
                  {statusClass && !(needsYou > 0) ? (
                    <span
                      className={statusClass}
                      title={statusLabel}
                      aria-label={statusLabel}
                    />
                  ) : null}
                </button>
                <button type="button" data-context-surface aria-label={`更多操作：${r.name}`} aria-haspopup="menu"
                  className="room-list-menu shrink-0 min-w-[32px] rounded-lg text-ra-t4 hover:bg-ra-raised hover:text-ra-t1 focus-visible:outline focus-visible:outline-2 focus-visible:outline-violet-400"
                  onClick={(e) => { e.stopPropagation(); setMenu(openContextPayload(e, { roomId: r.id }, touch)); }}>⋯</button>
              </div>
            </li>
          );
        })}
      </ul>
      <ContextMenu menu={menuRoom ? menu : null} items={menuItems} onClose={closeMenu} label="工作室操作" />
      {form ? (
        <RoomFormModal room={form.room} sessions={sessions} onClose={() => setForm(null)} onSaved={notify} />
      ) : null}
      {deleting ? (
        <RoomDeleteDialog room={deleting} onClose={() => setDeleting(null)}
          onDeleted={(r) => {
            notify();
            onRoomDeleted(r.id);
            showToast(roomIsTasksMode(r) ? '已刪除主題空間，總管對話已保留' : '已刪除工作室，會話未受影響');
          }} />
      ) : null}
    </section>
    </>
  );
}
