// 找出「貼著線」的控制項：下拉選單、輸入框、按鈕、開關、設定列右側的值，
// 和分隔線或外框（border-top／border-bottom）之間的距離不到 minGap 像素。
// 用法：page.evaluate(SCRIPT, {root: 'dialog.ra-dialog-settings', minGap: 4})
// 回傳 [{control, line, side, gap}]，gap 是控制項外緣到線的距離（像素，四捨五入到 0.5）。
({ root = 'body', minGap = 4 } = {}) => {
  const scope = document.querySelector(root);
  if (!scope) return [];
  const CONTROL = 'select, textarea, button, [role="switch"], .ra-set-seg, .ra-set-control > *, '
    + 'input:not([type="hidden"]):not([type="checkbox"]):not([type="radio"])';
  const shown = (el) => {
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return null;
    for (let p = el; p && p.nodeType === 1; p = p.parentElement) {
      const cs = getComputedStyle(p);
      if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return null;
    }
    return r;
  };
  // 計算後的顏色可能是 rgb()、rgba() 或 oklch(... / a)，只看透明度。
  const alpha = (color) => {
    if (!color || color === 'transparent') return 0;
    const slash = color.match(/\/\s*([\d.]+)(%?)\s*\)$/);
    if (slash) return parseFloat(slash[1]) / (slash[2] ? 100 : 1);
    const rgba = color.match(/^rgba\((?:[^,]+,){3}\s*([\d.]+)\s*\)$/);
    return rgba ? parseFloat(rgba[1]) : 1;
  };
  const describe = (el) => {
    const cls = typeof el.className === 'string' ? el.className.trim().split(/\s+/).filter((c) => c.startsWith('ra-')).slice(0, 2) : [];
    const label = el.getAttribute('aria-label') || el.id || (el.textContent || '').replace(/\s+/g, ' ').trim().slice(0, 30);
    return el.tagName.toLowerCase() + (cls.length ? '.' + cls.join('.') : '') + (label ? ` "${label}"` : '');
  };
  const isControl = (el) => el.matches(CONTROL);

  const lines = [];
  for (const el of [scope, ...scope.querySelectorAll('*')]) {
    if (isControl(el) || el.closest('.ra-set-seg, select, button')) continue;
    const r = shown(el);
    if (!r || r.width < 40) continue;
    const cs = getComputedStyle(el);
    for (const side of ['top', 'bottom']) {
      const w = parseFloat(cs[`border${side === 'top' ? 'Top' : 'Bottom'}Width`]) || 0;
      const style = cs[`border${side === 'top' ? 'Top' : 'Bottom'}Style`];
      const color = cs[`border${side === 'top' ? 'Top' : 'Bottom'}Color`];
      if (w <= 0 || style === 'none' || style === 'hidden' || alpha(color) < 0.05) continue;
      const y1 = side === 'top' ? r.top : r.bottom - w;
      lines.push({ el, side, x1: r.left, x2: r.right, y1, y2: y1 + w, height: r.height });
    }
  }

  const out = [];
  const seen = new Set();
  for (const c of scope.querySelectorAll(CONTROL)) {
    // 組合控制項（分段按鈕裡的按鈕、下拉裡的選項）只看外層。
    if (c.parentElement && c.parentElement.closest('.ra-set-seg, select, button')) continue;
    const rc = shown(c);
    if (!rc) continue;
    // 被捲動容器裁掉、或被別的層蓋住（例如捲到對話框底列下面）的控制項看不到，不算。
    const cx = rc.left + rc.width / 2;
    const cy = rc.top + rc.height / 2;
    if (cx >= 0 && cy >= 0 && cx < innerWidth && cy < innerHeight) {
      const hit = document.elementFromPoint(cx, cy);
      if (hit && !c.contains(hit) && !hit.contains(c)) continue;
    }
    for (const l of lines) {
      if (l.el === c || c.contains(l.el)) continue;
      const x1 = Math.max(l.x1, rc.left);
      const x2 = Math.min(l.x2, rc.right);
      if (x2 - x1 <= 4) continue;
      let gap;
      if (l.el.contains(c)) {
        // 外框：控制項離框內緣。只包住控制項的小外框（例如輸入框外的膠囊）不算。
        if (l.height < rc.height + 16) continue;
        gap = l.side === 'top' ? rc.top - l.y2 : l.y1 - rc.bottom;
      } else if (l.y1 >= rc.bottom - 2) {
        gap = l.y1 - rc.bottom;
      } else if (l.y2 <= rc.top + 2) {
        gap = rc.top - l.y2;
      } else {
        continue; // 線穿過控制項，不是上下貼線
      }
      if (gap < -2 || gap >= minGap) continue;
      // 線被別的東西蓋住（例如底部抽屜下面的區塊）就看不到，不算。取線上離控制項較遠的那一側、
      // 左中右三點，三點都被蓋住才跳過；畫面外的量不到，照算。
      const lineAbove = l.el.contains(c) ? l.side === 'top' : l.y2 <= rc.top + 2;
      const my = lineAbove ? l.y1 + 0.2 : l.y2 - 0.2;
      const xs = [x1 + 2, (x1 + x2) / 2, x2 - 2];
      const covered = xs.every((mx) => {
        if (mx < 0 || my < 0 || mx >= innerWidth || my >= innerHeight) return false;
        const hit = document.elementFromPoint(mx, my);
        return !!hit && hit !== l.el && !l.el.contains(hit) && !hit.contains(l.el);
      });
      if (covered) continue;
      const key = describe(c) + '|' + describe(l.el) + '|' + l.side;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ control: describe(c), line: describe(l.el), side: l.side, gap: Math.round(gap * 2) / 2 });
    }
  }
  return out;
}
