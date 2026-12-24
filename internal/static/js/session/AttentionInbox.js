/** 側欄最上面的「等你處理」：把各任務空間要授權、有新結果的項目列在一起，點了直接開到那裡。
 *  沒有項目時整塊不畫。資料用既有的任務列表 API，只抓有 needs_you／unread 的空間。 */

const ATTENTION_PREVIEW = 5;

function attentionItems(room, tasks) {
  const items = [];
  for (const task of tasks) {
    const needs = task.state === 'needs_you';
    if (!needs && !(task.state === 'result' && task.unread_count > 0)) continue;
    items.push({ key: task.id, roomId: room.id, roomName: room.name, taskId: task.id, title: task.title, needs });
  }
  // 空間的 needs_you 含總管；任務對不齊的部分就是總管在等。
  if ((Number(room.needs_you) || 0) > items.filter((item) => item.needs).length) {
    items.push({ key: room.id, roomId: room.id, roomName: room.name, taskId: TASK_MANAGER_VIEW, title: '總管', needs: true });
  }
  return items;
}

function AttentionInbox({ rooms, onOpenRoom }) {
  const [items, setItems] = useState([]);
  const [showAll, setShowAll] = useState(false);

  useEffect(() => {
    let stale = false;
    const waiting = rooms.filter((room) => roomIsTasksMode(room) && (room.needs_you > 0 || room.unread > 0));
    Promise.all(waiting.map(async (room) => {
      try {
        const res = await apiFetch(roomTasksUrl(room.id));
        if (!res.ok) return [];
        const data = await res.json();
        return attentionItems(room, Array.isArray(data.tasks) ? data.tasks : []);
      } catch (_) {
        return [];
      }
    })).then((lists) => {
      if (!stale) setItems(lists.flat().sort((a, b) => Number(b.needs) - Number(a.needs)));
    });
    return () => { stale = true; };
  }, [rooms]);

  if (items.length === 0) return null;

  const open = (item) => {
    rememberOpenTask(item.roomId, item.taskId); // 空間已開著時靠這個事件切換
    onOpenRoom(item.roomId, item.taskId);
  };

  return (
    <div className="mb-2 px-2" role="group" aria-label="等你處理">
      <h2 className="flex items-center gap-1.5 py-1.5 text-[12.5px] font-bold text-ra-t2">
        等你處理
        <span className="rounded-full bg-ra-raised px-1.5 text-[11px] font-semibold tabular-nums text-ra-t3">{items.length}</span>
      </h2>
      <ul className="overflow-hidden rounded-xl border border-ra-line-soft bg-ra-card divide-y divide-ra-line-soft">
        {(showAll ? items : items.slice(0, ATTENTION_PREVIEW)).map((item) => (
          <li key={item.key}>
            <button type="button" onClick={() => open(item)}
              className="flex min-h-11 w-full min-w-0 items-center gap-2.5 px-2.5 py-1.5 text-left hover:bg-ra-raised focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-violet-400">
              <span className={item.needs ? 'ra-status-ask' : 'ra-status-dot unread'} aria-hidden="true" />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-medium leading-snug text-ra-t1">{item.title}</span>
                <span className="block truncate text-[11px] leading-snug text-ra-t4">{item.roomName}</span>
              </span>
              <span className={'shrink-0 text-[11px] font-semibold ' + (item.needs ? 'text-amber-300' : 'text-ra-t4')}>
                {item.needs ? '要授權' : '新結果'}
              </span>
            </button>
          </li>
        ))}
      </ul>
      {items.length > ATTENTION_PREVIEW ? (
        <button type="button" onClick={() => setShowAll((v) => !v)} aria-expanded={showAll}
          className="min-h-11 w-full rounded-lg text-[12px] text-ra-t3 hover:bg-ra-raised">
          {showAll ? '收合' : `顯示全部 ${items.length} 項`}
        </button>
      ) : null}
    </div>
  );
}
