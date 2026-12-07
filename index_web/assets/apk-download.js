/**
 * 首页：主按钮固定走同源 /download/android（服务端 302 到最新 APK）。
 * 版本号从 /api/v1/public/android/latest 拉取展示。
 */
(function () {
  var DOWNLOAD = '/download/android';
  var DIRECT = '/download/android?direct=1';
  var META = '/api/v1/public/android/latest';

  function applyPrimary(nodes, version) {
    nodes.forEach(function (el) {
      if (!el) return;
      el.href = DOWNLOAD;
      el.setAttribute('download', '');
      el.removeAttribute('target');
      el.removeAttribute('rel');
      if (el.dataset.labelMode === 'short') {
        el.textContent = version ? '下载 App v' + version : '下载监控 App';
      } else if (el.dataset.labelMode === 'nav') {
        el.textContent = version ? 'App v' + version : '下载 App';
      } else {
        var label = el.querySelector('[data-apk-label]');
        if (label) {
          label.textContent = version ? '下载监控 App v' + version : '下载监控 App';
        }
      }
    });
  }

  function applyDirect(nodes) {
    nodes.forEach(function (el) {
      if (!el) return;
      el.hidden = false;
      el.href = DIRECT;
      el.setAttribute('download', '');
      el.removeAttribute('target');
      el.removeAttribute('rel');
    });
  }

  function boot() {
    var primaryNodes = Array.prototype.slice.call(document.querySelectorAll('[data-apk-primary]'));
    var directNodes = Array.prototype.slice.call(document.querySelectorAll('[data-apk-direct]'));
    if (!primaryNodes.length) return;

    applyPrimary(primaryNodes, null);
    applyDirect(directNodes);

    fetch(META, { cache: 'no-store' })
      .then(function (r) {
        if (!r.ok) throw new Error('meta');
        return r.json();
      })
      .then(function (data) {
        var version = (data && data.version_name ? String(data.version_name) : '').trim();
        applyPrimary(primaryNodes, version || null);
      })
      .catch(function () {
        /* 元数据失败不影响下载入口 */
      });
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', boot);
  } else {
    boot();
  }
})();
