import { Modal } from '/static/js/coss-ui.js';

function receiptPNG({ remark, date, amount }) {
  const canvas = document.createElement('canvas');
  canvas.width = 720;
  canvas.height = amount ? 620 : 500;
  const ctx = canvas.getContext('2d');
  const dark = '#102c24';
  const muted = '#426158';
  const green = '#176849';
  const font = 'system-ui, sans-serif';

  function panel(x, y, width, height, radius, color) {
    ctx.fillStyle = color;
    ctx.beginPath();
    if (ctx.roundRect) ctx.roundRect(x, y, width, height, radius);
    else ctx.rect(x, y, width, height);
    ctx.fill();
  }
  ctx.fillStyle = '#e9f5ee';
  ctx.fillRect(0, 0, canvas.width, canvas.height);
  panel(24, 24, 672, canvas.height - 48, 24, 'white');

  ctx.fillStyle = green;
  ctx.beginPath();
  ctx.arc(88, 88, 24, 0, Math.PI * 2);
  ctx.fill();
  ctx.strokeStyle = 'white';
  ctx.lineWidth = 4;
  ctx.lineCap = 'round';
  ctx.lineJoin = 'round';
  ctx.beginPath();
  ctx.moveTo(78, 88);
  ctx.lineTo(85, 95);
  ctx.lineTo(98, 81);
  ctx.stroke();

  ctx.fillStyle = dark;
  ctx.font = `700 42px ${font}`;
  ctx.fillText('账户续期成功', 128, 103);

  panel(64, 144, 592, 162, 16, '#eff8f2');
  ctx.fillStyle = muted;
  ctx.font = `500 26px ${font}`;
  ctx.fillText('新到期日期', 88, 197);
  ctx.fillStyle = green;
  ctx.font = `700 56px ${font}`;
  ctx.fillText(date, 88, 269, 544);

  function detail(label, value, y) {
    ctx.fillStyle = muted;
    ctx.font = `500 26px ${font}`;
    ctx.fillText(label, 64, y);
    ctx.fillStyle = dark;
    ctx.font = `600 38px ${font}`;
    ctx.fillText(value, 64, y + 56, 592);
  }
  detail('账户备注', remark, 368);
  if (amount) detail('续期金额', `${amount} 元`, 488);

  return new Promise((resolve, reject) => canvas.toBlob(blob => {
    if (blob) resolve(blob);
    else reject(new Error('无法生成凭证图片'));
  }, 'image/png'));
}

function isIOS() {
  return /iPhone|iPad|iPod/.test(navigator.userAgent) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1);
}

function imageDataURL(blob) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(reader.result);
    reader.onerror = () => reject(reader.error);
    reader.readAsDataURL(blob);
  });
}

async function showReceipt(dialog, receipt) {
  const status = dialog.querySelector('[data-receipt-status]');
  const preview = dialog.querySelector('[data-receipt-image]');
  const download = dialog.querySelector('[data-receipt-download]');
  const share = dialog.querySelector('[data-receipt-share]');
  const hint = dialog.querySelector('[data-receipt-hint]');
  let imageURL;

  status.textContent = receipt?.message || '无法确认续期结果。请点击「完成」，刷新后核对账户到期日期。';
  dialog.addEventListener('hidden.bs.modal', () => {
    if (imageURL) URL.revokeObjectURL(imageURL);
    location.replace(receipt?.back || location.href);
  }, { once: true });
  Modal.getOrCreateInstance(dialog).show();
  if (!receipt) return;

  try {
    const remark = receipt.remark?.trim() || '未填写';
    const png = await receiptPNG({ ...receipt, remark });
    const ios = isIOS();
    const inlineImage = ios ? await imageDataURL(png) : '';
    if (!dialog.classList.contains('show')) return;
    if (!ios) {
      imageURL = URL.createObjectURL(png);
      download.href = imageURL;
      download.hidden = false;
    }
    preview.src = inlineImage || imageURL;
    preview.alt = `账户续期成功，账户备注 ${remark}，新到期日期 ${receipt.date}${receipt.amount ? `，续期金额 ${receipt.amount} 元` : ''}`;
    preview.hidden = false;
    const iosHint = '长按上方图片，在菜单中选择「存储图像」即可存入相册。';
    if (ios) hint.textContent = iosHint;
    hint.hidden = false;
    status.hidden = receipt.message === '续期已保存';

    const file = new File([png], download.download, { type: png.type });
    const data = { files: [file] };
    if (navigator.share && navigator.canShare?.(data)) {
      share.hidden = false;
      if (ios) share.textContent = '保存或分享';
      hint.textContent = ios
        ? '点「保存或分享」，可在系统菜单中选择「存储图像」或微信。也可长按上方图片。'
        : '可从系统分享菜单选择微信，也可以先保存图片。';
      share.addEventListener('click', async () => {
        try {
          await navigator.share(data);
        } catch (error) {
          if (error.name !== 'AbortError') {
            hint.textContent = ios ? `分享失败。${iosHint}` : '分享失败，请保存图片后在微信发送。';
          }
        }
      });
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
  if (formModal) Modal.getInstance(formModal)?.hide();
  await showReceipt(dialog, receipt);
});
