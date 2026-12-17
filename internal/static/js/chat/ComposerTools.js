// A pending history.back must finish before another composer can own the top entry.
let composerToolsBackPending = false;
let composerToolsDisplayTransition;

function canTransitionDisplay() {
  if (composerToolsDisplayTransition !== undefined) return composerToolsDisplayTransition;
  if (!CSS.supports('transition-behavior', 'allow-discrete')) return false;
  const probe = document.createElement('div');
  probe.style.cssText = 'position:fixed;visibility:hidden;transition:display 1s allow-discrete!important;display:block';
  document.body.appendChild(probe);
  getComputedStyle(probe).display;
  probe.style.display = 'none';
  composerToolsDisplayTransition = getComputedStyle(probe).display === 'block';
  probe.remove();
  return composerToolsDisplayTransition;
}

// ponytail: 同一個抽屜共用短逾時，避免動畫取消或暫停時無法關閉。
async function closeComposerTools(dialog, finish) {
  if (!dialog?.open || matchMedia('(prefers-reduced-motion: reduce)').matches ||
      (CSS.supports('overlay', 'auto') && canTransitionDisplay())) {
    finish();
    return;
  }
  if (dialog.hasAttribute('data-closing')) return;
  dialog.setAttribute('data-closing', '');
  const animations = dialog.getAnimations?.({ subtree: true }) || [];
  if (animations.length) {
    let timeout;
    await Promise.race([
      Promise.allSettled(animations.map(animation => animation.finished)),
      new Promise(resolve => { timeout = setTimeout(resolve, 350); }),
    ]);
    clearTimeout(timeout);
  }
  if (!dialog.hasAttribute('data-closing')) return;
  dialog.removeAttribute('data-closing');
  finish();
}

function ComposerToolChoice({ id, label, value, options, onChange, disabled, danger, sheet, pending }) {
  const name = React.useId();
  const selected = options.find(option => option.value === value);
  const choices = selected ? options : [...options, { value, label: value || '預設' }];
  if (!sheet.page) return (
    <button type="button" className={'ra-tool-row' + (danger ? ' danger' : '')}
      data-tool={id} aria-label={label} aria-busy={pending} disabled={disabled}
      onClick={() => sheet.setPage({ id, label })}>
      <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        {label === '模型' ? <><path d="m12 3 9 5-9 5-9-5 9-5ZM3 12l9 5 9-5M3 16l9 5 9-5" /></>
          : label === '思考強度' ? <><path d="M9 18h6M10 21h4M8 14a6 6 0 1 1 8 0c-1 .8-1 2-1 2H9s0-1.2-1-2Z" /></>
          : label === '權限' ? <path d="m12 3 8 3v6c0 5-8 9-8 9s-8-4-8-9V6l8-3Zm-4 9 3 3 5-6" />
          : <path d="m12 3 2.5 6.5L21 12l-6.5 2.5L12 21l-2.5-6.5L3 12l6.5-2.5L12 3Z" />}
      </svg>
      <span>{label}</span><span className="ra-tool-value">{selected?.label || value || '預設'}</span>
      <span aria-hidden="true">›</span>
    </button>
  );
  if (sheet.page.id !== id) return null;
  return (
    <fieldset className="ra-tool-choices" disabled={disabled}>
      <legend className="sr-only">選擇{label}</legend>
      {choices.map(option => (
        <label key={option.value} className={'ra-tool-row' + (['bypassPermissions', 'yolo'].includes(option.value) ? ' danger' : '')}>
          <span>{option.label}</span>
          <input type="radio" name={name} value={option.value} checked={value === option.value}
            onChange={() => { onChange(option.value); sheet.back(); }}
            onClick={() => { if (value === option.value) sheet.back(); }} />
          <span className="ra-tool-check" aria-hidden="true">✓</span>
        </label>
      ))}
    </fieldset>
  );
}

const CODEX_EXECUTION_MODES = [
  { value: 'exec', label: '一般執行' },
  { value: 'questions', label: 'Plan 問答（先規劃）' },
];

function CodexModeControl({ sheet, value, onChange, pending, disabled }) {
  const label = 'Codex 執行模式';
  const title = pending ? '正在切換 Codex 執行模式' : label;
  if (sheet) return <ComposerToolChoice id="chat-codex-mode" label={label} value={value}
    options={CODEX_EXECUTION_MODES} onChange={onChange} pending={pending} disabled={disabled || pending} sheet={sheet} />;
  return (
    <div className={selectWrapClass(true)} title={title}>
      <span className="ra-select-label" aria-hidden="true">執行</span>
      <select aria-label={label} aria-busy={pending} value={value} disabled={disabled || pending}
        onChange={event => onChange(event.target.value)} className={selectClass(true, false)}>
        {CODEX_EXECUTION_MODES.map(mode => <option key={mode.value} value={mode.value}>{mode.label}</option>)}
      </select>
      <SelectChevron compact />
    </div>
  );
}

function ComposerTools({ open, setOpen, enabled, children }) {
  const compact = useMediaQuery('(max-width: 639px), (max-width: 1023px) and (max-height: 500px) and (pointer: coarse)');
  const desktop = useMediaQuery('(min-width: 1024px), (min-width: 640px) and (pointer: fine)');
  const mobile = compact || (open && !desktop);
  const [page, setPage] = useState(null);
  const plusRef = useRef(null);
  const dialogRef = useRef(null);
  const originRef = useRef(null);
  const keyboardRef = useRef(null);
  const fullHeightRef = useRef(innerHeight);
  const stateRef = useRef({});
  const token = React.useId();
  const titleId = React.useId();
  const close = (restoreFocus = true) => {
    const dialog = dialogRef.current;
    const finish = () => {
      if (dialog?.open) dialog.close();
      keyboardRef.current = null;
      originRef.current = null;
      setOpen(false);
      setPage(null);
      if (restoreFocus && plusRef.current?.isConnected) plusRef.current.focus({ preventScroll: true });
    };
    if (restoreFocus) closeComposerTools(dialog, finish);
    else finish();
  };
  const back = () => {
    if (dialogRef.current?.hasAttribute('data-closing')) return;
    if (page) {
      originRef.current = page.id;
      setPage(null);
    } else close();
  };
  stateRef.current = { open, page, close, back };

  const releaseHistory = () => {
    if (composerToolsBackPending || history.state?.miniappComposerTools !== token) return;
    composerToolsBackPending = true;
    window.addEventListener('popstate', () => { composerToolsBackPending = false; }, { once: true });
    history.back();
  };
  useEffect(() => {
    const onPop = () => {
      const current = stateRef.current;
      if (!current.open) {
        // Consume our inactive Forward entry, so the next Back still leaves normally.
        releaseHistory();
        return;
      }
      if (history.state?.miniappComposerTools === token) return;
      if (current.page) {
        current.back();
        history.pushState({ ...history.state, miniappComposerTools: token }, '', location.href);
      } else current.close();
    };
    window.addEventListener('popstate', onPop);
    return () => {
      window.removeEventListener('popstate', onPop);
      releaseHistory();
    };
  }, []);

  useLayoutEffect(() => {
    if (!open || !mobile || !enabled || desktop) {
      if (open) close(false);
      return undefined;
    }
    const dialog = dialogRef.current;
    const viewport = window.visualViewport;
    const viewportHeight = () => Number.isFinite(viewport?.height) && viewport.height > 0 ? viewport.height : null;
    const viewportTop = () => Number.isFinite(viewport?.offsetTop) ? viewport.offsetTop : 0;
    const keyboardHeight = keyboardRef.current;
    keyboardRef.current = null;
    const position = () => {
      dialog.style.bottom = `${Math.max(0, innerHeight - viewportTop() - (viewportHeight() ?? innerHeight))}px`;
    };
    const tg = window.Telegram?.WebApp;
    const button = tg?.isVersionAtLeast?.('6.1') ? tg.BackButton : null;
    const onBack = () => stateRef.current.back();
    let wasVisible;
    let frame;
    let timeout;
    const show = () => {
      cancelAnimationFrame(frame);
      clearTimeout(timeout);
      const height = viewportHeight();
      const tgHeight = tg?.viewportHeight;
      const visibleHeight = height && (Number.isFinite(tgHeight) && tgHeight > 0 ? Math.min(height, tgHeight) : height);
      dialog.style.setProperty('--tools-height', visibleHeight ? `${visibleHeight * .7}px` : '70svh');
      position();
      dialog.showModal();
      dialog.querySelector('[data-tools-close]').focus({ preventScroll: true });
      history.pushState({ ...history.state, miniappComposerTools: token }, '', location.href);
      window.addEventListener('resize', position);
      viewport?.addEventListener('resize', position);
      viewport?.addEventListener('scroll', position);
      wasVisible = !!button?.isVisible;
      button?.show();
      button?.onClick(onBack);
      tg?.onEvent?.('viewportChanged', position);
    };
    if (keyboardHeight && viewportHeight()) {
      let height = viewportHeight();
      let top = viewportTop();
      let stableSince = performance.now();
      const wait = (now) => {
        const nextHeight = viewportHeight();
        const nextTop = viewportTop();
        if (Math.abs(nextHeight - height) > 1 || Math.abs(nextTop - top) > 1) {
          height = nextHeight;
          top = nextTop;
          stableSince = now;
        }
        if (!nextHeight || (nextHeight >= keyboardHeight - 100 && now - stableSince >= 64)) show();
        else frame = requestAnimationFrame(wait);
      };
      timeout = setTimeout(show, 350);
      frame = requestAnimationFrame(wait);
    } else show();
    return () => {
      clearTimeout(timeout);
      cancelAnimationFrame(frame);
      dialog.removeAttribute('data-closing');
      if (dialog.open) dialog.close();
      releaseHistory();
      window.removeEventListener('resize', position);
      viewport?.removeEventListener('resize', position);
      viewport?.removeEventListener('scroll', position);
      button?.offClick(onBack);
      if (button && wasVisible === false) button.hide();
      tg?.offEvent?.('viewportChanged', position);
    };
  }, [open, mobile, enabled, desktop]);

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    if (!open || !dialog?.open) return;
    dialog.querySelector('.ra-tools-body').scrollTop = 0;
    if (page) dialog.querySelector('input:checked')?.focus({ preventScroll: true });
    else if (originRef.current) {
      Array.from(dialog.querySelectorAll('[data-tool]')).find(el => el.dataset.tool === originRef.current)?.focus({ preventScroll: true });
      originRef.current = null;
    }
  }, [page, open]);

  if (!mobile) return <div className="ra-composer-tools">{children(null)}</div>;
  const sheet = { page, setPage, back, close };
  return (
    <>
      <button type="button" ref={plusRef} className="ra-composer-plus" aria-label="聊天工具"
        aria-haspopup="dialog" aria-expanded={open} aria-controls={titleId + '-dialog'} disabled={!enabled}
        onPointerDown={event => {
          if (document.activeElement?.matches('textarea[data-chat-input]')) event.preventDefault();
        }}
        onClick={() => {
          if (open || composerToolsBackPending) return;
          const input = document.activeElement;
          if (input?.matches('textarea[data-chat-input]')) {
            keyboardRef.current = Math.max(fullHeightRef.current, innerHeight);
            input.blur();
          } else fullHeightRef.current = innerHeight;
          setPage(null);
          setOpen(true);
        }}>
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="M12 5v14M5 12h14" /></svg>
      </button>
      {ReactDOM.createPortal(
        <dialog ref={dialogRef} id={titleId + '-dialog'} data-own-back className="ra-composer-sheet" aria-labelledby={titleId}
          onCancel={event => { event.preventDefault(); back(); }}
          onKeyDown={event => { if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); back(); } }}
          onClick={event => {
            if (event.target !== event.currentTarget) return;
            const rect = event.currentTarget.getBoundingClientRect();
            if (event.clientY < rect.top || event.clientY > rect.bottom || event.clientX < rect.left || event.clientX > rect.right) close();
          }}>
          <header className="ra-tools-header">
            {page && <button type="button" className="ra-tools-icon" aria-label="返回聊天工具" onClick={back}>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d="m14 6-6 6 6 6" /></svg>
            </button>}
            <h2 id={titleId}>{page ? '選擇' + page.label : '聊天工具'}</h2>
            <button type="button" data-tools-close className="ra-tools-icon" aria-label="關閉聊天工具" onClick={() => close()}>
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true"><path d="m6 6 12 12M6 18 18 6" /></svg>
            </button>
          </header>
          <div className="ra-tools-body">{children(sheet)}</div>
        </dialog>, document.body)}
    </>
  );
}
