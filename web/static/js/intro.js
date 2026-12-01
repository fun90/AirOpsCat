(function () {
  var rawData = document.body ? document.body.getAttribute('data-intro') : '';
  var introData = { brand: 'AirOpsCat', shareUrl: location.href, regionCount: 0, regions: [], contactNumber: '', contactQrUrl: '' };
  if (rawData) {
    try {
      introData = JSON.parse(rawData);
    } catch (e) {}
  }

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
  var imgEl = modal ? modal.querySelector('[data-poster-image]') : null;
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

  function closePosterModal() {
    if (!modal) return;
    modal.hidden = true;
    posterGeneration++;
    revokeURL();
    shareData = null;
  }

  function openPosterModal() {
    if (!modal) return;
    var generation = ++posterGeneration;
    modal.hidden = false;
    revokeURL();
    shareData = null;
    if (statusEl) {
      statusEl.hidden = false;
      statusEl.textContent = '正在生成宣传海报…';
    }
    if (imgEl) imgEl.hidden = true;
    if (hintEl) hintEl.hidden = true;
    if (shareEl) shareEl.hidden = true;

    renderPoster().then(function (result) {
      if (generation !== posterGeneration) {
        if (result.blob) URL.revokeObjectURL(result.url);
        return;
      }
      currentObjectURL = result.blob ? result.url : '';
      if (imgEl) {
        imgEl.src = result.url;
        imgEl.hidden = false;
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
        statusEl.textContent = '宣传图生成失败，请重试';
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
      ctx.lineWidth = lineWidth || 1.5;
      ctx.stroke();
    }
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

  function loadLogoImage() {
    return new Promise(function (resolve) {
      var img = new Image();
      img.onload = function () { resolve(img); };
      img.onerror = function () { resolve(null); };
      img.src = '/static/img/logo-light.png';
    });
  }

  function loadContactQRImage(url) {
    if (!url) return Promise.resolve(null);
    return new Promise(function (resolve) {
      var img = new Image();
      if (url.charAt(0) !== '/') {
        img.crossOrigin = 'anonymous';
      }
      img.onload = function () { resolve(img); };
      img.onerror = function () { resolve(null); };
      img.src = url;
    });
  }

  function renderPoster() {
    return Promise.all([
      loadLogoImage(),
      loadContactQRImage(introData.contactQrUrl || '')
    ]).then(function (loaded) {
      var logo = loaded[0];
      var contactQR = loaded[1];
      var contactNumber = String(introData.contactNumber || '').trim();
      var regions = Array.isArray(introData.regions) ? introData.regions : [];
      var shownRegions = regions.slice(0, 10);
      var cols = 2;
      var regionRows = Math.max(1, Math.ceil(shownRegions.length / cols));
      var regionCardH = 96;
      var regionRowGap = 20;
      var regionGridH = shownRegions.length > 0
        ? regionRows * regionCardH + (regionRows - 1) * regionRowGap
        : 100;

      var ctaH = 152;
      if (contactQR) {
        ctaH = 224;
      } else if (contactNumber) {
        ctaH = 172;
      }

      var W = 1080;
      var pad = 76;
      var innerW = W - pad * 2;
      // 动态计算总高度，给每个模块预留充足上下呼吸感
      var H = 1910 + regionGridH + (ctaH - 152);

      var canvas = document.createElement('canvas');
      canvas.width = W;
      canvas.height = H;
      var ctx = canvas.getContext('2d');
      var fontFamily = '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif';

      var bg = ctx.createLinearGradient(0, 0, 0, H);
      bg.addColorStop(0, '#070b14');
      bg.addColorStop(0.5, '#0b1324');
      bg.addColorStop(1, '#060911');
      ctx.fillStyle = bg;
      ctx.fillRect(0, 0, W, H);

      var g1 = ctx.createRadialGradient(180, 140, 20, 180, 140, 520);
      g1.addColorStop(0, 'rgba(56, 189, 248, 0.22)');
      g1.addColorStop(1, 'rgba(56, 189, 248, 0)');
      ctx.fillStyle = g1;
      ctx.fillRect(0, 0, W, 760);

      var g2 = ctx.createRadialGradient(900, 320, 20, 900, 320, 480);
      g2.addColorStop(0, 'rgba(245, 158, 11, 0.15)');
      g2.addColorStop(1, 'rgba(245, 158, 11, 0)');
      ctx.fillStyle = g2;
      ctx.fillRect(0, 0, W, 860);

      var y = 76;

      if (logo) {
        var logoH = 50;
        var logoW = logo.naturalWidth ? (logo.naturalWidth / logo.naturalHeight) * logoH : 50;
        var off = document.createElement('canvas');
        off.width = Math.ceil(logoW * 2);
        off.height = Math.ceil(logoH * 2);
        var offCtx = off.getContext('2d');
        offCtx.drawImage(logo, 0, 0, off.width, off.height);
        offCtx.globalCompositeOperation = 'source-in';
        offCtx.fillStyle = '#f8fafc';
        offCtx.fillRect(0, 0, off.width, off.height);
        ctx.drawImage(off, pad, y, logoW, logoH);
        ctx.fillStyle = '#f8fafc';
        ctx.font = '700 32px ' + fontFamily;
        ctx.fillText(introData.brand || 'AirOpsCat', pad + logoW + 16, y + 36);
      } else {
        ctx.fillStyle = '#f8fafc';
        ctx.font = '800 34px ' + fontFamily;
        ctx.fillText(introData.brand || 'AirOpsCat', pad, y + 36);
      }

      fillRoundRect(ctx, W - pad - 248, y + 4, 248, 42, 21, 'rgba(56, 189, 248, 0.14)', 'rgba(56, 189, 248, 0.42)');
      ctx.fillStyle = '#bae6fd';
      ctx.font = '600 20px ' + fontFamily;
      ctx.fillText('全球高速专线 · 智能巡检', W - pad - 228, y + 32);

      y += 126;
      ctx.fillStyle = '#ffffff';
      ctx.font = '800 58px ' + fontFamily;
      ctx.fillText('毫秒级全球直连', pad, y);
      y += 76;
      var titleGrad = ctx.createLinearGradient(pad, y - 50, pad + 720, y);
      titleGrad.addColorStop(0, '#38bdf8');
      titleGrad.addColorStop(0.55, '#a5b4fc');
      titleGrad.addColorStop(1, '#fbbf24');
      ctx.fillStyle = titleGrad;
      ctx.fillText('晚高峰 4K/8K 丝滑秒开', pad, y);

      y += 56;
      ctx.fillStyle = '#cbd5e1';
      ctx.font = '500 25px ' + fontFamily;
      y = drawWrappedText(ctx, '多线 BGP + 新一代高速协议，4K 流媒体与 AI 工具全天候满速畅行。', pad, y, innerW, 40);

      y += 32;
      var pills = ['500 GB / 月大流量', '多端同时在线', '全平台一键订阅', '智能自愈不断流'];
      var pillGap = 24;
      var pillW = (innerW - pillGap) / 2;
      for (var p = 0; p < pills.length; p++) {
        var px = pad + (p % 2) * (pillW + pillGap);
        var py = y + Math.floor(p / 2) * 82;
        fillRoundRect(ctx, px, py, pillW, 64, 16, 'rgba(18, 28, 51, 0.88)', 'rgba(148, 163, 184, 0.22)');
        ctx.fillStyle = '#38bdf8';
        ctx.font = '700 22px ' + fontFamily;
        ctx.fillText('✦', px + 24, py + 40);
        ctx.fillStyle = '#f1f5f9';
        ctx.font = '600 24px ' + fontFamily;
        ctx.fillText(pills[p], px + 58, py + 40);
      }

      y += 164 + 62;
      ctx.fillStyle = '#38bdf8';
      ctx.font = '700 22px ' + fontFamily;
      ctx.fillText('实时服务地区', pad, y);
      ctx.fillStyle = '#f8fafc';
      ctx.font = '800 34px ' + fontFamily;
      var regionHeadline = shownRegions.length > 0
        ? '已覆盖 ' + (introData.regionCount || shownRegions.length) + ' 个热门地区'
        : '全球多地区专线调度';
      ctx.fillText(regionHeadline, pad, y + 48);

      y += 86;
      if (shownRegions.length > 0) {
        var cardGap = 24;
        var cardW = (innerW - cardGap * (cols - 1)) / cols;
        for (var i = 0; i < shownRegions.length; i++) {
          var reg = shownRegions[i];
          var rx = pad + (i % cols) * (cardW + cardGap);
          var ry = y + Math.floor(i / cols) * (regionCardH + regionRowGap);
          fillRoundRect(ctx, rx, ry, cardW, regionCardH, 16, 'rgba(13, 20, 36, 0.94)', 'rgba(148, 163, 184, 0.2)');

          ctx.font = '36px ' + fontFamily;
          ctx.fillText(reg.flag || '🌐', rx + 24, ry + 59);

          ctx.fillStyle = '#f8fafc';
          ctx.font = '700 27px ' + fontFamily;
          ctx.fillText(reg.name || '', rx + 78, ry + 48);

          ctx.fillStyle = '#94a3b8';
          ctx.font = '500 18px ' + fontFamily;
          ctx.fillText(reg.area || '全球节点', rx + 78, ry + 76);

          var tagText = reg.tag || '高速专线';
          ctx.font = '600 18px ' + fontFamily;
          var tagW = Math.ceil(ctx.measureText(tagText).width) + 28;
          var tagX = rx + cardW - tagW - 20;
          fillRoundRect(ctx, tagX, ry + 31, tagW, 34, 17, 'rgba(56, 189, 248, 0.14)', 'rgba(56, 189, 248, 0.35)');
          ctx.fillStyle = '#bae6fd';
          ctx.fillText(tagText, tagX + 14, ry + 54);
        }
        y += regionGridH + 68;
      } else {
        fillRoundRect(ctx, pad, y, innerW, 100, 16, 'rgba(13, 20, 36, 0.94)', 'rgba(148, 163, 184, 0.2)');
        ctx.fillStyle = '#cbd5e1';
        ctx.font = '600 24px ' + fontFamily;
        ctx.fillText('全球多地区高速专线持续在线护航', pad + 28, y + 58);
        y += 168;
      }

      ctx.fillStyle = '#f59e0b';
      ctx.font = '700 22px ' + fontFamily;
      ctx.fillText('超值套餐方案', pad, y);
      ctx.fillStyle = '#f8fafc';
      ctx.font = '800 34px ' + fontFamily;
      ctx.fillText('全节点不限速 · 每月 500 GB', pad, y + 48);
      y += 86;

      var planGap = 28;
      var planW = (innerW - planGap) / 2;
      var planH = 350;

      // 月付卡片
      fillRoundRect(ctx, pad, y, planW, planH, 22, 'rgba(18, 28, 51, 0.92)', 'rgba(148, 163, 184, 0.26)');
      ctx.fillStyle = '#f8fafc';
      ctx.font = '800 30px ' + fontFamily;
      ctx.fillText('包月套餐', pad + 32, y + 58);

      ctx.fillStyle = '#38bdf8';
      ctx.font = '800 66px ' + fontFamily;
      var p1Text = '¥45';
      var p1W = ctx.measureText(p1Text).width;
      ctx.fillText(p1Text, pad + 32, y + 148);
      ctx.fillStyle = '#94a3b8';
      ctx.font = '600 24px ' + fontFamily;
      ctx.fillText('/ 月', pad + 32 + p1W + 12, y + 146);

      ctx.fillStyle = '#e2e8f0';
      ctx.font = '500 23px ' + fontFamily;
      ctx.fillText('✓  每月 500 GB 高速流量', pad + 32, y + 214);
      ctx.fillText('✓  全地区节点 + 多端在线', pad + 32, y + 258);
      ctx.fillText('✓  灵活按月续费无绑定', pad + 32, y + 302);

      // 年付卡片
      var p2x = pad + planW + planGap;
      fillRoundRect(ctx, p2x, y, planW, planH, 22, 'rgba(28, 34, 58, 0.96)', 'rgba(245, 158, 11, 0.72)', 2);
      fillRoundRect(ctx, p2x + planW - 196, y + 26, 168, 38, 19, 'rgba(245, 158, 11, 0.22)');
      ctx.fillStyle = '#fcd34d';
      ctx.font = '700 18px ' + fontFamily;
      ctx.fillText('主推 · 立省 ¥141', p2x + planW - 180, y + 51);

      ctx.fillStyle = '#f8fafc';
      ctx.font = '800 30px ' + fontFamily;
      ctx.fillText('包年套餐', p2x + 32, y + 58);

      ctx.fillStyle = '#fbbf24';
      ctx.font = '800 66px ' + fontFamily;
      var p2Text = '¥399';
      var p2W = ctx.measureText(p2Text).width;
      ctx.fillText(p2Text, p2x + 32, y + 148);
      ctx.fillStyle = '#fde68a';
      ctx.font = '600 24px ' + fontFamily;
      ctx.fillText('/ 年', p2x + 32 + p2W + 12, y + 146);

      ctx.fillStyle = '#fef3c7';
      ctx.font = '500 23px ' + fontFamily;
      ctx.fillText('✓  折合 ¥33.25/月 · 500GB/月', p2x + 32, y + 214);
      ctx.fillText('✓  全地区开放 · 多端同时在线', p2x + 32, y + 258);
      ctx.fillText('✓  全年省心 · 专属优先响应', p2x + 32, y + 302);

      y += planH + 48;
      // 定制套餐横幅
      fillRoundRect(ctx, pad, y, innerW, 148, 20, 'rgba(18, 28, 51, 0.94)', 'rgba(56, 189, 248, 0.42)', 1.5);
      ctx.fillStyle = '#f8fafc';
      ctx.font = '800 28px ' + fontFamily;
      ctx.fillText('定制套餐 · 专属资源按需配置', pad + 32, y + 54);
      ctx.fillStyle = '#38bdf8';
      ctx.font = '800 32px ' + fontFamily;
      var customPriceText = '¥119/月起';
      var customPriceW = ctx.measureText(customPriceText).width;
      ctx.fillText(customPriceText, pad + innerW - customPriceW - 32, y + 56);
      ctx.fillStyle = '#cbd5e1';
      ctx.font = '500 22px ' + fontFamily;
      ctx.fillText('独享 IP · 独享线路 · 指定地区 / 流量 / 分流规则与协议按需定制', pad + 32, y + 104);

      y += 148 + 40;
      fillRoundRect(ctx, pad, y, innerW, 152, 20, 'rgba(13, 20, 36, 0.94)', 'rgba(56, 189, 248, 0.28)');
      ctx.fillStyle = '#7dd3fc';
      ctx.font = '700 25px ' + fontFamily;
      ctx.fillText('全平台一键订阅 · 多端同时在线', pad + 32, y + 56);
      ctx.fillStyle = '#cbd5e1';
      ctx.font = '500 22px ' + fontFamily;
      ctx.fillText('iOS / macOS / Windows / Android / 软路由一键导入', pad + 32, y + 106);

      y += 152 + 40;
      fillRoundRect(ctx, pad, y, innerW, ctaH, 22, 'rgba(56, 189, 248, 0.14)', 'rgba(56, 189, 248, 0.45)');
      if (contactQR) {
        var qrBoxSize = 168;
        var qrBoxX = pad + innerW - qrBoxSize - 28;
        var qrBoxY = y + (ctaH - qrBoxSize) / 2;
        fillRoundRect(ctx, qrBoxX, qrBoxY, qrBoxSize, qrBoxSize, 16, '#ffffff');
        var qrPad = 12;
        var maxDraw = qrBoxSize - qrPad * 2;
        var natW = contactQR.naturalWidth || maxDraw;
        var natH = contactQR.naturalHeight || maxDraw;
        var scale = Math.min(maxDraw / natW, maxDraw / natH);
        var drawW = natW * scale;
        var drawH = natH * scale;
        ctx.drawImage(contactQR, qrBoxX + (qrBoxSize - drawW) / 2, qrBoxY + (qrBoxSize - drawH) / 2, drawW, drawH);

        var textMaxW = qrBoxX - (pad + 32) - 24;
        ctx.fillStyle = '#ffffff';
        ctx.font = '800 31px ' + fontFamily;
        ctx.fillText(contactNumber ? '扫码或添加联系开通' : '立即扫码联系开通', pad + 32, y + 60);
        if (contactNumber) {
          ctx.fillStyle = '#38bdf8';
          ctx.font = '700 26px ' + fontFamily;
          var nextY = drawWrappedText(ctx, '联系号码：' + contactNumber, pad + 32, y + 108, textMaxW, 34);
          ctx.fillStyle = '#bae6fd';
          ctx.font = '500 21px ' + fontFamily;
          drawWrappedText(ctx, (introData.brand || 'AirOpsCat') + ' · 获取专属订阅链接，30 秒全设备畅游', pad + 32, Math.max(nextY + 8, y + 154), textMaxW, 30);
        } else {
          ctx.fillStyle = '#bae6fd';
          ctx.font = '500 22px ' + fontFamily;
          drawWrappedText(ctx, (introData.brand || 'AirOpsCat') + ' · 获取专属订阅链接，30 秒全设备畅游', pad + 32, y + 112, textMaxW, 32);
        }
      } else if (contactNumber) {
        ctx.fillStyle = '#ffffff';
        ctx.font = '800 31px ' + fontFamily;
        ctx.fillText('立即联系专属顾问 / 推荐人开通', pad + 32, y + 54);
        ctx.fillStyle = '#38bdf8';
        ctx.font = '700 26px ' + fontFamily;
        ctx.fillText('联系号码：' + contactNumber, pad + 32, y + 98);
        ctx.fillStyle = '#bae6fd';
        ctx.font = '500 21px ' + fontFamily;
        ctx.fillText((introData.brand || 'AirOpsCat') + ' · 获取专属订阅链接，30 秒全设备畅游', pad + 32, y + 138);
      } else {
        ctx.fillStyle = '#ffffff';
        ctx.font = '800 31px ' + fontFamily;
        ctx.fillText('立即联系专属顾问 / 推荐人开通', pad + 32, y + 60);
        ctx.fillStyle = '#bae6fd';
        ctx.font = '500 22px ' + fontFamily;
        ctx.fillText((introData.brand || 'AirOpsCat') + ' · 获取专属订阅链接，30 秒全设备畅游', pad + 32, y + 108);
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
