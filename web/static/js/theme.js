// 在样式加载前应用主题：优先使用手动选择的主题，未设置时跟随系统并实时切换，并同步 iOS/浏览器 theme-color。
// 同时恢复敏感数据隐藏状态（html[data-privacy]），点击 [data-privacy-toggle] 切换并记住。
(function () {
  var key = 'airopscat-theme';
  var preference = window.matchMedia('(prefers-color-scheme: dark)');
  function saved() {
    try {
      var v = localStorage.getItem(key);
      return v === 'dark' || v === 'light' ? v : '';
    } catch (_) { return ''; }
  }
  function current() {
    return saved() || (preference.matches ? 'dark' : 'light');
  }
  function syncThemeColor(theme) {
    var meta = document.querySelector('meta[name="theme-color"]');
    if (meta) { meta.setAttribute('content', theme === 'dark' ? '#070b13' : '#f6f3ee'); }
  }
  function apply(theme) {
    document.documentElement.setAttribute('data-bs-theme', theme);
    syncThemeColor(theme);
  }
  apply(current());
  document.addEventListener('DOMContentLoaded', function () {
    syncThemeColor(document.documentElement.getAttribute('data-bs-theme') || current());
  });
  preference.addEventListener('change', function () {
    if (!saved()) { apply(preference.matches ? 'dark' : 'light'); }
  });
  document.addEventListener('click', function (event) {
    var btn = event.target.closest('[data-theme-toggle]');
    if (!btn) { return; }
    var next = document.documentElement.getAttribute('data-bs-theme') === 'dark' ? 'light' : 'dark';
    try { localStorage.setItem(key, next); } catch (_) {}
    apply(next);
  });

  var privacyKey = 'airopscat-privacy';
  function syncPrivacy() {
    var on = document.documentElement.hasAttribute('data-privacy');
    document.querySelectorAll('[data-privacy-toggle]').forEach(function (btn) {
      btn.setAttribute('aria-pressed', on ? 'true' : 'false');
    });
  }
  try {
    if (localStorage.getItem(privacyKey) === '1') { document.documentElement.setAttribute('data-privacy', ''); }
  } catch (_) {}
  // page.js 加载后通过 AirOpsPage.register 调用，局部导航换页后同步按钮状态。
  window.AirOpsPrivacySync = syncPrivacy;
  document.addEventListener('click', function (event) {
    if (!event.target.closest('[data-privacy-toggle]')) { return; }
    var on = !document.documentElement.hasAttribute('data-privacy');
    document.documentElement.toggleAttribute('data-privacy', on);
    try { localStorage.setItem(privacyKey, on ? '1' : '0'); } catch (_) {}
    syncPrivacy();
    // 脚本渲染的数字（如概览运行情况图）监听此事件重绘。
    document.dispatchEvent(new CustomEvent('airops:privacy', { detail: { on: on } }));
  });
})();
