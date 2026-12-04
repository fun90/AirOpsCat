// invalid 不冒泡：统一在捕获阶段展开无效字段所在页签，局部导航后继续生效。
document.addEventListener('invalid', event => {
  const pane = event.target.closest('.tab-pane');
  if (pane && !pane.classList.contains('active')) {
    const trigger = document.querySelector(`[data-bs-target="#${CSS.escape(pane.id)}"]`);
    trigger?.click();
  }
}, true);

// 带 data-auto-submit 的筛选表单：下拉框选中即筛，搜索框回车或失焦即搜。
document.addEventListener('change', event => {
  const form = event.target.form;
  if (form?.matches('form[data-auto-submit]')) form.requestSubmit();
});

// 确认弹窗占位：confirm-modal.js 是模块，晚于页面脚本执行；此前的调用先排队，模块加载后按序交给真实实现。
window.AirOpsConfirm = (() => {
  const queue = [];
  const later = name => (...args) => new Promise(resolve => queue.push({ name, args, resolve }));
  return { queue, ask: later('ask'), notice: later('notice'), guard: later('guard') };
})();

// 页面脚本注册一次；局部导航时释放旧页面资源，再初始化新内容。
// 只在部分页面用到的较大脚本按需加载：页面出现对应元素时才插入，局部导航在换页前预先加载。
// 插入的脚本带 data-page-script，nav-progress.js 比较全局资源时忽略它们；脚本内部仍用 register 挂载。
// ?v= 由服务端按内容哈希改写；「module:」前缀表示 ES module。
window.AirOpsPage = (() => {
  const TOM_SELECT = '/static/vendor/tom-select.complete.min.js?v=1';
  const PAGE_SCRIPTS = [
    ['[data-dash-flow]', ['/static/js/dashboard-flow.js?v=11']],
    ['[data-date-range], [data-time-range], input[type="date"]', ['/static/js/coss-picker.js?v=15']],
    ['select[data-search], select[data-placement]', [TOM_SELECT, '/static/js/searchable.js?v=2']],
    ['#placements-pane', [TOM_SELECT, 'module:/static/js/node-placements.js?v=13']],
    ['[data-maintenance-batch]', ['module:/static/js/maintenance.js?v=11']],
    ['textarea[data-json-editor]', ['/static/js/json-editor.js?v=wrap2']],
    ['[data-regenerate-inbound]', ['/static/js/node-form.js?v=10']],
    ['[data-tag-picker]', ['/static/js/tag-picker.js?v=4']]
  ];
  const loading = new Map();
  const initializers = [];
  let cleanups = [];
  function run(init) {
    const cleanup = init();
    if (typeof cleanup === 'function') cleanups.push(cleanup);
  }
  function loadScript(spec) {
    if (!loading.has(spec)) {
      loading.set(spec, new Promise((resolve, reject) => {
        const el = document.createElement('script');
        const module = spec.startsWith('module:');
        if (module) el.type = 'module'; else el.async = false;
        el.src = module ? spec.slice(7) : spec;
        el.dataset.pageScript = '';
        el.onload = resolve;
        el.onerror = () => { loading.delete(spec); el.remove(); reject(new Error('页面脚本加载失败')); };
        document.body.append(el);
      }));
    }
    return loading.get(spec);
  }
  // 同一组内按顺序加载（依赖在前），各组并行。
  function load(root) {
    return Promise.all(PAGE_SCRIPTS.filter(([selector]) => root.querySelector(selector)).map(async ([, specs]) => {
      for (const spec of specs) await loadScript(spec);
    }));
  }
  return {
    load,
    register(init) { initializers.push(init); run(init); },
    mount() {
      initializers.forEach(run);
      load(document).catch(() => {});
    },
    unmount() {
      const previous = cleanups;
      cleanups = [];
      previous.reverse().forEach(cleanup => cleanup());
    }
  };
})();
if (window.AirOpsPrivacySync) window.AirOpsPage.register(window.AirOpsPrivacySync);
window.AirOpsPage.load(document).catch(() => {});
