/** 側欄最上面的「等你處理」：把普通會話與各主題空間要授權、有新結果的項目列在一起，點了直接開到那裡。
 *  沒有項目時整塊不畫。主題用既有的列表 API，只抓有 needs_you／unread 的空間；會話直接用側欄已有的資料。 */

const ATTENTION_PREVIEW = 5;

function attentionItems(room, tasks) {
  const items = [];
  for (const task of tasks) {
    const needs = task.state === 'needs_you';
    if (!needs && !(task.state === 'result' && task.unread_count > 0)) continue;
    items.push({ key: task.id, roomId: room.id, roomName: room.name, taskId: task.id, title: task.title, preview: task.attention_preview || '', needs });
  }
  // 空間的 needs_you 含總管；主題對不齊的部分就是總管在等。
  if ((Number(room.needs_you) || 0) > items.filter((item) => item.needs).length) {
    items.push({ key: room.id, roomId: room.id, roomName: room.name, taskId: TASK_MANAGER_VIEW, title: '總管', needs: true });
  }
  return items;
}

/** 等使用者授權或回答的會話。 */
function isAwaitingYou(session) {
  return String(session?.status || '').toLowerCase().startsWith('awaiting');
}

/** 普通會話：等你的在前，其次是跑完還沒看的，各自新的在前。
 *  工作室成員的結果是交給 PM 的，只有要授權時才列。 */
function sessionAttentionItems(sessions, rooms) {
  const members = new Set(rooms.flatMap((room) => room.member_ids || []));
  const items = [];
  for (const s of Array.isArray(sessions) ? sessions : []) {
    if (s.agent_type === 'telegram') continue;
    const needs = isAwaitingYou(s);
    const count = sessionUnreadCount(s);
    if (!needs && (s.status === 'running' || members.has(s.id) || !(count > 0 || s.manual_unread === true))) continue;
    items.push({
      key: s.id, session: s, needs, preview: s.attention_preview || '', title: s.name || '未命名', roomName: s.work_dir ? workDirBasename(s.work_dir) : '',
      label: needs ? (s.status === 'awaiting_input' ? '要回答' : '要授權') : (count > 0 ? '新結果' : '待回看'),
    });
  }
  return items.sort((a, b) => Number(b.needs) - Number(a.needs) || sessionLastActiveMs(b.session) - sessionLastActiveMs(a.session));
}

function AttentionInbox({ rooms, sessions, onOpenRoom, onOpenSession }) {
  const [taskItems, setTaskItems] = useState([]);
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
      if (!stale) setTaskItems(lists.flat());
    });
    return () => { stale = true; };
  }, [rooms]);

  const items = [...taskItems, ...sessionAttentionItems(sessions, rooms)].sort((a, b) => Number(b.needs) - Number(a.needs));
  if (items.length === 0) return null;

  const open = (item) => {
    if (item.session) { onOpenSession(item.session); return; }
    rememberOpenTask(item.roomId, item.taskId); // 空間已開著時靠這個事件切換
    onOpenRoom(item.roomId, item.taskId);
  };

  return (
    <div className="ra-attention mb-2 mt-2 px-2" role="group" aria-label="等你處理">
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
                <span className={(item.preview ? 'line-clamp-2 break-words' : 'block truncate') + ' text-[13px] font-medium leading-snug text-ra-t1'}>{item.preview || item.title}</span>
                <span className="flex min-w-0 items-center gap-2 text-[11px] leading-snug text-ra-t4">
                  <span className="min-w-0 flex-1 truncate">{[item.preview ? item.title : '', item.roomName].filter(Boolean).join(' · ')}</span>
                  <span className={'shrink-0 font-semibold ' + (item.needs ? 'text-amber-300' : 'text-ra-t4')}>{item.label || (item.needs ? '要授權' : '新結果')}</span>
                </span>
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
