import { Alert, Collapse, Dropdown, Modal, Popover, Tab, Tooltip } from '/static/js/coss-ui.js?v=5';

const progress = document.getElementById('nav-progress');
const positions = new Map();
let entry = 0;
let sequence = 0;
let route = location.pathname + location.search;
let pending = null;
history.replaceState({ ...history.state, airopscatPage: entry }, '');
if (document.readyState === 'complete') history.scrollRestoration = 'manual';

function stop() {
  if (pending) pending.abort();
  pending = null;
  progress.classList.add('d-none');
  document.querySelector('.page-wrapper')?.removeAttribute('aria-busy');
}

function nativeRequired() {
  // 运维任务继续使用原生 beforeunload 确认；打开的模态框由整页导航负责释放。
  return 'navigationNative' in document.body.dataset || document.querySelector('.modal-backdrop, .offcanvas-backdrop');
}

// 按需插入的页面脚本（page.js）不算全局资源。
function assets(doc) {
  return Array.from(doc.querySelectorAll('script:not([data-page-script]), link[rel="stylesheet"]'), el =>
    el.tagName === 'SCRIPT' ? [el.getAttribute('src'), el.type, el.textContent] : [el.getAttribute('href')]
  );
}
const initialAssets = JSON.stringify(assets(document));

function dispose(root) {
  root.querySelectorAll('.alert, .collapse, .modal, [data-bs-toggle], [data-account-usage]').forEach(el => {
    [Alert, Collapse, Dropdown, Modal, Popover, Tab, Tooltip].forEach(component => component.getInstance(el)?.dispose());
  });
}

function scrollToPage(url, position) {
  if (position) { window.scrollTo({ left: position[0], top: position[1], behavior: 'instant' }); return; }
  if (url.hash) {
    let id;
    try { id = decodeURIComponent(url.hash.slice(1)); } catch (_) { id = url.hash.slice(1); }
    const target = document.getElementById(id) || document.getElementsByName(id)[0];
    if (target) { target.scrollIntoView(); return; }
  }
  window.scrollTo({ left: 0, top: 0, behavior: 'instant' });
}


// —— 页面连续过渡（View Transitions）——
// 不同页面：被点击的行标题延续为目标页同名标题，返回时原路退回；其余旧内容先淡出、新内容后淡入。
// 同一页面（排序、翻页、筛选）：同一实体的行从旧位置移到新位置，仅一端存在的行淡出或淡入。
// 浏览器不支持时直接替换。
const TITLE_SEL = '.page-body h1, .page-body h2, .page-body h3';
const ROW_LIMIT = 150;
const textOf = el => el.textContent.replace(/\s+/g, ' ').trim();
function pathOf(a) {
  try { return new URL(a.getAttribute('href'), location.href).pathname; } catch (_) { return null; }
}
function inViewport(el) {
  const r = el.getBoundingClientRect();
  return r.width > 0 && r.height > 0 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
}
// 只认链接实体路径：旧页指向新页的链接 ↔ 新页同名标题；或新页指向旧页的链接 ↔ 旧页同名标题。
function pairTitle(oldPage, oldPath, nextPage, nextPath, clicked) {
  if (oldPath === nextPath) return null;
  const heads = root => Array.from(root.querySelectorAll(TITLE_SEL)).slice(0, 3);
  const linksTo = (root, path) => Array.from(root.querySelectorAll('.page-body a[href]')).filter(a => pathOf(a) === path && textOf(a));
  // 前进：列表行 → 详情标题
  const nextHeads = heads(nextPage);
  if (nextHeads.length) {
    const byText = new Map(nextHeads.map(h => [textOf(h), h]));
    const cands = linksTo(oldPage, nextPath).filter(a => byText.has(textOf(a)) && inViewport(a));
    const row = clicked?.closest('tr, .list-group-item, .card, .dash-card-server, .dash-flow-item');
    const src = cands.find(a => a === clicked) || cands.find(a => row?.contains(a)) || (cands.length === 1 ? cands[0] : null);
    if (src) return { from: src, to: byText.get(textOf(src)) };
  }
  // 返回：详情标题 → 列表行
  const oldHeads = heads(oldPage).filter(inViewport);
  if (oldHeads.length) {
    const back = linksTo(nextPage, oldPath);
    for (const h of oldHeads) {
      const t = textOf(h);
      const hits = back.filter(a => textOf(a) === t);
      if (hits.length === 1) return { from: h, to: hits[0] };
    }
  }
  return null;
}
function rowKey(tr) {
  const link = tr.querySelector('a[href*="/edit"]');
  const path = link && pathOf(link);
  const box = tr.querySelector('input[type="checkbox"][value]');
  const raw = path || (box ? `${box.name || Object.keys(box.dataset)[0] || 'row'}-${box.value}` : '');
  return raw ? 'vt-row-' + raw.replace(/[^a-zA-Z0-9_-]/g, '-') : '';
}
function nameRows(root) {
  const seen = new Set();
  const named = [];
  for (const tr of Array.from(root.querySelectorAll('.page-body tbody > tr')).slice(0, ROW_LIMIT)) {
    const key = rowKey(tr);
    if (!key || seen.has(key)) continue;
    seen.add(key);
    tr.style.viewTransitionName = key;
    tr.style.viewTransitionClass = 'vt-row';
    named.push(tr);
  }
  return named;
}
function setName(el, name) {
  el.style.viewTransitionName = name;
}
function clearNames(els) {
  els.forEach(el => { el.style.viewTransitionName = ''; el.style.viewTransitionClass = ''; });
}
function transitionDuration(samePage) {
  const m = window.AirOpsMotion;
  if (m?.prefersReducedMotion()) return 150;
  const desktop = m?.isDesktopFine();
  let ms = samePage ? (desktop ? 300 : 450) : (desktop ? 340 : 500);
  if (m?.lastInput === 'keyboard') ms = Math.round(ms * 0.8);
  return ms;
}
// 焦点等价物：同页更新时把焦点还给触发控件在新页面中的对应元素
function focusKey(el) {
  if (!(el instanceof HTMLElement) || el === document.body) return null;
  if (el.id) return { sel: '#' + CSS.escape(el.id) };
  if (el.name && el.form) return { sel: `form [name="${CSS.escape(el.name)}"]` };
  if (el.title) return { sel: `[title="${CSS.escape(el.title)}"]` };
  return null;
}
function restoreFocus(key, root) {
  if (!key) return false;
  const el = Array.from(root.querySelectorAll(key.sel)).find(e => e.offsetParent !== null);
  if (!el) return false;
  el.focus({ preventScroll: true });
  if (typeof el.setSelectionRange === 'function' && /^(text|search)$/.test(el.type)) {
    try { el.setSelectionRange(el.value.length, el.value.length); } catch (_) {}
  }
  return true;
}

// 局部导航只接管控制台内的普通链接。
function softURL(link) {
  if (link.target || link.hasAttribute('download') || link.hasAttribute('data-bs-toggle') || nativeRequired()) return null;
  const url = new URL(link.href, location.href);
  if (url.origin !== location.origin || !/^\/admin(?:\/|$)/.test(url.pathname)) return null;
  return url;
}

function fetchPage(url, signal) {
  return fetch(url.href, { signal, headers: { Accept: 'text/html' }, cache: 'no-store' }).then(async response => {
    if (!response.ok || !response.headers.get('Content-Type')?.includes('text/html') ||
        response.headers.has('Content-Disposition')) throw new Error('需要整页导航');
    return { url: response.url, html: await response.text() };
  });
}

// —— 预取 ——
// 鼠标在链接上停留片刻、或触屏按下时，提前请求目标页；点击时直接复用，省掉等待响应的时间。
// 只预取只读页面（列表、新建、编辑、详情）；仅保留一条，鼠标离开链接、提交表单或超过 PREFETCH_TTL 即作废。
const PREFETCH_TTL = 10000;
const PREFETCH_DELAY = 80;
const PREFETCH_PATH = /^\/admin(?:\/[a-z-]+(?:\/idle|\/new)?|\/[a-z-]+\/\d+\/(?:edit|bindings|records)|\/monitor\/\d+|\/domains\/\d+\/records\/(?:new|\d+\/edit))?\/?$/;
let prefetched = null;
let hoverLink = null;
let hoverTimer = 0;
const pageKey = url => url.pathname + url.search;

function dropPrefetch() {
  prefetched?.controller.abort();
  prefetched = null;
}

function prefetch(link) {
  const url = softURL(link);
  if (!url || pending || !PREFETCH_PATH.test(url.pathname) || pageKey(url) === route) return;
  if (prefetched?.key === pageKey(url) && performance.now() - prefetched.at < PREFETCH_TTL) return;
  dropPrefetch();
  const controller = new AbortController();
  const promise = fetchPage(url, controller.signal);
  promise.catch(() => {});
  prefetched = { key: pageKey(url), link, at: performance.now(), promise, controller };
}

function takePrefetched(url) {
  const hit = prefetched;
  prefetched = null;
  if (hit && hit.key === pageKey(url) && performance.now() - hit.at < PREFETCH_TTL) return hit;
  hit?.controller.abort();
  return null;
}

document.addEventListener('pointerover', event => {
  if (event.pointerType !== 'mouse') return;
  const link = event.target.closest?.('a[href]');
  if (!link || link === hoverLink) return;
  clearTimeout(hoverTimer);
  hoverLink = link;
  hoverTimer = setTimeout(() => prefetch(link), PREFETCH_DELAY);
}, { passive: true });
document.addEventListener('pointerout', event => {
  // 触屏抬起时会先触发 pointerout 再触发 click，只按鼠标离开作废
  if (event.pointerType !== 'mouse' || !hoverLink || hoverLink.contains(event.relatedTarget)) return;
  clearTimeout(hoverTimer);
  if (prefetched?.link === hoverLink) dropPrefetch();
  hoverLink = null;
}, { passive: true });
document.addEventListener('pointerdown', event => {
  if (event.button !== 0) return;
  const link = event.target.closest?.('a[href]');
  if (link) prefetch(link);
}, { passive: true });
document.addEventListener('pointercancel', event => { if (event.pointerType !== 'mouse') dropPrefetch(); }, { passive: true });

let navSeq = 0;
let activeTransition = null;
let cleanupTransition = null;
async function navigate(url, restoreEntry, link) {
  const hit = takePrefetched(url);
  stop();
  // data-loading 链接（如排序列头）把图标换成加载动画；成功时随旧页面一起替换。
  const icon = link?.hasAttribute('data-loading') ? link.querySelector('.coss-icon, i') : null;
  let spinner = null;
  if (icon) {
    spinner = document.createElement('span');
    spinner.className = 'spinner-border spinner-border-sm';
    spinner.setAttribute('aria-hidden', 'true');
    icon.replaceWith(spinner);
  }
  const request = new AbortController();
  pending = request;
  progress.classList.remove('d-none');
  document.querySelector('.page-wrapper').setAttribute('aria-busy', 'true');
  const timeout = setTimeout(() => request.abort(), 15000);
  let committed = false;
  try {
    let loaded = null;
    if (hit) {
      request.signal.addEventListener('abort', () => hit.controller.abort(), { once: true });
      loaded = await hit.promise.catch(() => null);
      if (pending !== request) return;
    }
    loaded ||= await fetchPage(url, request.signal);
    const nextURL = new URL(loaded.url);
    if (nextURL.origin !== location.origin) throw new Error('跨站跳转');
    if (!nextURL.hash) nextURL.hash = url.hash;
    const doc = new DOMParser().parseFromString(loaded.html, 'text/html');
    if (pending !== request) return;
    const nextPage = doc.querySelector('.page-wrapper');
    const nextHeader = doc.querySelector('.page > header');
    if (!nextPage || !nextHeader || JSON.stringify(assets(doc)) !== initialAssets || nativeRequired()) {
      throw new Error('页面需要重新加载');
    }
    // 目标页用到的按需脚本先加载完，换页后 mount 即可直接初始化
    await window.AirOpsPage.load(nextPage);
    if (pending !== request) return;
    const page = document.querySelector('.page-wrapper');
    const header = document.querySelector('.page > header');
    // 后退前进时 location 已是目标地址，旧页面路径以已渲染的 route 为准
    const oldPath = new URL(route, location.href).pathname;
    const samePage = nextURL.pathname === oldPath;
    // 自动打开的弹窗自带入场动画；页面过渡的列表行和顶栏快照会盖在弹窗上方。
    const opensFormModal = !!nextPage.querySelector('.modal[data-form-open]');
    const seq = ++navSeq;
    const swap = () => {
      // 过渡被跳过或被新导航取代时，回调仍会执行：只让最新一次导航落地
      if (seq !== navSeq || pending !== request) return;
      const focusTarget = samePage ? focusKey(document.activeElement) : null;
      const pillSnap = window.AirOpsMotion?.capturePills(page, oldPath);
      window.AirOpsPage.unmount();
      dispose(page);
      dispose(header);
      // 保留导航栏与进度条节点，仅更新菜单、用户状态和页面内容。
      header.querySelector('.container-xl').replaceWith(nextHeader.querySelector('.container-xl'));
      page.replaceWith(nextPage);
      document.title = doc.title;
      history.scrollRestoration = 'manual';
      if (restoreEntry === undefined) {
        entry = ++sequence;
        history.pushState({ airopscatPage: entry }, '', nextURL.href);
      } else {
        entry = restoreEntry;
        history.replaceState({ ...history.state, airopscatPage: entry }, '', nextURL.href);
      }
      committed = true;
      route = nextURL.pathname + nextURL.search;
      progress.classList.add('d-none');
      window.AirOpsPage.mount();
      window.AirOpsMotion?.initPillGroups(nextPage, { animate: false });
      window.AirOpsMotion?.handoffPills(pillSnap, nextPage, nextURL.pathname);
      if (!opensFormModal && !restoreFocus(focusTarget, nextPage)) {
        const heading = nextPage.querySelector('.page-title');
        if (heading) { heading.setAttribute('tabindex', '-1'); heading.focus({ preventScroll: true }); }
      }
      scrollToPage(nextURL, restoreEntry === undefined ? null : positions.get(entry));
    };

    if (opensFormModal || typeof document.startViewTransition !== 'function' || document.visibilityState !== 'visible') {
      cleanupTransition?.();
      activeTransition?.skipTransition();
      swap();
    } else {
      const reduced = Boolean(window.AirOpsMotion?.prefersReducedMotion());
      const html = document.documentElement;
      // 先同步清掉上一轮过渡的命名，再为本轮命名，避免异步清理误删本轮快照
      cleanupTransition?.();
      activeTransition?.skipTransition();
      const named = [];
      const pair = reduced ? null : pairTitle(page, oldPath, nextPage, nextURL.pathname, link);
      if (pair) { setName(pair.from, 'vt-title'); named.push(pair.from); }
      if (samePage && !reduced) named.push(...nameRows(page));
      setName(header, 'vt-header');
      named.push(header);
      html.style.setProperty('--vt-dur', `${transitionDuration(samePage)}ms`);
      html.classList.toggle('vt-same', samePage);
      html.classList.toggle('vt-reduced', reduced);
      const transition = document.startViewTransition(() => {
        clearNames(named.filter(el => el !== header));
        swap();
        if (seq !== navSeq) return;
        if (pair?.to.isConnected && inViewport(pair.to)) {
          // 标题按文字宽度参与过渡，两端快照比例一致才能直接缩放
          pair.to.style.width = 'fit-content';
          setName(pair.to, 'vt-title');
          named.push(pair.to);
        }
        if (samePage && !reduced) named.push(...nameRows(nextPage));
      });
      let cleaned = false;
      const cleanup = () => {
        if (cleaned) return;
        cleaned = true;
        clearNames(named);
        if (pair?.to) pair.to.style.width = '';
      };
      activeTransition = transition;
      cleanupTransition = cleanup;
      transitionStart = 0;
      transition.ready.then(() => { if (activeTransition === transition) transitionStart = performance.now(); }, () => {});
      transition.finished.finally(() => {
        cleanup();
        if (activeTransition !== transition) return;
        activeTransition = null;
        cleanupTransition = null;
        html.classList.remove('vt-same', 'vt-reduced');
        html.style.removeProperty('--vt-dur');
      });
      await transition.updateCallbackDone;
    }
    if (!committed && seq === navSeq) throw new Error('页面未替换');
  } catch (_) {
    if (pending !== request) return;
    // 不重放 POST；这里接管的只有普通 GET 链接。
    if (committed || restoreEntry !== undefined) location.replace(url.href);
    else location.assign(url.href);
  } finally {
    clearTimeout(timeout);
    if (spinner && icon && !committed) spinner.replaceWith(icon);
    if (pending === request) {
      pending = null;
      progress.classList.add('d-none');
      document.querySelector('.page-wrapper')?.removeAttribute('aria-busy');
    }
  }
}

// 过渡期间覆盖层会吞掉命中测试：按下即跳到末帧，不锁定输入。
// 只有用户看到的就是新页面时才把随后的点击转交给指针下的真实元素：顶栏两端相同，
// 其余区域须过渡过半（新内容已占主导）；否则只结束动画，避免误触新页面同坐标的控件。
let redirectClick = false;
let transitionStart = 0;
document.addEventListener('pointerdown', event => {
  redirectClick = false;
  if (!activeTransition || event.target !== document.documentElement) return;
  const header = document.querySelector('.page > header')?.getBoundingClientRect();
  const inHeader = header && event.clientY >= header.top && event.clientY < header.bottom;
  const dur = parseFloat(document.documentElement.style.getPropertyValue('--vt-dur')) || 0;
  const pastHalf = transitionStart > 0 && performance.now() - transitionStart >= dur * 0.5;
  activeTransition.skipTransition();
  redirectClick = Boolean(inHeader || pastHalf);
}, true);
document.addEventListener('click', event => {
  if (!redirectClick) return;
  redirectClick = false;
  if (event.target !== document.documentElement) return;
  const el = document.elementFromPoint(event.clientX, event.clientY);
  if (!el || el === document.documentElement || el === document.body) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  const focusable = el.closest('a[href], button, input, select, textarea, [tabindex]');
  if (focusable && !(focusable instanceof HTMLAnchorElement)) focusable.focus({ preventScroll: true });
  el.click();
}, true);

window.addEventListener('scroll', () => { positions.set(entry, [scrollX, scrollY]); }, { passive: true });
document.addEventListener('click', event => {
  const link = event.target.closest('a[href]');
  if (!link || event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  const url = softURL(link);
  if (!url) return;
  if (url.pathname + url.search === route && url.hash) { stop(); return; }
  event.preventDefault();
  positions.set(entry, [scrollX, scrollY]);
  navigate(url, undefined, link);
});

window.addEventListener('popstate', event => {
  if (nativeRequired() || typeof event.state?.airopscatPage !== 'number') {
    stop();
    location.reload();
    return;
  }
  if (location.pathname + location.search === route) {
    stop();
    entry = event.state.airopscatPage;
    scrollToPage(new URL(location.href), positions.get(entry));
    return;
  }
  navigate(new URL(location.href), event.state.airopscatPage);
});

// 同页筛选（提交到当前页面的 GET 表单）走局部导航，让列表行原位重排；其他表单仍走原生提交。
document.addEventListener('submit', event => {
  const form = event.target;
  if (event.defaultPrevented || !(form instanceof HTMLFormElement) || !form.closest('.page-wrapper')) return;
  const submitter = event.submitter;
  const method = (submitter?.getAttribute('formmethod') || form.getAttribute('method') || 'get').toLowerCase();
  if (method !== 'get' || form.target || submitter?.getAttribute('formtarget') || nativeRequired()) return;
  const url = new URL(submitter?.getAttribute('formaction') || form.getAttribute('action') || location.href, location.href);
  if (url.origin !== location.origin || url.pathname !== new URL(route, location.href).pathname) return;
  url.search = new URLSearchParams(new FormData(form, submitter || null)).toString();
  url.hash = '';
  event.preventDefault();
  positions.set(entry, [scrollX, scrollY]);
  navigate(url, undefined, submitter || form);
});
// 其余表单仍走原生提交，避免等待中的 GET 覆盖提交结果。
document.addEventListener('submit', event => { dropPrefetch(); if (!event.defaultPrevented) stop(); });
// 离开文档后交还浏览器恢复滚动（刷新、跨文档后退）；回到本文档再由局部导航接管。
window.addEventListener('pagehide', () => { stop(); history.scrollRestoration = 'auto'; });
window.addEventListener('pageshow', () => { stop(); history.scrollRestoration = 'manual'; });
