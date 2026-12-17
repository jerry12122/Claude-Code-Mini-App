// ── 側欄寬度拖曳 ───────────────────────────────────────────────────────────────
// 拖曳中只改 <aside> 的 inline width，不更新 React 狀態，避免每次滑鼠移動都重繪整個 App；
// 放開時才寫回狀態與 localStorage。

function useSidebarResize(asideRef) {
  const [sidebarWidthPx, setSidebarWidthPx] = useState(() =>
    typeof window !== 'undefined' ? clampSidebarWidthPx(readStoredSidebarWidthPx()) : SIDEBAR_WIDTH_DEFAULT
  );
  const lastSidebarWidthRef = useRef(sidebarWidthPx);

  useEffect(() => {
    lastSidebarWidthRef.current = sidebarWidthPx;
  }, [sidebarWidthPx]);

  useEffect(() => {
    const onResize = () => {
      setSidebarWidthPx((w) => clampSidebarWidthPx(w));
    };
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  const handleSidebarResizeStart = useCallback((e) => {
    if (e.button !== undefined && e.button !== 0) return;
    e.preventDefault();
    const getX = (ev) => {
      if (ev.touches && ev.touches.length) return ev.touches[0].clientX;
      return ev.clientX;
    };
    const startX = getX(e);
    const startW = lastSidebarWidthRef.current;
    let pending = startW;
    let frame = 0;

    const onMove = (ev) => {
      ev.preventDefault();
      pending = clampSidebarWidthPx(startW + (getX(ev) - startX));
      if (frame) return;
      frame = requestAnimationFrame(() => {
        frame = 0;
        if (asideRef.current) asideRef.current.style.width = `${pending}px`;
      });
    };

    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
      document.removeEventListener('touchmove', onMove);
      document.removeEventListener('touchend', onUp);
      document.removeEventListener('touchcancel', onUp);
      if (frame) cancelAnimationFrame(frame);
      frame = 0;
      document.body.style.cursor = '';
      document.body.style.userSelect = '';
      lastSidebarWidthRef.current = pending;
      setSidebarWidthPx(pending);
      try {
        localStorage.setItem(SIDEBAR_WIDTH_STORAGE_KEY, String(pending));
      } catch (_) {}
    };

    if (e.type === 'touchstart') {
      document.addEventListener('touchmove', onMove, { passive: false });
      document.addEventListener('touchend', onUp);
      document.addEventListener('touchcancel', onUp);
    } else {
      document.addEventListener('mousemove', onMove);
      document.addEventListener('mouseup', onUp);
      document.body.style.cursor = 'col-resize';
      document.body.style.userSelect = 'none';
    }
  }, [asideRef]);

  return { sidebarWidthPx, handleSidebarResizeStart };
}
