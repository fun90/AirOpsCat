import { Modal } from '/static/js/coss-ui.js?v=5';

function roundRectPath(ctx, x, y, width, height, radius) {
  const r = Math.min(radius, width / 2, height / 2);
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.lineTo(x + width - r, y);
  ctx.arcTo(x + width, y, x + width, y + r, r);
  ctx.lineTo(x + width, y + height - r);
  ctx.arcTo(x + width, y + height, x + width - r, y + height, r);
  ctx.lineTo(x + r, y + height);
  ctx.arcTo(x, y + height, x, y + height - r, r);
  ctx.lineTo(x, y + r);
  ctx.arcTo(x, y, x + r, y, r);
  ctx.closePath();
}

function fitText(ctx, text, maxWidth, fontSizes, weight, family) {
  const value = String(text ?? '');
  for (const size of fontSizes) {
    ctx.font = `${weight} ${size}px ${family}`;
    if (ctx.measureText(value).width <= maxWidth) {
      return { text: value, font: ctx.font };
    }
  }
  const minSize = fontSizes[fontSizes.length - 1];
  ctx.font = `${weight} ${minSize}px ${family}`;
  const chars = [...value];
  while (chars.length > 1 && ctx.measureText(`${chars.join('')}…`).width > maxWidth) {
    chars.pop();
  }
  return { text: chars.length ? `${chars.join('')}…` : value, font: ctx.font };
}

function drawCalendarIcon(ctx, x, y) {
  ctx.save();
  ctx.strokeStyle = '#71717A';
  ctx.lineWidth = 2.1;
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';
  roundRectPath(ctx, x + 2.5, y + 4, 17, 15.5, 3);
  ctx.stroke();
  ctx.beginPath();
  ctx.moveTo(x + 7.5, y + 2);
  ctx.lineTo(x + 7.5, y + 6);
  ctx.moveTo(x + 14.5, y + 2);
  ctx.lineTo(x + 14.5, y + 6);
  ctx.moveTo(x + 2.5, y + 9.5);
  ctx.lineTo(x + 19.5, y + 9.5);
  ctx.stroke();
  ctx.restore();
}

function receiptPNG({ remark, date, amount }) {
  const W = 960;
  const hasAmount = Boolean(amount);
  const H = hasAmount ? 548 : 452;
  const pad = 20;
  const innerR = 22;

  const canvas = document.createElement('canvas');
  canvas.width = W;
  canvas.height = H;
  const ctx = canvas.getContext('2d');
  const sans = '"SF Pro Display", "Inter", -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", system-ui, sans-serif';

  // 满铺 coss.com/ui Frame 底色（Zinc-100），避免微信发送压缩时把透明角填白
  ctx.fillStyle = '#F4F4F5';
  ctx.fillRect(0, 0, W, H);

  // Frame Header：成功状态图标 + 标题 + 语义徽章
  roundRectPath(ctx, 32, 36, 40, 40, 12);
  ctx.fillStyle = 'rgba(16, 185, 129, 0.12)';
  ctx.fill();
  ctx.strokeStyle = 'rgba(16, 185, 129, 0.24)';
  ctx.lineWidth = 1.5;
  ctx.stroke();

  ctx.strokeStyle = '#047857';
  ctx.lineWidth = 3;
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';
  ctx.beginPath();
  ctx.moveTo(43.5, 56.5);
  ctx.lineTo(49.5, 62.5);
  ctx.lineTo(61, 50.5);
  ctx.stroke();

  ctx.textAlign = 'left';
  ctx.textBaseline = 'middle';
  ctx.fillStyle = '#18181B';
  ctx.font = `600 30px ${sans}`;
  ctx.fillText('账户续期成功', 88, 57);

  const badgeLabel = '续期凭证';
  ctx.font = `500 22px ${sans}`;
  const badgeTextW = ctx.measureText(badgeLabel).width;
  const badgeW = Math.ceil(badgeTextW + 58);
  const badgeH = 40;
  const badgeX = W - 32 - badgeW;
  const badgeY = 36;
  roundRectPath(ctx, badgeX, badgeY, badgeW, badgeH, 12);
  ctx.fillStyle = 'rgba(16, 185, 129, 0.10)';
  ctx.fill();
  ctx.strokeStyle = 'rgba(16, 185, 129, 0.22)';
  ctx.lineWidth = 1.5;
  ctx.stroke();

  ctx.beginPath();
  ctx.arc(badgeX + 20, badgeY + badgeH / 2, 4.5, 0, Math.PI * 2);
  ctx.fillStyle = '#10B981';
  ctx.fill();

  ctx.fillStyle = '#047857';
  ctx.fillText(badgeLabel, badgeX + 34, badgeY + badgeH / 2 + 1);

  // 内层悬浮 Card
  const cardX = pad;
  const cardY = 108;
  const cardW = W - pad * 2;
  const cardH = H - cardY - pad;

  ctx.save();
  ctx.shadowColor = 'rgba(9, 9, 11, 0.05)';
  ctx.shadowBlur = 10;
  ctx.shadowOffsetY = 2;
  roundRectPath(ctx, cardX, cardY, cardW, cardH, innerR);
  ctx.fillStyle = '#FFFFFF';
  ctx.fill();
  ctx.restore();

  ctx.save();
  roundRectPath(ctx, cardX, cardY, cardW, cardH, innerR);
  ctx.clip();

  // 主体区：焦点到期日期
  drawCalendarIcon(ctx, 56, 151);
  ctx.textBaseline = 'middle';
  ctx.textAlign = 'left';
  ctx.fillStyle = '#71717A';
  ctx.font = `500 24px ${sans}`;
  ctx.fillText('新到期日期', 88, 162);

  const fittedDate = fitText(ctx, date, 840, [80, 68, 56], 700, sans);
  ctx.textBaseline = 'alphabetic';
  ctx.fillStyle = '#18181B';
  ctx.font = fittedDate.font;
  ctx.fillText(fittedDate.text, 56, 266);

  // 底部详情区（coss card-footer 质感）
  const footerY = 334;
  ctx.fillStyle = '#FAFAFA';
  ctx.fillRect(cardX, footerY, cardW, cardY + cardH - footerY);

  ctx.fillStyle = 'rgba(9, 9, 11, 0.08)';
  ctx.fillRect(cardX, footerY, cardW, 1.5);

  function detailRow({ label, value, centerY, valueColor, valueSizes }) {
    ctx.textBaseline = 'middle';
    ctx.textAlign = 'left';
    ctx.fillStyle = '#71717A';
    ctx.font = `500 25px ${sans}`;
    ctx.fillText(label, 56, centerY);

    const fitted = fitText(ctx, value, 632, valueSizes, 600, sans);
    ctx.textAlign = 'right';
    ctx.fillStyle = valueColor;
    ctx.font = fitted.font;
    ctx.fillText(fitted.text, W - 56, centerY);
  }

  if (hasAmount) {
    detailRow({
      label: '账户备注',
      value: remark,
      centerY: 382.5,
      valueColor: '#18181B',
      valueSizes: [28, 24, 22]
    });
    ctx.fillStyle = 'rgba(9, 9, 11, 0.06)';
    ctx.fillRect(56, 431, W - 112, 1.5);
    detailRow({
      label: '续期金额',
      value: `${amount} 元`,
      centerY: 479.5,
      valueColor: '#047857',
      valueSizes: [30, 26, 22]
    });
  } else {
    detailRow({
      label: '账户备注',
      value: remark,
      centerY: 383,
      valueColor: '#18181B',
      valueSizes: [28, 24, 22]
    });
  }

  ctx.restore();

  // 内层 Card 描边
  roundRectPath(ctx, cardX, cardY, cardW, cardH, innerR);
  ctx.strokeStyle = 'rgba(9, 9, 11, 0.09)';
  ctx.lineWidth = 1.5;
  ctx.stroke();

  ctx.textAlign = 'left';
  ctx.textBaseline = 'alphabetic';

  return new Promise((resolve, reject) => canvas.toBlob(blob => {
    if (blob) resolve(blob);
    else reject(new Error('无法生成凭证图片'));
  }, 'image/png'));
}

async function showReceipt(dialog, receipt, opts = null) {
  const status = dialog.querySelector('[data-receipt-status]');
  const preview = dialog.querySelector('[data-receipt-image]');
  const share = dialog.querySelector('[data-receipt-share]');
  const hint = dialog.querySelector('[data-receipt-hint]');
  let imageURL;

  status.textContent = receipt?.message || '无法确认续期结果。请点击「完成」，刷新后核对账户到期日期。';
  dialog.addEventListener('hidden.bs.modal', () => {
    if (imageURL) URL.revokeObjectURL(imageURL);
    location.replace(receipt?.back || location.href);
  }, { once: true });
  Modal.getOrCreateInstance(dialog).show(opts?.prevFocus, { fromRect: opts?.fromRect || null });
  if (!receipt) return;

  try {
    const remark = receipt.remark?.trim() || '未填写';
    const png = await receiptPNG({ ...receipt, remark });
    if (!dialog.classList.contains('show')) return;
    imageURL = URL.createObjectURL(png);
    preview.src = imageURL;
    preview.alt = `账户续期成功，账户备注 ${remark}，新到期日期 ${receipt.date}${receipt.amount ? `，续期金额 ${receipt.amount} 元` : ''}`;
    if (typeof preview.decode === 'function') await preview.decode().catch(() => {});
    if (!dialog.classList.contains('show')) return;

    const content = dialog.querySelector('.modal-content');
    const prevRect = content?.getBoundingClientRect();

    preview.hidden = false;
    hint.hidden = false;
    status.hidden = receipt.message === '续期已保存';

    const data = { files: [new File([png], '账户续期凭证.png', { type: png.type })] };
    if (!navigator.share || !navigator.canShare?.(data)) {
      hint.textContent = '当前浏览器环境不支持分享图片。';
    } else {
      share.hidden = false;
      hint.textContent = '可从系统分享菜单选择微信。';
      share.addEventListener('click', async () => {
        try {
          await navigator.share(data);
        } catch (error) {
          if (error.name !== 'AbortError') hint.textContent = '分享失败，请重试。';
        }
      });
    }

    if (content && prevRect && !window.AirOpsMotion?.prefersReducedMotion() && typeof content.animate === 'function') {
      const nextRect = content.getBoundingClientRect();
      if (prevRect.height > 0 && nextRect.height > 0 && Math.abs(prevRect.height - nextRect.height) > 2) {
        const dy = (prevRect.top + prevRect.height / 2) - (nextRect.top + nextRect.height / 2);
        const sy = prevRect.height / nextRect.height;
        content.animate(
          [
            { transform: `translate3d(0px, ${dy.toFixed(1)}px, 0) scaleY(${sy.toFixed(4)})` },
            { transform: 'translate3d(0px, 0px, 0) scaleY(1)' }
          ],
          { duration: 220, easing: window.AirOpsMotion?.EASE || 'cubic-bezier(0.32, 0.72, 0, 1)' }
        );
      }
    }
  } catch (_) {
    status.hidden = false;
    status.textContent = `${receipt.message}。凭证图片生成失败。`;
  }
}

let pendingForms = new WeakSet();
window.addEventListener('pageshow', event => {
  if (event.persisted) pendingForms = new WeakSet();
});

document.addEventListener('submit', async event => {
  const form = event.target;
  if (event.defaultPrevented || !form.matches('[data-renew-receipt-form]')) return;
  const dialog = document.getElementById('accountRenewalReceipt');
  if (!dialog) return;
  event.preventDefault();
  if (pendingForms.has(form)) return;
  pendingForms.add(form);
  const button = event.submitter || form.querySelector('button[type="submit"]');
  button?.classList.add('btn-loading');

  let receipt;
  try {
    const response = await fetch(form.action, {
      method: 'POST',
      body: new URLSearchParams(new FormData(form)),
      headers: { Accept: 'application/json' }
    });
    if (response.redirected && new URL(response.url).origin === location.origin) {
      location.assign(response.url);
      return;
    }
    if (response.ok && response.headers.get('Content-Type')?.includes('application/json')) {
      receipt = await response.json();
    }
  } catch (_) {
    // 网络中断时先核对到期日期，避免自动重复提交。
  }
  if (!form.isConnected) return;
  const formModal = form.closest('.modal');
  let handoff = { fromRect: button?.getBoundingClientRect() || null, prevFocus: button || null };
  if (formModal) {
    const inst = Modal.getInstance(formModal);
    const fromRect = formModal.querySelector('.modal-content')?.getBoundingClientRect() || null;
    const prevFocus = inst?._prevFocus || null;
    inst?.hide({ immediate: true, keepBackdrop: true });
    handoff = { fromRect, prevFocus };
  }
  await showReceipt(dialog, receipt, handoff);
});
