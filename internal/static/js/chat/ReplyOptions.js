/** agent 回覆結尾的選項按鈕：點一下就把那行原文當成下一則訊息送出。只畫在最新一則、閒置時的回覆下面。 */
function ReplyOptionButtons({ options, disabled, onPick }) {
  if (!options.length) return null;
  return (
    <div role="group" aria-label="回覆選項" className="flex flex-wrap gap-2" data-reply-options>
      {options.map((option, i) => (
        <button key={i} type="button" disabled={disabled}
          onClick={(e) => { e.stopPropagation(); onPick(option); }}
          className="min-h-11 max-w-full rounded-xl border border-ra-line bg-ra-card px-3 py-2 text-left text-sm text-ra-t2 break-words hover:bg-ra-hover hover:text-ra-t1 disabled:opacity-40">
          {option}
        </button>
      ))}
    </div>
  );
}
