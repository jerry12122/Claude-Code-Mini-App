// 錯誤邊界：子元件 render 時拋錯，只換掉這一塊，不讓整棵 React 樹卸載成空白頁。
// resetKey 改變（例如換了 session、訊息內容更新）時清掉錯誤，重新嘗試 render。
class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props);
    this.state = { error: null, resetKey: props.resetKey };
  }

  static getDerivedStateFromError(error) {
    return { error };
  }

  static getDerivedStateFromProps(props, state) {
    if (props.resetKey !== state.resetKey) return { error: null, resetKey: props.resetKey };
    return null;
  }

  componentDidCatch(error, info) {
    try {
      console.error('[ErrorBoundary]', this.props.label || '', error, info && info.componentStack);
    } catch (_) {}
  }

  render() {
    if (!this.state.error) return this.props.children;
    const { fallback } = this.props;
    if (typeof fallback === 'function') return fallback(this.state.error);
    return fallback === undefined ? null : fallback;
  }
}

function reloadPage() {
  try { window.location.reload(); } catch (_) {}
}

// 單則訊息壞掉時的替代內容：只佔一行，其他訊息照常顯示。
function MessageRowErrorFallback() {
  return (
    <div role="status" data-row-error className="rounded-lg border border-ra-line px-3 py-2 text-xs text-ra-t4">
      這則訊息無法顯示
    </div>
  );
}

// 區塊（對話窗格、授權卡片）壞掉時的替代內容。
// onBack 有給時多一個「返回」：重新載入會還原到同一個畫面，所以要留一條離開的路。
function PanelErrorFallback({ message, onBack }) {
  return (
    <div role="alert" data-panel-error className="m-4 flex flex-col items-center gap-3 rounded-xl border border-ra-line p-4 text-center text-sm text-ra-t3">
      <div>{message || '這個區塊顯示時出錯了'}</div>
      <div className="flex flex-wrap justify-center gap-2">
        {typeof onBack === 'function' && (
          <button type="button" onClick={() => onBack()}
            className="min-h-11 rounded-lg border border-ra-line px-4 text-sm text-ra-t2 hover:bg-ra-raised">
            返回
          </button>
        )}
        <button type="button" onClick={reloadPage}
          className="min-h-11 rounded-lg border border-ra-line px-4 text-sm text-ra-t2 hover:bg-ra-raised">
          重新載入
        </button>
      </div>
    </div>
  );
}

// 整個 app 的最後一道防線：取代空白頁，給使用者一個重新載入的按鈕。
function AppErrorFallback() {
  return (
    <main role="alert" data-app-error className="flex h-app flex-col items-center justify-center gap-3 p-6 text-center">
      <div className="text-base text-ra-t1">畫面出錯了</div>
      <div className="text-sm text-ra-t3">對話內容都保存在伺服器上，重新載入通常就能恢復。</div>
      <button type="button" onClick={reloadPage}
        className="min-h-11 rounded-lg bg-violet-600 px-5 text-sm font-medium text-white hover:bg-violet-500">
        重新載入
      </button>
    </main>
  );
}
