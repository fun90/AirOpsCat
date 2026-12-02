(function () {
  var rawData = document.body ? document.body.getAttribute('data-intro') : '';
  var introData = { brand: 'AirOpsCat', shareUrl: location.href, regionCount: 0, regions: [], contactNumber: '', contactQrUrl: '' };
  if (rawData) {
    try {
      introData = JSON.parse(rawData);
    } catch (e) {}
  }

  // 首屏精工套餐档位切换面板
  var tabs = Array.prototype.slice.call(document.querySelectorAll('[data-plan-tab]'));
  var panels = Array.prototype.slice.call(document.querySelectorAll('[data-plan-panel]'));
  function activateTab(key, moveFocus) {
    tabs.forEach(function (tab) {
      var active = tab.getAttribute('data-plan-tab') === key;
      tab.setAttribute('aria-selected', active ? 'true' : 'false');
      tab.tabIndex = active ? 0 : -1;
      if (active && moveFocus) tab.focus();
    });
    panels.forEach(function (panel) {
      panel.hidden = panel.getAttribute('data-plan-panel') !== key;
    });
  }
  tabs.forEach(function (tab, idx) {
    tab.addEventListener('click', function () {
      activateTab(tab.getAttribute('data-plan-tab'), false);
    });
    tab.addEventListener('keydown', function (e) {
      if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return;
      e.preventDefault();
      var nextIdx = e.key === 'ArrowRight' ? (idx + 1) % tabs.length : (idx - 1 + tabs.length) % tabs.length;
      activateTab(tabs[nextIdx].getAttribute('data-plan-tab'), true);
    });
  });

  var toastEl = document.getElementById('intro-toast');
  var toastTimer = null;
  function showToast(msg) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.classList.add('intro-toast-show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      toastEl.classList.remove('intro-toast-show');
    }, 2200);
  }

  function copyText(text) {
    if (navigator.clipboard && window.isSecureContext) {
      return navigator.clipboard.writeText(text);
    }
    return new Promise(function (resolve, reject) {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed';
      ta.style.opacity = '0';
      document.body.appendChild(ta);
      ta.select();
      try {
        if (document.execCommand('copy')) {
          resolve();
        } else {
          reject(new Error('copy failed'));
        }
      } catch (err) {
        reject(err);
      } finally {
        ta.remove();
      }
    });
  }

  document.addEventListener('click', function (e) {
    var copyBtn = e.target.closest('[data-intro-copy]');
    if (copyBtn) {
      var target = copyBtn.getAttribute('data-intro-copy') || introData.shareUrl || location.href;
      var customMsg = copyBtn.getAttribute('data-intro-copy-msg');
      copyText(target).then(function () {
        showToast(customMsg || '已复制分享链接，可直接转发给客户');
      }).catch(function () {
        showToast(customMsg ? '复制失败，请手动长按复制' : '复制失败，请长按地址栏手动复制');
      });
      return;
    }

    if (e.target.closest('[data-intro-poster]')) {
      openPosterModal();
      return;
    }

    if (e.target.closest('[data-poster-close]')) {
      closePosterModal();
    }
  });

  var modal = document.getElementById('intro-poster-modal');
  var statusEl = modal ? modal.querySelector('[data-poster-status]') : null;
  var stageEl = modal ? modal.querySelector('[data-poster-image]') : null;
  var hintEl = modal ? modal.querySelector('[data-poster-hint]') : null;
  var shareEl = modal ? modal.querySelector('[data-poster-share]') : null;

  var shareData = null;
  var currentObjectURL = '';
  var posterGeneration = 0;

  if (modal) {
    modal.addEventListener('click', function (e) {
      if (e.target === modal) {
        closePosterModal();
      }
    });
  }

  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && modal && !modal.hidden) {
      closePosterModal();
    }
  });

  if (shareEl) {
    shareEl.addEventListener('click', async function () {
      if (!shareData) return;
      var generation = posterGeneration;
      try {
        await navigator.share(shareData);
      } catch (error) {
        if (error.name !== 'AbortError' && generation === posterGeneration && hintEl) {
          hintEl.textContent = '分享失败，请重试。';
        }
      }
    });
  }

  function revokeURL() {
    if (currentObjectURL) {
      URL.revokeObjectURL(currentObjectURL);
      currentObjectURL = '';
    }
  }

  function clearPosterStage() {
    if (!stageEl) return;
    stageEl.textContent = '';
    stageEl.hidden = true;
  }

  function closePosterModal() {
    if (!modal) return;
    modal.hidden = true;
    posterGeneration++;
    revokeURL();
    clearPosterStage();
    shareData = null;
  }

  function openPosterModal() {
    if (!modal) return;
    var generation = ++posterGeneration;
    modal.hidden = false;
    revokeURL();
    clearPosterStage();
    shareData = null;
    if (statusEl) {
      statusEl.hidden = false;
      statusEl.textContent = '正在生成宣传海报…';
    }
    if (hintEl) hintEl.hidden = true;
    if (shareEl) shareEl.hidden = true;

    renderPoster().then(function (result) {
      if (generation !== posterGeneration) {
        if (result.blob) URL.revokeObjectURL(result.url);
        return;
      }
      currentObjectURL = result.blob ? result.url : '';
      if (stageEl) {
        var img = document.createElement('img');
        img.className = 'intro-poster-img';
        img.alt = (introData.brand || 'AirOpsCat') + ' 产品截图';
        img.src = result.url;
        stageEl.textContent = '';
        stageEl.appendChild(img);
        stageEl.hidden = false;
      }
      if (statusEl) statusEl.hidden = true;
      if (shareEl && result.blob && navigator.share && navigator.canShare) {
        try {
          var file = new File([result.blob], 'AirOpsCat-产品介绍.png', { type: result.blob.type });
          var data = {
            title: (introData.brand || 'AirOpsCat') + ' 全球高速网络服务',
            text: '高速专线直连 · 多端同时在线 · 月付 ¥45 / 年付 ¥399（500GB/月）',
            files: [file]
          };
          if (navigator.canShare(data)) shareData = data;
        } catch (error) {
          // 部分浏览器不支持文件分享，仍可预览海报。
        }
        shareEl.hidden = !shareData;
      }
      if (hintEl) {
        hintEl.textContent = shareData ? '可从系统分享菜单选择微信。' : '当前浏览器环境不支持分享图片。';
        hintEl.hidden = false;
      }
    }).catch(function () {
      if (generation === posterGeneration && statusEl) {
        statusEl.hidden = false;
        statusEl.textContent = '截图生成失败，请重试';
      }
    });
  }

  function roundRectPath(ctx, x, y, w, h, r) {
    var rad = Math.min(r, w / 2, h / 2);
    ctx.beginPath();
    ctx.moveTo(x + rad, y);
    ctx.arcTo(x + w, y, x + w, y + h, rad);
    ctx.arcTo(x + w, y + h, x, y + h, rad);
    ctx.arcTo(x, y + h, x, y, rad);
    ctx.arcTo(x, y, x + w, y, rad);
    ctx.closePath();
  }

  function fillRoundRect(ctx, x, y, w, h, r, fill, stroke, lineWidth) {
    roundRectPath(ctx, x, y, w, h, r);
    if (fill) {
      ctx.fillStyle = fill;
      ctx.fill();
    }
    if (stroke) {
      ctx.strokeStyle = stroke;
      ctx.lineWidth = lineWidth || 1;
      ctx.stroke();
    }
  }

  function createGrainPattern(ctx) {
    var tile = document.createElement('canvas');
    tile.width = 160;
    tile.height = 160;
    var tctx = tile.getContext('2d');
    var img = tctx.createImageData(160, 160);
    var d = img.data;
    var seed = 4242;
    for (var i = 0; i < d.length; i += 4) {
      seed = (seed * 16807) % 2147483647;
      var v = (seed % 255) / 255;
      if (v > 0.65) {
        d[i] = 237;
        d[i + 1] = 233;
        d[i + 2] = 225;
        d[i + 3] = Math.round((v - 0.65) * 32);
      } else {
        d[i + 3] = 0;
      }
    }
    tctx.putImageData(img, 0, 0);
    return ctx.createPattern(tile, 'repeat');
  }

  function fillMachinedPanel(ctx, grainPattern, palette, x, y, w, h, r) {
    var grad = ctx.createLinearGradient(0, y, 0, y + h);
    grad.addColorStop(0, palette.panelTop);
    grad.addColorStop(1, palette.panelBottom);
    fillRoundRect(ctx, x, y, w, h, r, grad, palette.panelBorder, 1);
    ctx.save();
    roundRectPath(ctx, x, y, w, h, r);
    ctx.clip();
    if (grainPattern) {
      ctx.fillStyle = grainPattern;
      ctx.fillRect(x, y, w, h);
    }
    ctx.fillStyle = palette.edgeLight;
    ctx.fillRect(x, y, w, 1.5);
    ctx.restore();
  }

  function drawRule(ctx, x, y, w, color) {
    ctx.fillStyle = color;
    ctx.fillRect(x, y, w, 1);
  }

  function drawWrappedText(ctx, text, x, y, maxWidth, lineHeight) {
    var chars = Array.from(String(text || ''));
    var line = '';
    var curY = y;
    for (var i = 0; i < chars.length; i++) {
      var test = line + chars[i];
      if (ctx.measureText(test).width > maxWidth && line !== '') {
        ctx.fillText(line, x, curY);
        line = chars[i];
        curY += lineHeight;
      } else {
        line = test;
      }
    }
    if (line) {
      ctx.fillText(line, x, curY);
      curY += lineHeight;
    }
    return curY;
  }

  function loadImage(src, useCrossOrigin) {
    if (!src) return Promise.resolve(null);
    return new Promise(function (resolve) {
      var img = new Image();
      if (useCrossOrigin && src.charAt(0) !== '/') {
        img.crossOrigin = 'anonymous';
      }
      img.onload = function () { resolve(img); };
      img.onerror = function () { resolve(null); };
      img.src = src;
    });
  }

  function renderPoster() {
    return Promise.all([
      loadImage('/static/img/logo-light.png', false),
      loadImage(introData.contactQrUrl || '', true)
    ]).then(function (loaded) {
      var logo = loaded[0];
      var contactQR = loaded[1];
      var contactNumber = String(introData.contactNumber || '').trim();
      var regions = Array.isArray(introData.regions) ? introData.regions : [];
      var shownRegions = regions.slice(0, 10);
      var regionRows = shownRegions.length > 0 ? Math.ceil(shownRegions.length / 2) : 1;
      var regionRowH = 64;
      var regionListH = shownRegions.length > 0 ? regionRows * regionRowH : 74;

      var ctaH = 196;
      if (contactQR) {
        ctaH = 264;
      } else if (contactNumber) {
        ctaH = 216;
      }

      var W = 1080;
      var pad = 72;
      var innerW = W - pad * 2;
      var H = 1480 + regionListH + ctaH;

      var palette = {
        paper: '#040810',
        horizon: '#101b29',
        bed: '#02050c',
        ink: '#ede9e1',
        ink2: '#bdc5cf',
        muted: '#9ca5b1',
        rule: '#202730',
        accent: '#edb980',
        accentFade: 'rgba(237, 185, 128, 0)',
        accentSoft: 'rgba(237, 185, 128, 0.14)',
        accentBorder: 'rgba(237, 185, 128, 0.36)',
        well: '#ede9e1',
        panelTop: '#080e18',
        panelBottom: '#0f151f',
        panelBorder: null,
        edgeLight: 'rgba(237, 233, 225, 0.14)'
      };

      var canvas = document.createElement('canvas');
      canvas.width = W;
      canvas.height = H;
      var ctx = canvas.getContext('2d');
      var displayFont = '"Instrument Sans", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
      var bodyFont = '"Figtree", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", sans-serif';
      var grainPattern = createGrainPattern(ctx);

      // 深蓝黑夜底
      ctx.fillStyle = palette.paper;
      ctx.fillRect(0, 0, W, H);

      // 首屏夜色地平线微渐变（同色相蓝黑）
      var sky = ctx.createLinearGradient(0, 0, 0, 440);
      sky.addColorStop(0, palette.paper);
      sky.addColorStop(0.75, palette.horizon);
      sky.addColorStop(1, palette.paper);
      ctx.fillStyle = sky;
      ctx.fillRect(0, 0, W, 440);

      var y = 68;

      // 1. 顶栏（裁切云猫反白标志 + AirOpsCat）
      if (logo && logo.naturalWidth && logo.naturalHeight) {
        var cropY = Math.round(logo.naturalHeight * 0.13);
        var cropH = Math.round(logo.naturalHeight * 0.5);
        var markH = 30;
        var markW = Math.round((logo.naturalWidth / cropH) * markH);
        var off = document.createElement('canvas');
        off.width = markW * 2;
        off.height = markH * 2;
        var offCtx = off.getContext('2d');
        offCtx.drawImage(logo, 0, cropY, logo.naturalWidth, cropH, 0, 0, off.width, off.height);
        offCtx.globalCompositeOperation = 'source-in';
        offCtx.fillStyle = palette.ink;
        offCtx.fillRect(0, 0, off.width, off.height);
        ctx.drawImage(off, pad, y, markW, markH);
        ctx.fillStyle = palette.ink;
        ctx.font = '500 28px ' + displayFont;
        ctx.fillText(introData.brand || 'AirOpsCat', pad + markW + 12, y + 25);
      } else {
        ctx.fillStyle = palette.ink;
        ctx.font = '500 30px ' + displayFont;
        ctx.fillText(introData.brand || 'AirOpsCat', pad, y + 25);
      }

      ctx.fillStyle = palette.muted;
      ctx.font = '500 20px ' + bodyFont;
      var topTag = '全球高速专线';
      ctx.fillText(topTag, W - pad - ctx.measureText(topTag).width, y + 24);

      y += 62;
      drawRule(ctx, pad, y, innerW, palette.rule);

      // 2. 静谧大标题与说明
      y += 76;
      ctx.fillStyle = palette.ink;
      ctx.font = '400 64px ' + displayFont;
      ctx.fillText('全球高速专线，', pad, y);
      y += 80;
      ctx.fillText('晚高峰 4K 秒开', pad, y);

      y += 50;
      ctx.fillStyle = palette.muted;
      ctx.font = '400 24px ' + bodyFont;
      y = drawWrappedText(ctx, '每月 500 GB 高速流量，多端同时在线，流媒体与 AI 全解锁，30 秒一键导入。', pad, y, innerW, 38);

      // 低调夜窗地平线微光条
      y += 18;
      var hGrad = ctx.createLinearGradient(pad, y, pad + 220, y);
      hGrad.addColorStop(0, palette.accent);
      hGrad.addColorStop(1, palette.accentFade);
      ctx.fillStyle = hGrad;
      ctx.fillRect(pad, y, 220, 2);

      y += 42;

      // 3. 精工包年主推面板
      var featH = 316;
      fillMachinedPanel(ctx, grainPattern, palette, pad, y, innerW, featH, 20);

      var leftColW = 350;
      ctx.fillStyle = palette.rule;
      ctx.fillRect(pad + leftColW, y + 36, 1, featH - 72);

      ctx.fillStyle = palette.ink;
      ctx.font = '400 26px ' + displayFont;
      ctx.fillText('包年套餐', pad + 36, y + 66);

      fillRoundRect(ctx, pad + 36, y + 86, 178, 34, 17, palette.accentSoft, palette.accentBorder, 1);
      ctx.fillStyle = palette.accent;
      ctx.font = '500 17px ' + bodyFont;
      ctx.fillText('主推，立省 ¥141', pad + 54, y + 109);

      ctx.fillStyle = palette.accent;
      ctx.font = '400 76px ' + displayFont;
      ctx.fillText('¥399', pad + 36, y + 206);
      var annW = ctx.measureText('¥399').width;
      ctx.fillStyle = palette.muted;
      ctx.font = '400 22px ' + bodyFont;
      ctx.fillText('/ 年', pad + 46 + annW, y + 202);

      ctx.fillStyle = palette.ink2;
      ctx.font = '400 20px ' + bodyFont;
      ctx.fillText('折合 ¥33.25 / 月，每月 500 GB', pad + 36, y + 260);

      var detailX = pad + leftColW + 40;
      var detailW = innerW - leftColW - 76;
      var feats = [
        '每月重置 500 GB 高速流量，全球直连',
        '流媒体与 AI 全解锁，全平台多端同时在线',
        '全年免续费省心用，专属优先响应'
      ];
      drawRule(ctx, detailX, y + 48, detailW, palette.rule);
      for (var f = 0; f < feats.length; f++) {
        var rowY = y + 48 + f * 74;
        ctx.fillStyle = palette.accent;
        ctx.font = '500 21px ' + bodyFont;
        ctx.fillText('✓', detailX, rowY + 46);
        ctx.fillStyle = palette.ink;
        ctx.font = '400 22px ' + bodyFont;
        ctx.fillText(feats[f], detailX + 32, rowY + 46);
        drawRule(ctx, detailX, rowY + 74, detailW, palette.rule);
      }

      y += featH + 32;

      // 4. 开放式双列细线（包月 / 定制）
      var secH = 224;
      drawRule(ctx, pad, y, innerW, palette.rule);
      drawRule(ctx, pad, y + secH, innerW, palette.rule);
      ctx.fillStyle = palette.rule;
      ctx.fillRect(pad + innerW / 2, y, 1, secH);

      var secPlans = [
        {
          x: pad,
          name: '包月套餐',
          badge: '灵活按月',
          price: '¥45',
          unit: '/ 月',
          line1: '每月 500 GB 高速流量，全球直连',
          line2: '流媒体与 AI 全解锁，全平台多端同时在线'
        },
        {
          x: pad + innerW / 2 + 40,
          name: '定制套餐',
          badge: '独享资源',
          price: '¥119',
          unit: '/ 月起',
          line1: '独享 IP 与晚高峰专属带宽',
          line2: '地区 / 流量 / 协议按需定制'
        }
      ];

      for (var sp = 0; sp < secPlans.length; sp++) {
        var p = secPlans[sp];
        ctx.fillStyle = palette.ink;
        ctx.font = '400 25px ' + displayFont;
        ctx.fillText(p.name, p.x, y + 48);

        ctx.fillStyle = palette.ink;
        ctx.font = '400 50px ' + displayFont;
        ctx.fillText(p.price, p.x, y + 114);
        var pw = ctx.measureText(p.price).width;
        ctx.fillStyle = palette.muted;
        ctx.font = '400 20px ' + bodyFont;
        ctx.fillText(p.unit, p.x + pw + 10, y + 111);

        ctx.fillStyle = palette.ink2;
        ctx.font = '400 19px ' + bodyFont;
        ctx.fillText(p.line1, p.x, y + 162);
        ctx.fillStyle = palette.muted;
        ctx.fillText(p.line2, p.x, y + 194);
      }

      y += secH + 54;

      // 5. 服务地区双列细线名录
      ctx.fillStyle = palette.ink;
      ctx.font = '400 32px ' + displayFont;
      var regTitle = shownRegions.length > 0
        ? '当前服务地区（' + (introData.regionCount || shownRegions.length) + '）'
        : '当前服务地区';
      ctx.fillText(regTitle, pad, y);
      ctx.fillStyle = palette.muted;
      ctx.font = '400 19px ' + bodyFont;
      var syncStr = '随在线节点实时同步';
      ctx.fillText(syncStr, W - pad - ctx.measureText(syncStr).width, y);

      y += 26;
      drawRule(ctx, pad, y, innerW, palette.rule);

      if (shownRegions.length > 0) {
        var colGap = 48;
        var colW = (innerW - colGap) / 2;
        for (var r = 0; r < shownRegions.length; r++) {
          var reg = shownRegions[r];
          var col = r % 2;
          var row = Math.floor(r / 2);
          var rx = pad + col * (colW + colGap);
          var ry = y + row * regionRowH;

          ctx.fillStyle = palette.ink;
          ctx.font = '400 23px ' + displayFont;
          var cn = String(reg.name || '');
          ctx.fillText(cn, rx, ry + 42);
          var cnW = ctx.measureText(cn).width;

          if (reg.enName) {
            ctx.fillStyle = palette.muted;
            ctx.font = '400 17px ' + bodyFont;
            ctx.fillText(reg.enName, rx + cnW + 10, ry + 42);
          }

          var tagText = String(reg.tag || '高速专线');
          var badgeW = reg.multiLine ? 52 : 0;
          if (reg.multiLine) {
            fillRoundRect(ctx, rx + colW - badgeW, ry + 20, badgeW, 28, 6, palette.accentSoft, palette.accentBorder, 1);
            ctx.fillStyle = palette.accent;
            ctx.font = '500 15px ' + bodyFont;
            ctx.fillText('多线', rx + colW - badgeW + 11, ry + 39);
          }
          ctx.fillStyle = palette.ink2;
          ctx.font = '400 17px ' + bodyFont;
          var tw = ctx.measureText(tagText).width;
          ctx.fillText(tagText, rx + colW - (reg.multiLine ? badgeW + 12 : 0) - tw, ry + 41);

          drawRule(ctx, rx, ry + regionRowH, colW, palette.rule);
        }
        y += regionListH + 40;
      } else {
        ctx.fillStyle = palette.ink2;
        ctx.font = '400 20px ' + bodyFont;
        ctx.fillText('全球多地区专线持续调度中，请联系专属顾问获取最新可用地区。', pad, y + 46);
        drawRule(ctx, pad, y + regionListH, innerW, palette.rule);
        y += regionListH + 40;
      }

      // 6. 全平台一键导入细线行
      ctx.fillStyle = palette.ink;
      ctx.font = '400 25px ' + displayFont;
      ctx.fillText('全平台一键导入', pad, y);
      ctx.fillStyle = palette.muted;
      ctx.font = '400 19px ' + bodyFont;
      var platSummary = 'iOS / macOS / Windows / Android / 软路由（30 秒配置）';
      ctx.fillText(platSummary, W - pad - ctx.measureText(platSummary).width, y);
      y += 26;
      drawRule(ctx, pad, y, innerW, palette.rule);

      y += 42;

      // 7. 底部精工联系开通面板
      fillMachinedPanel(ctx, grainPattern, palette, pad, y, innerW, ctaH, 20);

      var ctaPadX = 36;
      if (contactQR) {
        var qrBox = 184;
        var qrX = pad + innerW - qrBox - ctaPadX;
        var qrY = y + (ctaH - qrBox) / 2;
        fillRoundRect(ctx, qrX, qrY, qrBox, qrBox, 8, palette.well);
        var qrMargin = 12;
        var maxDraw = qrBox - qrMargin * 2;
        var natW = contactQR.naturalWidth || maxDraw;
        var natH = contactQR.naturalHeight || maxDraw;
        var qrScale = Math.min(maxDraw / natW, maxDraw / natH);
        var drawW = natW * qrScale;
        var drawH = natH * qrScale;
        ctx.drawImage(contactQR, qrX + (qrBox - drawW) / 2, qrY + (qrBox - drawH) / 2, drawW, drawH);

        var textMaxW = qrX - (pad + ctaPadX) - 28;
        ctx.fillStyle = palette.ink;
        ctx.font = '400 32px ' + displayFont;
        ctx.fillText('选好套餐，30 秒发订阅即用', pad + ctaPadX, y + 72);

        if (contactNumber) {
          ctx.fillStyle = palette.accent;
          ctx.font = '400 26px ' + displayFont;
          var nextY = drawWrappedText(ctx, '联系号码：' + contactNumber, pad + ctaPadX, y + 126, textMaxW, 34);
          ctx.fillStyle = palette.ink2;
          ctx.font = '400 20px ' + bodyFont;
          drawWrappedText(ctx, '扫码或添加联系号码，立即获取专属订阅链接', pad + ctaPadX, Math.max(nextY + 10, y + 178), textMaxW, 30);
        } else {
          ctx.fillStyle = palette.ink2;
          ctx.font = '400 22px ' + bodyFont;
          drawWrappedText(ctx, '扫码联系开通，立即获取专属订阅链接', pad + ctaPadX, y + 130, textMaxW, 34);
        }
      } else {
        ctx.fillStyle = palette.ink;
        ctx.font = '400 32px ' + displayFont;
        ctx.fillText('选好套餐，30 秒发订阅即用', pad + ctaPadX, y + 76);
        if (contactNumber) {
          ctx.fillStyle = palette.accent;
          ctx.font = '400 26px ' + displayFont;
          ctx.fillText('联系号码：' + contactNumber, pad + ctaPadX, y + 128);
          ctx.fillStyle = palette.ink2;
          ctx.font = '400 20px ' + bodyFont;
          ctx.fillText('添加联系号码即可秒发专属订阅链接，30 秒全设备启用', pad + ctaPadX, y + 172);
        } else {
          ctx.fillStyle = palette.ink2;
          ctx.font = '400 22px ' + bodyFont;
          ctx.fillText('请联系分享本页的专属顾问或推荐人，选定套餐即刻开通', pad + ctaPadX, y + 130);
        }
      }

      return new Promise(function (resolve, reject) {
        if (canvas.toBlob) {
          canvas.toBlob(function (blob) {
            if (!blob) {
              reject(new Error('toBlob empty'));
              return;
            }
            resolve({ blob: blob, url: URL.createObjectURL(blob) });
          }, 'image/png');
        } else {
          var dataURL = canvas.toDataURL('image/png');
          resolve({ blob: null, url: dataURL });
        }
      });
    });
  }
})();
