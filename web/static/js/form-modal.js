import { Modal } from '/static/js/coss-ui.js?v=5';

// 附属列表（标签、Reality SNI、订阅定制）的新增/编辑弹窗：表单由服务端按 ?edit= / ?new=1 / 校验失败渲染，
// 带 data-form-open 的弹窗在页面加载后自动打开；关闭时从地址栏去掉 edit、new，刷新不再重开。
window.AirOpsPage.register(() => {
  document.querySelectorAll('.modal[data-form-modal][data-form-open]').forEach(el => Modal.getOrCreateInstance(el).show());
  const onHidden = event => {
    if (!event.target.matches?.('.modal[data-form-modal]')) return;
    const url = new URL(location.href);
    if (!url.searchParams.has('edit') && !url.searchParams.has('new')) return;
    url.searchParams.delete('edit');
    url.searchParams.delete('new');
    history.replaceState(history.state, '', url);
  };
  document.addEventListener('hidden.bs.modal', onHidden);
  return () => document.removeEventListener('hidden.bs.modal', onHidden);
});
