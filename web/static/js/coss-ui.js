// coss-ui.js — 无外部依赖的轻量交互原语（替代 Tabler / Bootstrap JS）
const cossState = (window.__cossUIState ||= {
  instances: new WeakMap(),
  lastInput: 'pointer',
  openModals: [],
  backdrop: null,
  backdropAnim: null,
  backdropGen: 0,
  inputBound: false,
  delegated: false
});
const instances = cossState.instances;
function ctorKey(Ctor) { return typeof Ctor === 'string' ? Ctor : Ctor.name; }
function store(el, Ctor, create) {
  let map = instances.get(el);
  if (!map) { map = new Map(); instances.set(el, map); }
  const key = ctorKey(Ctor);
  let inst = map.get(key);
  if (!inst && create) { inst = create(); map.set(key, inst); }
  return inst || null;
}
function unstore(el, Ctor) { instances.get(el)?.delete(ctorKey(Ctor)); }

const EASE_CONTINUITY = 'cubic-bezier(0.32, 0.72, 0, 1)';
// 与 CSS cubic-bezier 等价的数值求解，用于逐帧生成需要多条曲线配合的关键帧。
function cubicBezier(x1, y1, x2, y2) {
  const cx = 3 * x1, bx = 3 * (x2 - x1) - cx, ax = 1 - cx - bx;
  const cy = 3 * y1, by = 3 * (y2 - y1) - cy, ay = 1 - cy - by;
  const sx = t => ((ax * t + bx) * t + cx) * t;
  const sy = t => ((ay * t + by) * t + cy) * t;
  const dx = t => (3 * ax * t + 2 * bx) * t + cx;
  return x => {
    if (x <= 0) return 0;
    if (x >= 1) return 1;
    let t = x;
    for (let i = 0; i < 8; i++) {
      const err = sx(t) - x;
      if (Math.abs(err) < 1e-6) return sy(t);
      const d = dx(t);
      if (Math.abs(d) < 1e-6) break;
      t -= err / d;
    }
    let lo = 0, hi = 1;
    t = x;
    for (let i = 0; i < 30; i++) {
      const v = sx(t);
      if (Math.abs(v - x) < 1e-6) break;
      if (v < x) lo = t; else hi = t;
      t = (lo + hi) / 2;
    }
    return sy(t);
  };
}
const easeContinuity = cubicBezier(0.32, 0.72, 0, 1);
const clamp01 = v => Math.max(0, Math.min(1, v));
if (!cossState.inputBound) {
  cossState.inputBound = true;
  document.addEventListener('keydown', e => {
    if (!e.metaKey && !e.ctrlKey && !e.altKey && e.key !== 'Shift') cossState.lastInput = 'keyboard';
  }, true);
  document.addEventListener('pointerdown', () => { cossState.lastInput = 'pointer'; }, true);
}

function prefersReducedMotion() {
  return Boolean(window.matchMedia?.('(prefers-reduced-motion: reduce)').matches);
}
function isDesktopFine() {
  return Boolean(window.matchMedia?.('(min-width: 768px) and (pointer: fine)').matches);
}
function panelDuration() {
  if (prefersReducedMotion()) return 150;
  if (isDesktopFine()) return cossState.lastInput === 'keyboard' ? 180 : 250;
  return cossState.lastInput === 'keyboard' ? 240 : 380;
}
function pillDuration() {
  if (prefersReducedMotion()) return 150;
  if (isDesktopFine()) return cossState.lastInput === 'keyboard' ? 200 : 280;
  return cossState.lastInput === 'keyboard' ? 300 : 420;
}
function expandDuration() {
  if (prefersReducedMotion()) return 150;
  if (isDesktopFine()) return cossState.lastInput === 'keyboard' ? 220 : 310;
  return cossState.lastInput === 'keyboard' ? 320 : 460;
}
function captureFrame(el) {
  const cs = getComputedStyle(el);
  const tr = cs.transform && cs.transform !== 'none' ? cs.transform : 'translate(0px, 0px) scale(1)';
  const op = Number(cs.opacity);
  return { transform: tr, opacity: Number.isFinite(op) ? op : 1, clipPath: cs.clipPath && cs.clipPath !== 'none' ? cs.clipPath : null };
}
// 浮层裁剪窗：末帧向外留出阴影余量，交还静止态（无裁剪）时像素一致。
const PANEL_SHADOW_ROOM = 56;
function restClip(el) {
  const r = getComputedStyle(el).borderTopLeftRadius || '0px';
  return `inset(-${PANEL_SHADOW_ROOM}px round ${r})`;
}
// 起始窗：贴着触发控件所在的边角，大小取控件本身（不超过面板）。
function seedClip(el, anchor, { originY = 'top', originX = 'left' } = {}) {
  const w = el.offsetWidth, h = el.offsetHeight;
  const a = anchor?.getBoundingClientRect?.();
  const aw = Math.min(w, Math.max(24, a?.width || w * 0.3));
  const ah = Math.min(h, Math.max(16, (a?.height || 32) * 0.75));
  let left;
  if (originX === 'right') left = w - aw;
  else if (originX === 'left') left = 0;
  else {
    const er = el.getBoundingClientRect();
    const cx = a ? a.left + a.width / 2 - er.left : w / 2;
    left = Math.max(0, Math.min(w - aw, cx - aw / 2));
  }
  const top = originY === 'bottom' ? h - ah : 0;
  const r = anchor ? (parseFloat(getComputedStyle(anchor).borderTopLeftRadius) || 6) : 6;
  return `inset(${top.toFixed(1)}px ${(w - left - aw).toFixed(1)}px ${(h - top - ah).toFixed(1)}px ${left.toFixed(1)}px round ${Math.min(r, ah / 2).toFixed(1)}px)`;
}
function offsetInContainer(child, container) {
  let top = 0;
  let cur = child;
  while (cur && cur !== container) {
    top += cur.offsetTop;
    const parent = cur.offsetParent;
    if (!parent || !container.contains(parent)) {
      const cr = container.getBoundingClientRect();
      const ir = child.getBoundingClientRect();
      return { top: ir.top - cr.top + container.scrollTop, height: child.offsetHeight };
    }
    cur = parent;
  }
  return { top, height: child.offsetHeight };
}
function rectInContainer(el, container) {
  let left = 0;
  let top = 0;
  let cur = el;
  while (cur && cur !== container) {
    left += cur.offsetLeft;
    top += cur.offsetTop;
    const parent = cur.offsetParent;
    if (!parent || !container.contains(parent)) {
      const cr = container.getBoundingClientRect();
      const er = el.getBoundingClientRect();
      return {
        left: er.left - cr.left + container.scrollLeft - container.clientLeft,
        top: er.top - cr.top + container.scrollTop - container.clientTop,
        width: el.offsetWidth,
        height: el.offsetHeight
      };
    }
    if (parent !== container) {
      left += parent.clientLeft || 0;
      top += parent.clientTop || 0;
    }
    cur = parent;
  }
  return { left, top, width: el.offsetWidth, height: el.offsetHeight };
}

const pillState = new WeakMap();
const observedPills = new WeakSet();
const paneAnims = new WeakMap();

function findActiveTarget(container) {
  if (!container) return null;
  if (container.classList.contains('form-selectgroup')) {
    const checked = container.querySelector('.form-selectgroup-input:checked');
    return checked?.closest('.form-selectgroup-item')?.querySelector('.form-selectgroup-label') || null;
  }
  if (container.classList.contains('acct-quick-bar')) {
    return container.querySelector('.acct-quick-btn.is-active');
  }
  if (container.classList.contains('dash-drill-switcher')) {
    return container.querySelector('.dash-seg-btn.active');
  }
  if (container.classList.contains('nav-tabs')) {
    return container.querySelector('.nav-link.active');
  }
  if (container.classList.contains('btn-group') || container.classList.contains('btn-group-sm')) {
    return container.querySelector(':scope > .btn.active');
  }
  if (container.classList.contains('list-group')) {
    return container.querySelector(':scope > .list-group-item-action.active');
  }
  return null;
}

function sameRect(a, b) {
  return Boolean(a && b &&
    Math.abs(a.left - b.left) < 1 &&
    Math.abs(a.top - b.top) < 1 &&
    Math.abs(a.width - b.width) < 1 &&
    Math.abs(a.height - b.height) < 1);
}

// 胶囊关键帧：前缘与后缘各走一条快起慢收曲线，前缘先到、后缘跟进；伸展最长时横向压缩 15%。
// 逐帧采样后以 linear 播放，避免分段关键帧的速度突变；每帧反算椭圆圆角，抵消非等比缩放对圆角的压扁。
function pillFrames(prev, to, radii, finalRadius, dur) {
  const horizontal = Math.abs((to.left + to.width / 2) - (prev.left + prev.width / 2)) >= Math.abs((to.top + to.height / 2) - (prev.top + prev.height / 2));
  // a 为运动轴，b 为压缩轴
  const axis = horizontal
    ? { a0: prev.left, a1: prev.left + prev.width, t0: to.left, t1: to.left + to.width, b0: prev.top, bs: prev.height, u0: to.top, us: to.height }
    : { a0: prev.top, a1: prev.top + prev.height, t0: to.top, t1: to.top + to.height, b0: prev.left, bs: prev.width, u0: to.left, us: to.width };
  const forward = (axis.t0 + axis.t1) >= (axis.a0 + axis.a1);
  const lead = p => easeContinuity(clamp01(p / 0.8));
  const trail = p => easeContinuity(clamp01((p - 0.12) / 0.88));
  const travel = Math.abs((axis.t0 + axis.t1) - (axis.a0 + axis.a1)) / 2;
  const n = Math.max(12, Math.ceil(dur / 16));
  let maxGap = 0;
  for (let i = 0; i <= n; i++) maxGap = Math.max(maxGap, lead(i / n) - trail(i / n));
  const squeeze = travel >= 4 && maxGap > 0 ? 0.15 : 0;
  const frames = [];
  for (let i = 0; i <= n; i++) {
    const p = i / n;
    const fl = lead(p), ft = trail(p);
    const e0 = forward ? ft : fl; // 起始边
    const e1 = forward ? fl : ft; // 终止边
    const s = axis.a0 + (axis.t0 - axis.a0) * e0;
    const e = axis.a1 + (axis.t1 - axis.a1) * e1;
    const mid = easeContinuity(p);
    const k = squeeze ? 1 - squeeze * ((fl - ft) / maxGap) : 1;
    const cross = (axis.bs + (axis.us - axis.bs) * mid) * k;
    const center = (axis.b0 + axis.bs / 2) + ((axis.u0 + axis.us / 2) - (axis.b0 + axis.bs / 2)) * mid;
    const len = Math.max(1, e - s);
    const x = horizontal ? s : center - cross / 2;
    const y = horizontal ? center - cross / 2 : s;
    const w = horizontal ? len : cross;
    const h = horizontal ? cross : len;
    const sx = w / to.width, sy = h / to.height;
    const rs = radii.map(r => Math.min(r, w / 2, h / 2));
    frames.push({
      transform: `translate3d(${(x - to.left).toFixed(2)}px, ${(y - to.top).toFixed(2)}px, 0) scale(${sx.toFixed(4)}, ${sy.toFixed(4)})`,
      borderRadius: `${rs.map(r => (r / sx).toFixed(2) + 'px').join(' ')} / ${rs.map(r => (r / sy).toFixed(2) + 'px').join(' ')}`,
      offset: p
    });
  }
  frames[n].transform = 'translate3d(0px, 0px, 0) scale(1, 1)';
  frames[n].borderRadius = finalRadius;
  return frames;
}

function syncPill(container, target, { animate = true, fromRect = null } = {}) {
  if (!container || !container.isConnected) return;
  let state = pillState.get(container);
  if (!target) {
    if (state?.pill) {
      state.anim?.cancel();
      state.anim = null;
      if (animate && state.rect && typeof state.pill.animate === 'function') {
        const anim = state.pill.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 150, easing: 'ease' });
        state.anim = anim;
        anim.onfinish = () => { if (state.anim === anim) state.anim = null; };
      }
      state.pill.style.opacity = '0';
      state.rect = null;
    }
    return;
  }

  const to = rectInContainer(target, container);
  if (to.width <= 0 || to.height <= 0) return;

  if (!state) {
    const pill = document.createElement('div');
    pill.className = 'coss-seg-pill';
    pill.setAttribute('aria-hidden', 'true');
    container.prepend(pill);
    container.classList.add('has-seg-pill');
    state = { pill, anim: null, rect: null };
    pillState.set(container, state);
  } else if (!state.pill.isConnected) {
    container.prepend(state.pill);
    container.classList.add('has-seg-pill');
  }

  let prev = fromRect || state.rect;
  if (state.anim) {
    if (state.anim.playState === 'running') {
      const pr = state.pill.getBoundingClientRect();
      const cr = container.getBoundingClientRect();
      if (pr.width > 0 && pr.height > 0) {
        prev = {
          left: pr.left - cr.left + container.scrollLeft - container.clientLeft,
          top: pr.top - cr.top + container.scrollTop - container.clientTop,
          width: pr.width,
          height: pr.height
        };
      }
    }
    state.anim.cancel();
    state.anim = null;
  }

  const p = state.pill;
  p.style.left = `${to.left}px`;
  p.style.top = `${to.top}px`;
  p.style.width = `${to.width}px`;
  p.style.height = `${to.height}px`;
  const tcs = getComputedStyle(target);
  p.style.borderRadius = tcs.borderRadius;
  p.style.opacity = '1';

  const changed = prev && !sameRect(prev, to);
  state.rect = to;
  if (!animate || !changed || typeof p.animate !== 'function') return;

  if (prefersReducedMotion()) {
    const anim = p.animate([{ opacity: 0.45 }, { opacity: 1 }], { duration: 150, easing: 'ease' });
    state.anim = anim;
    anim.onfinish = () => { if (state.anim === anim) state.anim = null; };
    return;
  }

  const dur = pillDuration();
  const radii = [tcs.borderTopLeftRadius, tcs.borderTopRightRadius, tcs.borderBottomRightRadius, tcs.borderBottomLeftRadius].map(v => parseFloat(v) || 0);
  const anim = p.animate(pillFrames(prev, to, radii, tcs.borderRadius, dur), { duration: dur, easing: 'linear' });
  state.anim = anim;
  anim.onfinish = () => { if (state.anim === anim) state.anim = null; };
}

const pillRO = typeof ResizeObserver === 'function' ? new ResizeObserver(entries => {
  for (const entry of entries) {
    const container = entry.target;
    if (!container.isConnected) continue;
    const target = findActiveTarget(container);
    if (!target) continue;
    const state = pillState.get(container);
    const to = rectInContainer(target, container);
    if (to.width <= 0 || to.height <= 0) continue;
    if (state?.rect && sameRect(state.rect, to)) continue;
    syncPill(container, target, { animate: false });
  }
}) : null;

function collectPillGroups(root = document) {
  const groups = [];
  root.querySelectorAll('.form-selectgroup, .acct-quick-bar, .dash-drill-switcher, .nav-tabs, .btn-group, .btn-group-sm, .list-group').forEach(el => {
    if (el.classList.contains('list-group') && !el.querySelector(':scope > .list-group-item-action')) return;
    groups.push(el);
  });
  return groups;
}

function initPillGroups(root = document, { animate = false } = {}) {
  for (const container of collectPillGroups(root)) {
    if (pillRO && !observedPills.has(container)) {
      observedPills.add(container);
      pillRO.observe(container);
    }
    const target = findActiveTarget(container);
    if (target) syncPill(container, target, { animate });
  }
}

function pillGroupKey(container, root) {
  if (container.classList.contains('nav-tabs')) {
    const tabs = Array.from(root.querySelectorAll('.nav-tabs'));
    return `nav-tabs:${tabs.indexOf(container)}`;
  }
  if (container.closest('.dash-todo-card') && (container.classList.contains('btn-group') || container.classList.contains('btn-group-sm'))) {
    return 'todo-days';
  }
  if (container.classList.contains('list-group') && container.querySelector(':scope > .list-group-item-action')) {
    return 'list-group-nav';
  }
  return null;
}

function capturePills(root = document, path = location.pathname) {
  const rects = new Map();
  for (const container of collectPillGroups(root)) {
    const key = pillGroupKey(container, root);
    if (!key) continue;
    const target = findActiveTarget(container);
    if (!target) continue;
    const r = rectInContainer(target, container);
    if (r.width > 0 && r.height > 0) rects.set(key, r);
  }
  return { path, rects };
}

function handoffPills(snapshot, root = document, path = location.pathname) {
  if (!snapshot || snapshot.path !== path || !snapshot.rects.size) return;
  for (const container of collectPillGroups(root)) {
    const key = pillGroupKey(container, root);
    if (!key || !snapshot.rects.has(key)) continue;
    const target = findActiveTarget(container);
    if (!target) continue;
    syncPill(container, target, { animate: true, fromRect: snapshot.rects.get(key) });
  }
}

window.AirOpsMotion = {
  EASE: EASE_CONTINUITY,
  get lastInput() { return cossState.lastInput; },
  prefersReducedMotion,
  isDesktopFine,
  panelDuration,
  pillDuration,
  expandDuration,
  captureFrame,
  offsetInContainer,
  rectInContainer,
  syncPill,
  initPillGroups,
  capturePills,
  handoffPills
};

function targetOf(trigger) {
  const sel = trigger.getAttribute('data-bs-target') || trigger.getAttribute('href');
  if (!sel || sel === '#') return null;
  try { return document.querySelector(sel); } catch { return null; }
}

function placeFloating(floating, anchor, { alignEnd = false, gap = 6 } = {}) {
  const rect = anchor.getBoundingClientRect();
  floating.style.position = 'fixed';
  floating.style.zIndex = '1060';
  floating.style.margin = '0';
  floating.style.visibility = 'hidden';
  floating.style.top = '0px';
  floating.style.left = '0px';
  floating.style.right = 'auto';
  floating.style.bottom = 'auto';
  const fw = floating.offsetWidth;
  const fh = floating.offsetHeight;
  const vw = window.visualViewport?.width || window.innerWidth;
  const vh = window.visualViewport?.height || window.innerHeight;

  let top = rect.bottom + gap;
  let originY = 'top';
  if (top + fh > vh - 8 && rect.top - gap - fh >= 8) {
    top = rect.top - gap - fh;
    originY = 'bottom';
  }
  if (top < 8) top = 8;
  let left = alignEnd ? rect.right - fw : rect.left;
  if (left + fw > vw - 8) left = vw - fw - 8;
  if (left < 8) left = 8;
  const originX = alignEnd ? 'right' : 'left';

  floating.style.top = `${Math.round(top)}px`;
  floating.style.left = `${Math.round(left)}px`;
  floating.style.transformOrigin = `${originY} ${originX}`;
  floating.style.visibility = '';
  return { originY, originX };
}

function originFromMenu(menu) {
  const originY = menu.closest('.dropup') ? 'bottom' : 'top';
  const originX = menu.classList.contains('dropdown-menu-end') ? 'right' : 'left';
  return { originY, originX };
}

// 面板自控件边角展开：裁剪窗从控件大小长到整块面板，面板本身不缩放，文字不变形。
// 透明度单独走一条短动画，避免和位移共用分段关键帧造成速度突变。
function animatePanelIn(el, { originY = 'top', originX = 'left', fromFrame = null, anchor = null } = {}) {
  if (typeof el.animate !== 'function') return null;
  const dur = panelDuration();
  if (prefersReducedMotion()) {
    const startOp = fromFrame ? fromFrame.opacity : 0;
    return el.animate([{ opacity: startOp }, { opacity: 1 }], { duration: 150, easing: 'ease', fill: 'none' });
  }
  const ty = originY === 'bottom' ? 4 : -4;
  const start = {
    clipPath: fromFrame?.clipPath || seedClip(el, anchor, { originY, originX }),
    transform: fromFrame ? fromFrame.transform : `translate3d(0px, ${ty}px, 0)`
  };
  const startOp = fromFrame ? fromFrame.opacity : 0;
  if (startOp < 1) {
    el.animate([{ opacity: startOp }, { opacity: 1 }], { duration: Math.round(dur * 0.22), easing: 'ease-out', fill: 'none' });
  }
  return el.animate(
    [start, { clipPath: restClip(el), transform: 'translate3d(0px, 0px, 0)' }],
    { duration: dur, easing: EASE_CONTINUITY, fill: 'none' }
  );
}

// 收起：原路缩回控件边角，末段淡出。
function animatePanelOut(el, { originY = 'top', originX = 'left', fromFrame = null, anchor = null } = {}) {
  if (typeof el.animate !== 'function') return null;
  const dur = Math.round(panelDuration() * 0.78);
  if (prefersReducedMotion()) {
    const startOp = fromFrame ? fromFrame.opacity : 1;
    return el.animate([{ opacity: startOp }, { opacity: 0 }], { duration: 150, easing: 'ease', fill: 'forwards' });
  }
  const ty = originY === 'bottom' ? 4 : -4;
  const from = {
    clipPath: fromFrame?.clipPath || restClip(el),
    transform: fromFrame ? fromFrame.transform : 'translate3d(0px, 0px, 0)'
  };
  const startOp = fromFrame ? fromFrame.opacity : 1;
  el.animate(
    [{ opacity: startOp }, { opacity: 0 }],
    { duration: Math.round(dur * 0.35), delay: Math.round(dur * 0.65), easing: 'ease-in', fill: 'both' }
  );
  return el.animate(
    [from, { clipPath: seedClip(el, anchor, { originY, originX }), transform: `translate3d(0px, ${ty}px, 0)` }],
    { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' }
  );
}

export class Dropdown {
  constructor(trigger) {
    this.trigger = trigger;
    this.menu = trigger.closest('.dropdown, .dropup, .btn-group, .nav-item')?.querySelector(':scope > .dropdown-menu')
      || trigger.nextElementSibling;
    this._gen = 0;
    this._anim = null;
    this._itemAnims = [];
    this._hlAbort = null;
    this._hlEl = null;
    this._origin = { originY: 'top', originX: 'left' };
    store(trigger, Dropdown, () => this);
  }
  static getInstance(el) { return store(el, Dropdown); }
  static getOrCreateInstance(el) { return store(el, Dropdown, () => new Dropdown(el)); }
  isOpen() { return Boolean(this.menu?.classList.contains('show')); }
  _visibleItems() {
    if (!this.menu) return [];
    return Array.from(this.menu.querySelectorAll('.dropdown-item')).filter(el => !el.disabled && el.offsetParent !== null);
  }
  _cancelAnims() {
    this._anim?.cancel();
    this._anim = null;
    this.menu?.getAnimations?.().forEach(a => a.cancel());
    this._itemAnims.forEach(a => a.cancel());
    this._itemAnims = [];
  }
  _clearHighlight() {
    this._hlAbort?.abort();
    this._hlAbort = null;
    this.menu?.classList.remove('has-highlight', 'has-highlight-active');
    this._hlEl?.remove();
    this._hlEl = null;
  }
  _clearInlineStyles() {
    if (!this.menu) return;
    this.menu.style.position = '';
    this.menu.style.top = '';
    this.menu.style.left = '';
    this.menu.style.right = '';
    this.menu.style.bottom = '';
    this.menu.style.zIndex = '';
    this.menu.style.margin = '';
    this.menu.style.transformOrigin = '';
  }
  _setupHighlight(items) {
    this._clearHighlight();
    if (!this.menu || items.length < 2) return;
    const hl = document.createElement('div');
    hl.className = 'coss-menu-highlight';
    hl.setAttribute('aria-hidden', 'true');
    this.menu.prepend(hl);
    this._hlEl = hl;
    this.menu.classList.add('has-highlight');
    const activeItem = items.find(i => i.classList.contains('active')) || null;
    if (activeItem) this.menu.classList.add('has-highlight-active');

    const moveTo = item => {
      if (!item || !this.menu.contains(item)) {
        hl.style.opacity = '0';
        return;
      }
      const { top, height } = offsetInContainer(item, this.menu);
      if (!height) { hl.style.opacity = '0'; return; }
      // 隐藏态首次出现：先无过渡落到条目上再淡入，避免从顶部斜滑过来
      const hidden = hl.style.opacity !== '1';
      if (hidden) hl.style.transition = 'opacity 120ms ease';
      hl.style.height = `${height}px`;
      hl.style.transform = `translate3d(0, ${top}px, 0)`;
      if (hidden) { void hl.offsetHeight; hl.style.transition = ''; }
      hl.style.opacity = '1';
    };

    if (activeItem) {
      hl.style.transition = 'none';
      moveTo(activeItem);
      void hl.offsetHeight;
      hl.style.transition = '';
    }

    const ctrl = new AbortController();
    this._hlAbort = ctrl;
    const sig = ctrl.signal;
    this.menu.addEventListener('pointerover', e => {
      const item = e.target.closest('.dropdown-item');
      if (item && items.includes(item)) moveTo(item);
    }, { signal: sig });
    this.menu.addEventListener('pointerdown', e => {
      const item = e.target.closest('.dropdown-item');
      if (item && items.includes(item)) moveTo(item);
    }, { signal: sig });
    this.menu.addEventListener('focusin', e => {
      const item = e.target.closest('.dropdown-item');
      if (item && items.includes(item)) moveTo(item);
    }, { signal: sig });
    this.menu.addEventListener('pointerleave', () => {
      const focused = document.activeElement?.closest?.('.dropdown-item');
      if (focused && this.menu.contains(focused)) moveTo(focused);
      else if (activeItem) moveTo(activeItem);
      else hl.style.opacity = '0';
    }, { signal: sig });
    this.menu.addEventListener('keydown', e => {
      if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return;
      const curItems = this._visibleItems();
      if (!curItems.length) return;
      e.preventDefault();
      const idx = curItems.indexOf(document.activeElement);
      let next = 0;
      if (e.key === 'ArrowDown') next = idx < 0 ? 0 : (idx + 1) % curItems.length;
      else if (e.key === 'ArrowUp') next = idx <= 0 ? curItems.length - 1 : idx - 1;
      else if (e.key === 'End') next = curItems.length - 1;
      curItems[next]?.focus({ preventScroll: true });
    }, { signal: sig });
  }
  show() {
    if (!this.menu || this.isOpen()) return;
    document.querySelectorAll('.dropdown-menu.show').forEach(m => {
      if (m === this.menu) return;
      const t = m.parentElement?.querySelector('[data-bs-toggle="dropdown"]');
      if (t) Dropdown.getInstance(t)?.hide();
      else m.classList.remove('show');
    });

    const gen = ++this._gen;
    const wasClosing = this.menu.classList.contains('is-closing');
    const fromFrame = wasClosing ? captureFrame(this.menu) : null;
    this._cancelAnims();
    this.menu.classList.remove('is-closing');
    this.menu.style.zIndex = '';
    this.menu.classList.add('show');
    this.trigger.setAttribute('aria-expanded', 'true');

    const inMobileNav = window.innerWidth < 768 && Boolean(this.trigger.closest('.navbar-collapse'));
    const fixed = !inMobileNav && (this.trigger.hasAttribute('data-bs-popper-config') || Boolean(this.trigger.closest('.table-responsive, .card, .list-group')));
    let origin = originFromMenu(this.menu);
    if (fixed) {
      const place = () => placeFloating(this.menu, this.trigger, { alignEnd: this.menu.classList.contains('dropdown-menu-end') });
      origin = place();
      // 固定定位不随页面滚动：打开期间跟随触发按钮，按钮滚出视口则收起
      this.follow?.abort();
      this.follow = new AbortController();
      const follow = event => {
        if (event.target === this.menu) return;
        const rect = this.trigger.getBoundingClientRect();
        if (!this.isOpen() || !this.trigger.isConnected || rect.bottom < 0 || rect.top > window.innerHeight) this.hide();
        else place();
      };
      const options = { capture: true, passive: true, signal: this.follow.signal };
      window.addEventListener('scroll', follow, options);
      window.addEventListener('resize', follow, options);
    } else {
      this.menu.style.transformOrigin = inMobileNav ? 'top center' : `${origin.originY} ${origin.originX}`;
      if (inMobileNav) origin = { originY: 'top', originX: 'center' };
    }
    this._origin = origin;

    const items = this._visibleItems();
    this._setupHighlight(items);

    const dur = panelDuration();
    const anim = animatePanelIn(this.menu, { ...origin, fromFrame, anchor: this.trigger });
    this._anim = anim;
    if (anim) {
      anim.onfinish = () => {
        if (this._gen !== gen) return;
        this._anim = null;
      };
    }

    if (!wasClosing && !prefersReducedMotion() && typeof this.menu.animate === 'function') {
      const baseDelay = Math.round(dur * 0.45);
      items.slice(0, 10).forEach((item, i) => {
        const a = item.animate(
          [
            { opacity: 0, transform: 'translateY(-3px)' },
            { opacity: 1, transform: 'translateY(0px)' }
          ],
          { duration: 160, delay: baseDelay + i * 25, easing: 'ease-out', fill: 'backwards' }
        );
        this._itemAnims.push(a);
      });
    }

    if (cossState.lastInput === 'keyboard' && items.length) {
      const target = items.find(i => i.classList.contains('active')) || items[0];
      target.focus({ preventScroll: true });
    }
  }
  hide({ immediate = false, restoreFocus = false } = {}) {
    if (!this.menu) return;
    const wasOpen = this.isOpen();
    const wasClosing = this.menu.classList.contains('is-closing');
    this.follow?.abort();
    this.follow = null;
    this.menu.classList.remove('show');
    this.trigger.setAttribute('aria-expanded', 'false');

    const focusInside = this.menu.contains(document.activeElement);
    if (restoreFocus || focusInside) {
      if (this.trigger.isConnected) this.trigger.focus({ preventScroll: true });
    }

    if (!wasOpen && !wasClosing) {
      this._cancelAnims();
      this._clearHighlight();
      this._clearInlineStyles();
      return;
    }

    const gen = ++this._gen;
    if (immediate || !this.menu.isConnected || typeof this.menu.animate !== 'function') {
      this._cancelAnims();
      this._clearHighlight();
      this.menu.classList.remove('is-closing');
      this._clearInlineStyles();
      return;
    }

    const fromFrame = captureFrame(this.menu);
    this._cancelAnims();
    this._clearHighlight();
    this.menu.classList.add('is-closing');
    const anim = animatePanelOut(this.menu, { ...this._origin, fromFrame, anchor: this.trigger });
    this._anim = anim;
    const finish = () => {
      if (this._gen !== gen) return;
      this.menu.classList.remove('is-closing');
      this._clearInlineStyles();
      this.menu.getAnimations().forEach(a => a.cancel());
      this._anim = null;
    };
    if (anim) anim.onfinish = finish;
    else finish();
  }
  toggle() { this.isOpen() ? this.hide() : this.show(); }
  dispose() { this.hide({ immediate: true }); unstore(this.trigger, Dropdown); }
}

function syncBackdrop({ immediate = false } = {}) {
  const gen = ++cossState.backdropGen;
  if (cossState.openModals.length > 0) {
    if (!cossState.backdrop) {
      const el = document.createElement('div');
      el.className = 'modal-backdrop fade show';
      document.body.appendChild(el);
      cossState.backdrop = el;
      if (typeof el.animate === 'function') {
        const dur = prefersReducedMotion() ? 150 : Math.min(240, expandDuration());
        const anim = el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: dur, easing: 'ease' });
        cossState.backdropAnim = anim;
        anim.onfinish = () => { if (cossState.backdropGen === gen) cossState.backdropAnim = null; };
      }
    } else if (cossState.backdrop.classList.contains('is-closing')) {
      const el = cossState.backdrop;
      const op = Number(getComputedStyle(el).opacity);
      cossState.backdropAnim?.cancel();
      cossState.backdropAnim = null;
      el.classList.remove('is-closing');
      if (typeof el.animate === 'function') {
        const anim = el.animate(
          [{ opacity: Number.isFinite(op) ? op : 0 }, { opacity: 1 }],
          { duration: 150, easing: 'ease' }
        );
        cossState.backdropAnim = anim;
        anim.onfinish = () => { if (cossState.backdropGen === gen) cossState.backdropAnim = null; };
      }
    }
    document.documentElement.style.overflow = 'hidden';
    document.body.style.overflow = 'hidden';
  } else {
    const el = cossState.backdrop;
    if (!el) {
      document.documentElement.style.overflow = '';
      document.body.style.overflow = '';
      return;
    }
    if (immediate || typeof el.animate !== 'function') {
      cossState.backdropAnim?.cancel();
      cossState.backdropAnim = null;
      el.remove();
      cossState.backdrop = null;
      document.documentElement.style.overflow = '';
      document.body.style.overflow = '';
      return;
    }
    const op = Number(getComputedStyle(el).opacity);
    cossState.backdropAnim?.cancel();
    el.classList.add('is-closing');
    const dur = prefersReducedMotion() ? 150 : Math.round(expandDuration() * 0.72);
    const anim = el.animate(
      [{ opacity: Number.isFinite(op) ? op : 1 }, { opacity: 0 }],
      { duration: dur, easing: 'ease', fill: 'forwards' }
    );
    cossState.backdropAnim = anim;
    anim.onfinish = () => {
      if (cossState.backdropGen !== gen || cossState.openModals.length > 0) return;
      cossState.backdropAnim = null;
      cossState.backdrop?.remove();
      cossState.backdrop = null;
      document.documentElement.style.overflow = '';
      document.body.style.overflow = '';
    };
  }
}

function clamp(v, min, max) { return Math.max(min, Math.min(max, v)); }
function rectVisible(el) {
  if (!el || !el.getBoundingClientRect) return null;
  const r = el.getBoundingClientRect();
  return r.width > 4 && r.height > 4 ? r : null;
}
function resolveModalAnchor(relatedTarget) {
  if (!(relatedTarget instanceof HTMLElement)) return { openRect: null, closeAnchor: null };
  const menu = relatedTarget.closest('.dropdown-menu');
  const ddTrigger = menu?.parentElement?.querySelector('[data-bs-toggle="dropdown"]') || null;
  const closeAnchor = ddTrigger || relatedTarget;
  const openRect = rectVisible(relatedTarget) || rectVisible(closeAnchor);
  return { openRect, closeAnchor };
}
function focusModalEntry(modalEl) {
  const firstField = modalEl.querySelector('.modal-body input:not([type="hidden"]):not(:disabled), .modal-body select:not(:disabled), .modal-body textarea:not(:disabled)');
  if (firstField && firstField.offsetParent !== null) {
    firstField.focus({ preventScroll: true });
    return;
  }
  const title = modalEl.querySelector('.modal-title');
  if (title) {
    if (!title.hasAttribute('tabindex')) title.setAttribute('tabindex', '-1');
    title.focus({ preventScroll: true });
    return;
  }
  const firstBtn = modalEl.querySelector('.modal-footer button:not(:disabled), .modal-body button:not(:disabled), [data-bs-dismiss="modal"]');
  if (firstBtn) {
    firstBtn.focus({ preventScroll: true });
    return;
  }
  modalEl.focus({ preventScroll: true });
}

// 弹窗外框从触发元素长出：外框平移到位，裁剪窗从触发元素尺寸与圆角长到整块面板。
// 面板始终不透明、不缩放，文字不变形；标题、正文与按钮在展开过半后淡入。
const MODAL_SHADOW_ROOM = 72;
function modalParts(content) {
  return Array.from(content.querySelectorAll(':scope > .modal-header, :scope > .modal-body, :scope > .modal-footer, :scope > form > .modal-header, :scope > form > .modal-body, :scope > form > .modal-footer'));
}
function modalRest(content) {
  return `inset(-${MODAL_SHADOW_ROOM}px round ${getComputedStyle(content).borderTopLeftRadius})`;
}
// 把 rect 对应的窗口换算为 content 局部的 transform + clip-path（content 静止矩形为 box）
function modalWindow(content, box, rect, anchorEl) {
  const w = Math.min(rect.width, box.width), h = Math.min(rect.height, box.height);
  const dx = (rect.left + rect.width / 2) - (box.left + box.width / 2);
  const dy = (rect.top + rect.height / 2) - (box.top + box.height / 2);
  const ix = (box.width - w) / 2, iy = (box.height - h) / 2;
  const r = Math.min(anchorEl ? (parseFloat(getComputedStyle(anchorEl).borderTopLeftRadius) || 6) : 6, w / 2, h / 2);
  return {
    transform: `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0)`,
    clipPath: `inset(${iy.toFixed(1)}px ${ix.toFixed(1)}px round ${r.toFixed(1)}px)`
  };
}
function modalFallbackWindow(content) {
  const w = content.offsetWidth, h = content.offsetHeight;
  return {
    transform: 'translate3d(0px, 16px, 0)',
    clipPath: `inset(${(h * 0.04).toFixed(1)}px ${(w * 0.04).toFixed(1)}px round ${getComputedStyle(content).borderTopLeftRadius})`
  };
}
function animateModalIn(content, { src, anchorEl, liveFrame, liveParts, track }) {
  const dur = expandDuration();
  if (prefersReducedMotion()) {
    return content.animate([{ opacity: liveFrame ? liveFrame.opacity : 0 }, { opacity: 1 }], { duration: 150, easing: 'ease' });
  }
  const box = content.getBoundingClientRect();
  const rest = { transform: 'translate3d(0px, 0px, 0)', clipPath: modalRest(content) };
  let start;
  if (liveFrame) start = { transform: liveFrame.transform, clipPath: liveFrame.clipPath || rest.clipPath };
  else if (src && box.width > 0 && box.height > 0) start = modalWindow(content, box, src, anchorEl);
  else start = modalFallbackWindow(content);
  const startOp = liveFrame ? liveFrame.opacity : 0;
  if (startOp < 1) {
    track(content.animate([{ opacity: startOp }, { opacity: 1 }], { duration: Math.round(dur * (src || liveFrame ? 0.16 : 0.3)), easing: 'ease-out' }));
  }
  modalParts(content).forEach((part, i) => {
    const from = liveParts ? (Number.isFinite(liveParts[i]) ? liveParts[i] : 1) : 0;
    if (from >= 1) return;
    const delay = liveParts ? 0 : Math.round(dur * 0.5);
    track(part.animate([{ opacity: from }, { opacity: 1 }], { duration: Math.round(dur * 0.36), delay, easing: 'ease-out', fill: 'backwards' }));
  });
  return content.animate([start, rest], { duration: dur, easing: EASE_CONTINUITY });
}
function animateModalOut(content, { dst, anchorEl, fromFrame, partOps, track }) {
  const dur = Math.round(expandDuration() * 0.78);
  const from = { transform: fromFrame.transform, clipPath: fromFrame.clipPath || modalRest(content) };
  const box = content.getBoundingClientRect();
  const to = dst && box.width > 0 && box.height > 0 ? modalWindow(content, box, dst, anchorEl) : modalFallbackWindow(content);
  modalParts(content).forEach((part, i) => {
    const op = Number.isFinite(partOps[i]) ? partOps[i] : 1;
    track(part.animate([{ opacity: op }, { opacity: 0 }], { duration: Math.round(dur * 0.3), easing: 'ease-out', fill: 'forwards' }));
  });
  track(content.animate(
    [{ opacity: fromFrame.opacity }, { opacity: 0 }],
    { duration: Math.round(dur * 0.3), delay: Math.round(dur * 0.7), easing: 'ease-in', fill: 'both' }
  ));
  return content.animate([from, to], { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' });
}

export class Modal {
  constructor(el) {
    this.el = el;
    this._gen = 0;
    this._anim = null;
    this._childAnims = [];
    this._dragAbort = null;
    this._closeAnchor = null;
    store(el, Modal, () => this);
  }
  static getInstance(el) { return store(el, Modal); }
  static getOrCreateInstance(el) { return store(el, Modal, () => new Modal(el)); }
  _cancelAnims() {
    this._anim?.cancel();
    this._anim = null;
    this.el.querySelector('.modal-content')?.getAnimations?.().forEach(a => a.cancel());
    this._childAnims.forEach(a => a.cancel());
    this._childAnims = [];
  }
  _bindDrag() {
    this._dragAbort?.abort();
    const content = this.el.querySelector('.modal-content');
    if (!content) return;
    const ctrl = new AbortController();
    this._dragAbort = ctrl;
    content.addEventListener('pointerdown', e => {
      if (e.button !== 0 && e.pointerType !== 'touch') return;
      if (e.pointerType !== 'touch' && window.innerWidth >= 768) return;
      if (prefersReducedMotion()) return;
      if (e.target.closest('button, a, input, select, textarea, label, [role="button"], .btn-close')) return;

      const body = content.querySelector('.modal-body');
      const inBody = body && body.contains(e.target);
      const startX = e.clientX;
      const startY = e.clientY;
      let dragging = false;
      let dy = 0;
      let scale = 1;
      let s1 = { y: startY, t: performance.now() };
      let s2 = s1;

      const move = ev => {
        const curDy = ev.clientY - startY;
        const curDx = ev.clientX - startX;
        if (!dragging) {
          if (curDy <= 6 || curDy <= Math.abs(curDx)) return;
          if (inBody && body.scrollTop > 0) return;
          dragging = true;
          this._cancelAnims();
          content.classList.add('is-dragging');
          content.style.transformOrigin = 'center center';
          const backdrop = cossState.backdrop;
          if (backdrop) backdrop.style.transition = 'none';
        }
        dy = Math.max(0, curDy);
        const p = Math.min(1, dy / 320);
        scale = 1 - p * 0.18;
        content.style.transform = `translate3d(0px, ${dy.toFixed(1)}px, 0) scale(${scale.toFixed(4)})`;
        if (cossState.backdrop) cossState.backdrop.style.opacity = String(Math.max(0.15, 1 - p * 0.7));
        const now = performance.now();
        if (now - s2.t >= 12) { s1 = s2; s2 = { y: ev.clientY, t: now }; }
      };

      const finishDrag = () => {
        window.removeEventListener('pointermove', move);
        window.removeEventListener('pointerup', finishDrag);
        window.removeEventListener('pointercancel', finishDrag);
        if (!dragging) return;
        content.classList.remove('is-dragging');
        const backdrop = cossState.backdrop;
        if (backdrop) backdrop.style.transition = '';
        const vy = (s2.y - s1.y) / Math.max(1, s2.t - s1.t);
        if (dy > 110 || (dy > 40 && vy > 0.45)) {
          this.hide({ fromDrag: { dy, scale, vy } });
          return;
        }
        const curTr = content.style.transform;
        content.style.transform = '';
        if (typeof content.animate === 'function') {
          this._anim = content.animate(
            [{ transform: curTr }, { transform: 'translate3d(0px, 0px, 0) scale(1)' }],
            { duration: 280, easing: EASE_CONTINUITY }
          );
        }
        if (backdrop) {
          const curOp = Number(backdrop.style.opacity);
          backdrop.style.opacity = '';
          if (typeof backdrop.animate === 'function') {
            backdrop.animate([{ opacity: Number.isFinite(curOp) ? curOp : 1 }, { opacity: 1 }], { duration: 240, easing: 'ease' });
          }
        }
      };

      window.addEventListener('pointermove', move, { signal: ctrl.signal, passive: true });
      window.addEventListener('pointerup', finishDrag, { signal: ctrl.signal });
      window.addEventListener('pointercancel', finishDrag, { signal: ctrl.signal });
    }, { signal: ctrl.signal });
  }
  show(relatedTarget, { fromRect = null } = {}) {
    if (this.el.classList.contains('show')) return;
    const content = this.el.querySelector('.modal-content');
    const wasClosing = this.el.classList.contains('is-closing');
    // 收起途中重开：从当前帧接管外框与各区块透明度
    const liveFrame = wasClosing && content ? captureFrame(content) : null;
    const liveParts = liveFrame ? modalParts(content).map(part => Number(getComputedStyle(part).opacity)) : null;
    const showEvent = new CustomEvent('show.bs.modal', { bubbles: true, cancelable: true });
    showEvent.relatedTarget = relatedTarget;
    if (!this.el.dispatchEvent(showEvent)) return;

    const gen = ++this._gen;
    this._cancelAnims();
    this.el.classList.remove('is-closing');
    if (content) content.style.transform = '';

    const anchor = resolveModalAnchor(relatedTarget);
    const fallbackFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    this._closeAnchor = anchor.closeAnchor || fallbackFocus;
    this._prevFocus = (anchor.closeAnchor?.isConnected && rectVisible(anchor.closeAnchor)) ? anchor.closeAnchor : fallbackFocus;

    cossState.openModals = cossState.openModals.filter(m => m !== this);
    cossState.openModals.push(this);
    this.el.style.display = 'block';
    this.el.removeAttribute('aria-hidden');
    this.el.setAttribute('aria-modal', 'true');
    if (!this.el.hasAttribute('role')) this.el.setAttribute('role', 'dialog');
    this.el.classList.add('show');
    syncBackdrop();

    if (content && typeof content.animate === 'function') {
      const anim = animateModalIn(content, { src: fromRect || anchor.openRect, anchorEl: rectVisible(relatedTarget) ? relatedTarget : anchor.closeAnchor, liveFrame, liveParts, track: a => this._childAnims.push(a) });
      this._anim = anim;
      if (anim) anim.onfinish = () => { if (this._gen === gen) this._anim = null; };
    }

    focusModalEntry(this.el);
    this._bindDrag();
    const shownEvent = new CustomEvent('shown.bs.modal', { bubbles: true });
    shownEvent.relatedTarget = relatedTarget;
    this.el.dispatchEvent(shownEvent);
  }
  hide({ immediate = false, keepBackdrop = false, fromDrag = null } = {}) {
    const wasOpen = this.el.classList.contains('show');
    const wasClosing = this.el.classList.contains('is-closing');
    if (!wasOpen && !wasClosing && this.el.style.display !== 'block') return;
    this._dragAbort?.abort();
    this._dragAbort = null;
    this.el.classList.remove('show');
    cossState.openModals = cossState.openModals.filter(m => m !== this);

    const gen = ++this._gen;
    const content = this.el.querySelector('.modal-content');
    const finalize = () => {
      if (this._gen !== gen) return;
      this.el.classList.remove('is-closing');
      this.el.style.display = 'none';
      this.el.setAttribute('aria-hidden', 'true');
      this.el.removeAttribute('aria-modal');
      if (content) {
        content.classList.remove('is-dragging');
        content.style.transform = '';
        content.style.transformOrigin = '';
      }
      this._cancelAnims();
      this.el.dispatchEvent(new CustomEvent('hidden.bs.modal', { bubbles: true }));
      if (!keepBackdrop && this._prevFocus?.isConnected) this._prevFocus.focus({ preventScroll: true });
      this._prevFocus = null;
      this._closeAnchor = null;
    };

    if (immediate || !this.el.isConnected || !content || typeof content.animate !== 'function') {
      if (!keepBackdrop) syncBackdrop({ immediate: true });
      finalize();
      return;
    }

    const fromFrame = fromDrag
      ? { transform: `translate3d(0px, ${fromDrag.dy.toFixed(1)}px, 0) scale(${fromDrag.scale.toFixed(4)})`, opacity: 1, clipPath: null }
      : captureFrame(content);
    const partOps = modalParts(content).map(part => Number(getComputedStyle(part).opacity));
    content.style.transform = '';
    this._cancelAnims();
    this.el.classList.add('is-closing');
    if (!keepBackdrop) syncBackdrop();

    let anim;
    if (prefersReducedMotion()) {
      anim = content.animate(
        [{ opacity: fromFrame.opacity }, { opacity: 0 }],
        { duration: 150, easing: 'ease', fill: 'forwards' }
      );
    } else if (fromDrag) {
      const vh = window.visualViewport?.height || window.innerHeight;
      const endY = Math.max(fromDrag.dy + 160, vh * 0.45);
      const dur = clamp(Math.round(280 / Math.max(0.7, fromDrag.vy * 1.4)), 160, 320);
      content.style.transformOrigin = 'center center';
      anim = content.animate(
        [
          { transform: fromFrame.transform, opacity: 1 },
          { transform: `translate3d(0px, ${endY.toFixed(1)}px, 0) scale(0.82)`, opacity: 0 }
        ],
        { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' }
      );
    } else {
      anim = animateModalOut(content, { dst: rectVisible(this._closeAnchor), anchorEl: this._closeAnchor, fromFrame, partOps, track: a => this._childAnims.push(a) });
    }
    this._anim = anim;
    anim.onfinish = finalize;
  }
  dispose() { this.hide({ immediate: true }); unstore(this.el, Modal); }
}

export class Tab {
  constructor(trigger) {
    this.trigger = trigger;
    store(trigger, Tab, () => this);
  }
  static getInstance(el) { return store(el, Tab); }
  static getOrCreateInstance(el) { return store(el, Tab, () => new Tab(el)); }
  show() {
    const list = this.trigger.closest('[role="tablist"], .nav');
    const btns = list ? Array.from(list.querySelectorAll('[data-bs-toggle="tab"]')) : [];
    const oldBtn = btns.find(b => b.classList.contains('active')) || null;
    const oldIdx = oldBtn ? btns.indexOf(oldBtn) : -1;
    const newIdx = btns.indexOf(this.trigger);
    const dir = (oldIdx >= 0 && newIdx >= 0 && oldIdx !== newIdx) ? (newIdx > oldIdx ? 1 : -1) : 0;

    list?.querySelectorAll('[data-bs-toggle="tab"]').forEach(btn => {
      btn.classList.remove('active');
      btn.setAttribute('aria-selected', 'false');
      const pane = targetOf(btn);
      if (pane) pane.classList.remove('active', 'show');
    });
    this.trigger.classList.add('active');
    this.trigger.setAttribute('aria-selected', 'true');
    if (list?.classList.contains('nav-tabs')) syncPill(list, this.trigger, { animate: true });
    const pane = targetOf(this.trigger);
    if (pane) {
      pane.classList.add('active', 'show');
      if (dir !== 0 && typeof pane.animate === 'function') {
        paneAnims.get(pane)?.cancel();
        let anim;
        if (prefersReducedMotion()) {
          anim = pane.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150, easing: 'ease' });
        } else {
          anim = pane.animate(
            [
              { opacity: 0, transform: `translateX(${dir * 16}px)` },
              { opacity: 1, transform: 'translateX(0px)' }
            ],
            { duration: Math.round(pillDuration() * 0.85), easing: EASE_CONTINUITY }
          );
        }
        paneAnims.set(pane, anim);
      }
    }
    this.trigger.dispatchEvent(new CustomEvent('shown.bs.tab', { bubbles: true }));
  }
  dispose() { unstore(this.trigger, Tab); }
}

export class Collapse {
  constructor(el) {
    this.el = el;
    this._gen = 0;
    this._anim = null;
    store(el, Collapse, () => this);
  }
  static getInstance(el) { return store(el, Collapse); }
  static getOrCreateInstance(el) { return store(el, Collapse, () => new Collapse(el)); }
  _syncTriggers(open) {
    if (!this.el.id) return;
    document.querySelectorAll(`[data-bs-toggle="collapse"][data-bs-target="#${CSS.escape(this.el.id)}"], [data-bs-toggle="collapse"][href="#${CSS.escape(this.el.id)}"]`)
      .forEach(t => t.setAttribute('aria-expanded', open ? 'true' : 'false'));
  }
  _isNavbar() { return this.el.matches('.navbar-collapse'); }
  show() {
    if (!this._isNavbar()) { this.el.classList.add('show'); this._syncTriggers(true); return; }
    if (this.el.classList.contains('show')) return;
    const gen = ++this._gen;
    const wasClosing = this.el.classList.contains('is-closing');
    const fromFrame = wasClosing ? captureFrame(this.el) : null;
    this._anim?.cancel();
    this._anim = null;
    this.el.classList.remove('is-closing');
    this.el.classList.add('show');
    this._syncTriggers(true);
    if (typeof this.el.animate !== 'function') return;
    this.el.style.transformOrigin = 'top center';
    const dur = panelDuration();
    let anim;
    if (prefersReducedMotion()) {
      anim = this.el.animate(
        [{ opacity: fromFrame ? fromFrame.opacity : 0 }, { opacity: 1 }],
        { duration: 150, easing: 'ease', fill: 'none' }
      );
    } else {
      const start = fromFrame || { transform: 'translateY(-8px) scaleY(0.95)', opacity: 0 };
      anim = this.el.animate(
        [
          { transform: start.transform, opacity: start.opacity, offset: 0 },
          { transform: 'translateY(0px) scaleY(1)', opacity: Math.max(start.opacity, 1), offset: 0.35 },
          { transform: 'translateY(0px) scaleY(1)', opacity: 1, offset: 1 }
        ],
        { duration: dur, easing: EASE_CONTINUITY, fill: 'none' }
      );
    }
    this._anim = anim;
    anim.onfinish = () => {
      if (this._gen !== gen) return;
      this._anim = null;
      this.el.style.transformOrigin = '';
    };
  }
  hide({ immediate = false } = {}) {
    if (!this._isNavbar()) { this.el.classList.remove('show'); this._syncTriggers(false); return; }
    const wasOpen = this.el.classList.contains('show');
    const wasClosing = this.el.classList.contains('is-closing');
    this.el.classList.remove('show');
    this._syncTriggers(false);
    if (!wasOpen && !wasClosing) {
      this._anim?.cancel();
      this._anim = null;
      return;
    }
    const gen = ++this._gen;
    if (immediate || !this.el.isConnected || typeof this.el.animate !== 'function') {
      this._anim?.cancel();
      this._anim = null;
      this.el.classList.remove('is-closing');
      this.el.style.transformOrigin = '';
      return;
    }
    const fromFrame = captureFrame(this.el);
    this._anim?.cancel();
    this._anim = null;
    this.el.classList.add('is-closing');
    this.el.style.transformOrigin = 'top center';
    const dur = Math.round(panelDuration() * 0.78);
    let anim;
    if (prefersReducedMotion()) {
      anim = this.el.animate(
        [{ opacity: fromFrame.opacity }, { opacity: 0 }],
        { duration: 150, easing: 'ease', fill: 'forwards' }
      );
    } else {
      anim = this.el.animate(
        [
          { transform: fromFrame.transform, opacity: fromFrame.opacity },
          { transform: 'translateY(-8px) scaleY(0.95)', opacity: 0 }
        ],
        { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' }
      );
    }
    this._anim = anim;
    anim.onfinish = () => {
      if (this._gen !== gen) return;
      this.el.classList.remove('is-closing');
      this.el.style.transformOrigin = '';
      anim.cancel();
      this._anim = null;
    };
  }
  toggle() { this.el.classList.contains('show') ? this.hide() : this.show(); }
  dispose() { this.hide({ immediate: true }); unstore(this.el, Collapse); }
}

let popSeq = 0;
export class Popover {
  constructor(trigger, opts = {}) {
    this.trigger = trigger;
    this.opts = opts;
    this.tip = null;
    this._gen = 0;
    this._anim = null;
    this._moveAnim = null;
    this._origin = { originY: 'top', originX: 'left' };
    store(trigger, Popover, () => this);
  }
  static getInstance(el) { return store(el, Popover); }
  static getOrCreateInstance(el, opts) { return store(el, Popover, () => new Popover(el, opts)); }
  show() {
    const gen = ++this._gen;
    let fromFrame = null;
    const isNew = !this.tip;
    if (!this.tip) {
      const id = `coss-popover-${++popSeq}`;
      const el = document.createElement('div');
      el.className = 'popover fade show';
      el.id = id;
      el.setAttribute('role', 'tooltip');
      if (this.opts.title) {
        const h = document.createElement('div');
        h.className = 'popover-header';
        h.textContent = this.opts.title;
        el.appendChild(h);
      }
      const b = document.createElement('div');
      b.className = 'popover-body';
      if (this.opts.html) b.innerHTML = this.opts.content || '';
      else b.textContent = this.opts.content || '';
      el.appendChild(b);
      document.body.appendChild(el);
      this.tip = el;
      this.trigger.setAttribute('aria-describedby', id);
    } else if (this.tip.classList.contains('is-closing')) {
      fromFrame = captureFrame(this.tip);
      this.tip.getAnimations().forEach(a => a.cancel());
      this._anim = null;
      this.tip.classList.remove('is-closing');
      this.trigger.setAttribute('aria-describedby', this.tip.id);
    }
    const origin = placeFloating(this.tip, this.trigger, { gap: 8 });
    this._origin = origin;
    if (isNew || fromFrame) {
      const anim = animatePanelIn(this.tip, { ...origin, fromFrame, anchor: this.trigger });
      this._anim = anim;
      if (anim) {
        anim.onfinish = () => {
          if (this._gen !== gen) return;
          this._anim = null;
        };
      }
    }
  }
  update() {
    if (!this.tip || !this.trigger.isConnected) return;
    const prev = this.tip.getBoundingClientRect();
    this._origin = placeFloating(this.tip, this.trigger, { gap: 8 });
    if (prefersReducedMotion() || typeof this.tip.animate !== 'function' || !prev.width) return;
    const next = this.tip.getBoundingClientRect();
    const dx = prev.left - next.left;
    const dy = prev.top - next.top;
    if (Math.abs(dx) < 1 && Math.abs(dy) < 1) return;
    this._moveAnim?.cancel();
    this._moveAnim = this.tip.animate(
      [
        { transform: `translate(${dx}px, ${dy}px)` },
        { transform: 'translate(0px, 0px)' }
      ],
      { duration: 180, easing: 'ease-in-out' }
    );
  }
  hide({ immediate = false } = {}) {
    if (!this.tip) {
      this.trigger.removeAttribute('aria-describedby');
      return;
    }
    const gen = ++this._gen;
    const tip = this.tip;
    this.trigger.removeAttribute('aria-describedby');
    this._moveAnim?.cancel();
    this._moveAnim = null;
    if (immediate || !tip.isConnected || typeof tip.animate !== 'function') {
      this._anim?.cancel();
      this._anim = null;
      tip.remove();
      this.tip = null;
      return;
    }
    const fromFrame = captureFrame(tip);
    tip.getAnimations().forEach(a => a.cancel());
    tip.classList.add('is-closing');
    const anim = animatePanelOut(tip, { ...this._origin, fromFrame, anchor: this.trigger });
    this._anim = anim;
    const finish = () => {
      if (this._gen !== gen) return;
      this._anim = null;
      tip.remove();
      if (this.tip === tip) this.tip = null;
    };
    if (anim) anim.onfinish = finish;
    else finish();
  }
  dispose() { this.hide({ immediate: true }); unstore(this.trigger, Popover); }
}

export class Alert {
  constructor(el) { this.el = el; store(el, Alert, () => this); }
  static getInstance(el) { return store(el, Alert); }
  static getOrCreateInstance(el) { return store(el, Alert, () => new Alert(el)); }
  close() { this.el.remove(); }
  dispose() { unstore(this.el, Alert); }
}

export class Tooltip {
  constructor(el) { this.el = el; store(el, Tooltip, () => this); }
  static getInstance(el) { return store(el, Tooltip); }
  static getOrCreateInstance(el) { return store(el, Tooltip, () => new Tooltip(el)); }
  dispose() { unstore(this.el, Tooltip); }
}

function closeDropdowns(opts) {
  document.querySelectorAll('.dropdown-menu.show').forEach(m => {
    const t = m.parentElement?.querySelector('[data-bs-toggle="dropdown"]');
    if (t) Dropdown.getInstance(t)?.hide(opts);
    else m.classList.remove('show');
  });
}

// 全局事件委托：下拉菜单、弹窗、页签、折叠、提示关闭（单实例保护，避免重复挂载双次切换）
if (!cossState.delegated) {
  cossState.delegated = true;
  document.addEventListener('click', event => {
    const dismissModal = event.target.closest('[data-bs-dismiss="modal"]');
    if (dismissModal) {
      const m = dismissModal.closest('.modal');
      if (m) Modal.getOrCreateInstance(m).hide();
      return;
    }
    const dismissAlert = event.target.closest('[data-bs-dismiss="alert"]');
    if (dismissAlert) {
      const a = dismissAlert.closest('.alert');
      if (a) Alert.getOrCreateInstance(a).close();
      return;
    }
    const ddTrigger = event.target.closest('[data-bs-toggle="dropdown"]');
    if (ddTrigger) {
      event.preventDefault();
      Dropdown.getOrCreateInstance(ddTrigger).toggle();
      return;
    }
    const modalTrigger = event.target.closest('[data-bs-toggle="modal"]');
    if (modalTrigger) {
      event.preventDefault();
      const { openRect } = resolveModalAnchor(modalTrigger);
      // 菜单项长成弹窗：收起中的菜单降到遮罩之下，展开中的弹窗始终在上层
      const hostMenu = modalTrigger.closest('.dropdown-menu');
      closeDropdowns();
      if (hostMenu?.classList.contains('is-closing')) hostMenu.style.zIndex = '1045';
      const target = targetOf(modalTrigger);
      if (target) Modal.getOrCreateInstance(target).show(modalTrigger, { fromRect: openRect });
      return;
    }
    const tabTrigger = event.target.closest('[data-bs-toggle="tab"]');
    if (tabTrigger) {
      event.preventDefault();
      Tab.getOrCreateInstance(tabTrigger).show();
      return;
    }
    const collapseTrigger = event.target.closest('[data-bs-toggle="collapse"]');
    if (collapseTrigger) {
      event.preventDefault();
      const target = targetOf(collapseTrigger);
      if (target) Collapse.getOrCreateInstance(target).toggle();
      return;
    }
    // 点击弹窗遮罩空白处关闭
    if (event.target.classList?.contains('modal') && event.target.classList.contains('show')) {
      Modal.getOrCreateInstance(event.target).hide();
      return;
    }
    // 点击外部或菜单项时收起已打开的下拉菜单
    const inMenu = event.target.closest('.dropdown-menu');
    if (!inMenu || event.target.closest('.dropdown-item')) {
      closeDropdowns();
    }
  });

  document.addEventListener('keydown', event => {
    if (event.key === 'ArrowDown') {
      const ddTrigger = event.target.closest?.('[data-bs-toggle="dropdown"]');
      if (ddTrigger) {
        event.preventDefault();
        const dd = Dropdown.getOrCreateInstance(ddTrigger);
        if (!dd.isOpen()) dd.show();
        return;
      }
    }
    if (event.key !== 'Escape') return;
    if (cossState.openModals.length > 0) {
      cossState.openModals[cossState.openModals.length - 1].hide();
      return;
    }
    closeDropdowns({ restoreFocus: true });
  });

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => initPillGroups(document, { animate: false }));
  } else {
    queueMicrotask(() => initPillGroups(document, { animate: false }));
  }

  document.addEventListener('change', event => {
    const input = event.target;
    if (!input?.classList?.contains('form-selectgroup-input') || !input.checked) return;
    const group = input.closest('.form-selectgroup');
    const label = input.closest('.form-selectgroup-item')?.querySelector('.form-selectgroup-label');
    if (group && label) syncPill(group, label, { animate: true });
  });

  document.addEventListener('shown.bs.modal', event => {
    if (event.target) initPillGroups(event.target, { animate: false });
  });
}
