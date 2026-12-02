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
  return { transform: tr, opacity: Number.isFinite(op) ? op : 1 };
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
  p.style.left = `${Math.round(to.left)}px`;
  p.style.top = `${Math.round(to.top)}px`;
  p.style.width = `${Math.round(to.width)}px`;
  p.style.height = `${Math.round(to.height)}px`;
  p.style.borderRadius = getComputedStyle(target).borderRadius;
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

  const dx = prev.left - to.left;
  const dy = prev.top - to.top;
  const sx = prev.width / to.width;
  const sy = prev.height / to.height;

  let midLeft, midTop, midWidth, midHeight;
  if (Math.abs(to.left - prev.left) >= Math.abs(to.top - prev.top)) {
    const pR = prev.left + prev.width;
    const tR = to.left + to.width;
    if (to.left > prev.left || (to.left === prev.left && to.width >= prev.width)) {
      const mR = pR + (tR - pR) * 0.92;
      midLeft = prev.left + (to.left - prev.left) * 0.32;
      midWidth = Math.max(8, mR - midLeft);
    } else {
      midLeft = prev.left + (to.left - prev.left) * 0.92;
      const mR = pR + (tR - pR) * 0.32;
      midWidth = Math.max(8, mR - midLeft);
    }
    const baseH = prev.height + (to.height - prev.height) * 0.42;
    midHeight = Math.max(8, baseH * 0.85);
    const baseCy = (prev.top + prev.height / 2) + ((to.top + to.height / 2) - (prev.top + prev.height / 2)) * 0.42;
    midTop = baseCy - midHeight / 2;
  } else {
    const pB = prev.top + prev.height;
    const tB = to.top + to.height;
    if (to.top >= prev.top) {
      const mB = pB + (tB - pB) * 0.92;
      midTop = prev.top + (to.top - prev.top) * 0.32;
      midHeight = Math.max(8, mB - midTop);
    } else {
      midTop = prev.top + (to.top - prev.top) * 0.92;
      const mB = pB + (tB - pB) * 0.32;
      midHeight = Math.max(8, mB - midTop);
    }
    const baseW = prev.width + (to.width - prev.width) * 0.42;
    midWidth = Math.max(8, baseW * 0.85);
    const baseCx = (prev.left + prev.width / 2) + ((to.left + to.width / 2) - (prev.left + prev.width / 2)) * 0.42;
    midLeft = baseCx - midWidth / 2;
  }

  const anim = p.animate(
    [
      { transform: `translate3d(${dx}px, ${dy}px, 0) scale(${sx}, ${sy})`, offset: 0 },
      { transform: `translate3d(${midLeft - to.left}px, ${midTop - to.top}px, 0) scale(${midWidth / to.width}, ${midHeight / to.height})`, offset: 0.42 },
      { transform: 'translate3d(0px, 0px, 0) scale(1, 1)', offset: 1 }
    ],
    { duration: pillDuration(), easing: EASE_CONTINUITY }
  );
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

function animatePanelIn(el, { originY = 'top', originX = 'left', fromFrame = null } = {}) {
  if (typeof el.animate !== 'function') return null;
  const dur = panelDuration();
  if (prefersReducedMotion()) {
    const startOp = fromFrame ? fromFrame.opacity : 0;
    return el.animate(
      [{ opacity: startOp }, { opacity: 1 }],
      { duration: 150, easing: 'ease', fill: 'none' }
    );
  }
  const tx = originX === 'right' ? 6 : originX === 'left' ? -6 : 0;
  const ty = originY === 'bottom' ? 6 : -6;
  const start = fromFrame || { transform: `translate(${tx}px, ${ty}px) scale(0.88)`, opacity: 0 };
  const midOp = Math.max(start.opacity, 1);
  return el.animate(
    [
      { transform: start.transform, opacity: start.opacity, offset: 0 },
      { transform: 'translate(0px, 0px) scale(1)', opacity: midOp, offset: 0.35 },
      { transform: 'translate(0px, 0px) scale(1)', opacity: 1, offset: 1 }
    ],
    { duration: dur, easing: EASE_CONTINUITY, fill: 'none' }
  );
}

function animatePanelOut(el, { originY = 'top', originX = 'left', fromFrame = null } = {}) {
  if (typeof el.animate !== 'function') return null;
  const dur = Math.round(panelDuration() * 0.78);
  if (prefersReducedMotion()) {
    const startOp = fromFrame ? fromFrame.opacity : 1;
    return el.animate(
      [{ opacity: startOp }, { opacity: 0 }],
      { duration: 150, easing: 'ease', fill: 'forwards' }
    );
  }
  const tx = originX === 'right' ? 6 : originX === 'left' ? -6 : 0;
  const ty = originY === 'bottom' ? 6 : -6;
  const start = fromFrame || { transform: 'translate(0px, 0px) scale(1)', opacity: 1 };
  return el.animate(
    [
      { transform: start.transform, opacity: start.opacity, offset: 0 },
      { transform: `translate(${tx}px, ${ty}px) scale(0.88)`, opacity: 0, offset: 1 }
    ],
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
      hl.style.height = `${Math.round(height)}px`;
      hl.style.transform = `translate3d(0, ${Math.round(top)}px, 0)`;
      hl.style.opacity = '1';
    };

    if (activeItem) {
      const prevTrans = hl.style.transition;
      hl.style.transition = 'none';
      moveTo(activeItem);
      void hl.offsetHeight;
      hl.style.transition = prevTrans;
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
    const anim = animatePanelIn(this.menu, { ...origin, fromFrame });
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
    const anim = animatePanelOut(this.menu, { ...this._origin, fromFrame });
    this._anim = anim;
    const finish = () => {
      if (this._gen !== gen) return;
      this.menu.classList.remove('is-closing');
      this._clearInlineStyles();
      anim?.cancel();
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
    let liveFromRect = null;
    if (wasClosing && content) {
      const r = content.getBoundingClientRect();
      if (r.width > 4 && r.height > 4) liveFromRect = r;
    }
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
      const dur = expandDuration();
      if (prefersReducedMotion()) {
        this._anim = content.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150, easing: 'ease' });
        this._anim.onfinish = () => { if (this._gen === gen) this._anim = null; };
      } else {
        const toRect = content.getBoundingClientRect();
        const src = liveFromRect || fromRect || anchor.openRect;
        content.style.transformOrigin = 'center center';
        let startTr = 'translate3d(0px, 18px, 0) scale(0.92)';
        if (src && toRect.width > 0 && toRect.height > 0) {
          const dx = (src.left + src.width / 2) - (toRect.left + toRect.width / 2);
          const dy = (src.top + src.height / 2) - (toRect.top + toRect.height / 2);
          const sx = clamp(src.width / toRect.width, 0.2, 1.4);
          const sy = clamp(src.height / toRect.height, 0.2, 1.4);
          startTr = `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0) scale(${sx.toFixed(4)}, ${sy.toFixed(4)})`;
        }
        const startOp = liveFromRect ? Number(getComputedStyle(content).opacity) || 1 : 0;
        const anim = content.animate(
          [
            { transform: startTr, opacity: startOp, offset: 0 },
            { transform: 'translate3d(0px, 0px, 0) scale(1, 1)', opacity: 1, offset: 0.35 },
            { transform: 'translate3d(0px, 0px, 0) scale(1, 1)', opacity: 1, offset: 1 }
          ],
          { duration: dur, easing: EASE_CONTINUITY }
        );
        this._anim = anim;
        anim.onfinish = () => {
          if (this._gen !== gen) return;
          this._anim = null;
          content.style.transformOrigin = '';
        };
        if (!liveFromRect) {
          const delay = Math.round(dur * 0.45);
          content.querySelectorAll('.modal-body, .modal-footer').forEach(part => {
            this._childAnims.push(part.animate(
              [{ opacity: 0 }, { opacity: 1 }],
              { duration: 160, delay, easing: 'ease-out', fill: 'backwards' }
            ));
          });
        }
      }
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

    const fromTr = fromDrag
      ? `translate3d(0px, ${fromDrag.dy.toFixed(1)}px, 0) scale(${fromDrag.scale.toFixed(4)})`
      : captureFrame(content).transform;
    const fromOp = Number(getComputedStyle(content).opacity);
    const curRect = content.getBoundingClientRect();
    content.style.transform = '';
    this._cancelAnims();
    this.el.classList.add('is-closing');
    if (!keepBackdrop) syncBackdrop();

    let anim;
    if (prefersReducedMotion()) {
      anim = content.animate(
        [{ opacity: Number.isFinite(fromOp) ? fromOp : 1 }, { opacity: 0 }],
        { duration: 150, easing: 'ease', fill: 'forwards' }
      );
    } else if (fromDrag) {
      const vh = window.visualViewport?.height || window.innerHeight;
      const endY = Math.max(fromDrag.dy + 160, vh * 0.45);
      const dur = clamp(Math.round(280 / Math.max(0.7, fromDrag.vy * 1.4)), 160, 320);
      content.style.transformOrigin = 'center center';
      anim = content.animate(
        [
          { transform: fromTr, opacity: 1 },
          { transform: `translate3d(0px, ${endY.toFixed(1)}px, 0) scale(0.82)`, opacity: 0 }
        ],
        { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' }
      );
    } else {
      const dst = rectVisible(this._closeAnchor);
      content.style.transformOrigin = 'center center';
      let endTr = 'translate3d(0px, 14px, 0) scale(0.92)';
      if (dst && curRect.width > 0 && curRect.height > 0) {
        const restRect = content.getBoundingClientRect();
        if (restRect.width > 0 && restRect.height > 0) {
          const dx = (dst.left + dst.width / 2) - (restRect.left + restRect.width / 2);
          const dy = (dst.top + dst.height / 2) - (restRect.top + restRect.height / 2);
          const sx = clamp(dst.width / restRect.width, 0.2, 1.4);
          const sy = clamp(dst.height / restRect.height, 0.2, 1.4);
          endTr = `translate3d(${dx.toFixed(1)}px, ${dy.toFixed(1)}px, 0) scale(${sx.toFixed(4)}, ${sy.toFixed(4)})`;
        }
      }
      const dur = Math.round(expandDuration() * 0.78);
      anim = content.animate(
        [
          { transform: fromTr, opacity: Number.isFinite(fromOp) ? fromOp : 1 },
          { transform: endTr, opacity: 0 }
        ],
        { duration: dur, easing: EASE_CONTINUITY, fill: 'forwards' }
      );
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
      this._anim?.cancel();
      this._anim = null;
      this.tip.classList.remove('is-closing');
      this.trigger.setAttribute('aria-describedby', this.tip.id);
    }
    const origin = placeFloating(this.tip, this.trigger, { gap: 8 });
    this._origin = origin;
    if (isNew || fromFrame) {
      const anim = animatePanelIn(this.tip, { ...origin, fromFrame });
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
    this._anim?.cancel();
    tip.classList.add('is-closing');
    const anim = animatePanelOut(tip, { ...this._origin, fromFrame });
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
      closeDropdowns();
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
