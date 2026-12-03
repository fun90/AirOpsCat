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
window.AirOpsPage = (() => {
  const initializers = [];
  let cleanups = [];
  function run(init) {
    const cleanup = init();
    if (typeof cleanup === 'function') cleanups.push(cleanup);
  }
  return {
    register(init) { initializers.push(init); run(init); },
    mount() { initializers.forEach(run); },
    unmount() {
      const previous = cleanups;
      cleanups = [];
      previous.reverse().forEach(cleanup => cleanup());
    }
  };
})();
