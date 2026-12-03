import { Modal } from '/static/js/coss-ui.js?v=5';

// 弹窗编辑列表的新增/编辑弹窗（docs/ui.md「弹窗编辑」）：表单由服务端按 ?edit= / ?new=1 / 校验失败渲染，
// 带 data-form-open 的弹窗在页面加载后自动打开，并把地址栏换成 data-form-url（校验失败时地址栏是提交地址，刷新会失效）；
// 关闭时从地址栏去掉 edit、new、done，刷新不再重开。
const MODAL_PARAMS = ['edit', 'new', 'done'];

window.AirOpsPage.register(() => {
  document.querySelectorAll('.modal[data-form-modal][data-form-open]').forEach(el => {
    const target = el.dataset.formUrl;
    if (target && target !== location.pathname + location.search) history.replaceState(history.state, '', target);
    Modal.getOrCreateInstance(el).show();
  });
  const onHidden = event => {
    if (!event.target.matches?.('.modal[data-form-modal]')) return;
    const url = new URL(location.href);
    if (!MODAL_PARAMS.some(k => url.searchParams.has(k))) return;
    MODAL_PARAMS.forEach(k => url.searchParams.delete(k));
    history.replaceState(history.state, '', url);
  };
  document.addEventListener('hidden.bs.modal', onHidden);
  return () => document.removeEventListener('hidden.bs.modal', onHidden);
});
