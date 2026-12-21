/**
 * 新建會話與切換啟動設定用的工作目錄選擇：讀獨立目錄清單，不隨 session 刪除消失。
 * 桌面版旁邊多一顆「瀏覽…」開系統的資料夾選擇視窗；選到清單外的資料夾時下拉選單會把它列在最前面。
 */
function WorkDirPicker({ value, onChange }) {
  const [dirs, setDirs] = useState([]);
  const [customDir, setCustomDir] = useState(false);

  useEffect(() => {
    let cancelled = false;
    apiFetch('/work-dirs')
      .then((res) => (res.ok ? res.json() : []))
      .then((data) => {
        if (!cancelled) setDirs(Array.isArray(data) ? data.filter(Boolean) : []);
      })
      .catch(() => { if (!cancelled) setDirs([]); });
    return () => { cancelled = true; };
  }, []);

  const showInput = customDir || dirs.length === 0;
  const options = value && !dirs.includes(value) ? [value, ...dirs] : dirs;
  const selectValue = options.includes(value) ? value : '';

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between">
        <div className="text-[10px] uppercase tracking-wide text-gray-500">工作目錄</div>
        {dirs.length > 0 && (
          <button
            type="button"
            onClick={() => setCustomDir((v) => !v)}
            className="text-[11px] text-violet-400 hover:text-violet-300"
          >
            {showInput ? '改選既有目錄' : '自訂目錄…'}
          </button>
        )}
      </div>
      <div className="flex items-stretch gap-2">
        {showInput ? (
          <input
            value={value}
            onChange={(e) => onChange(e.target.value)}
            aria-label="工作目錄"
            placeholder="工作目錄（選填，如 /home/user/project）"
            className="min-w-0 flex-1 bg-gray-800 border border-gray-700 rounded-lg px-3 py-2 text-sm text-gray-200 placeholder-gray-500 font-mono focus:outline-none focus:border-violet-600"
          />
        ) : (
          <select
            value={selectValue}
            onChange={(e) => onChange(e.target.value)}
            aria-label="工作目錄"
            className="min-w-0 flex-1 bg-gray-800 border border-gray-700 rounded-lg px-3 py-2 text-sm text-gray-200"
          >
            <option value="">（未設定工作目錄）</option>
            {options.map((d) => (
              <option key={d} value={d}>{workDirGroupShortLabel(d)}</option>
            ))}
          </select>
        )}
        <FolderPickButton value={value} onPick={onChange} label="工作目錄" />
      </div>
    </div>
  );
}
