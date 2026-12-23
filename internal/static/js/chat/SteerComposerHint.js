/** 輸入框附近的插話說明，以及回合中改為排隊的選項。 */
function SteerComposerHint({ hint, canPreferQueue, preferQueue, onPreferQueue }) {
  if (!hint) return null;
  return (
    <div className="mb-2 flex flex-wrap items-center gap-2 text-xs text-ra-t4" data-steer-hint>
      <p role="status" className="min-w-0 flex-1">{hint}</p>
      {canPreferQueue && (
        <button type="button" onClick={() => onPreferQueue(!preferQueue)}
          aria-pressed={preferQueue}
          className="shrink-0 rounded-md border border-ra-line-strong px-2 py-1 text-ra-t2 hover:text-violet-300">
          {preferQueue ? '改為插話' : '改為排隊'}
        </button>
      )}
    </div>
  );
}
