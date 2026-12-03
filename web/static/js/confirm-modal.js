import { Modal } from '/static/js/coss-ui.js?v=5';

// 全站唯一的确认 / 提示弹窗，取代原生 confirm、alert。
// 声明式：带 data-confirm="提示文字" 的表单提交前确认；data-confirm-danger 时确认按钮为红色。
//   提交按钮上的 data-confirm 优先于表单（共用一个表单的多个按钮各自提示），确认后保留该按钮的 name/value。
//   捕获阶段拦截，确认后用 requestSubmit 重新提交，loading.js 仍按正常提交处理。
// 脚本：window.AirOpsConfirm
//   ask(text, {danger, ok}) → Promise<boolean>   确认框
//   notice(text) → Promise<void>                  只有「知道了」的提示框
//   guard(form, check)                            提交前按条件确认；check(submitter) 返回提示文字或空串，与 data-confirm 合并为一次确认
// 收起途中再次 open 时 Modal 直接接管，不会派发上一次的 hidden，连续确认不会互相取消。
let dialog, modal, settle;
function build() {
    dialog = document.createElement('div');
    dialog.className = 'modal fade';
    dialog.setAttribute('role', 'alertdialog');
    dialog.tabIndex = -1;
    dialog.innerHTML = '<div class="modal-dialog modal-sm modal-dialog-centered"><div class="modal-content"><div class="modal-body text-break" data-confirm-text></div><div class="modal-footer"><button type="button" class="btn btn-link" data-bs-dismiss="modal" data-confirm-cancel>取消</button><button type="button" class="btn" data-confirm-ok>确定</button></div></div></div>';
    document.body.appendChild(dialog);
    modal = new Modal(dialog);
    dialog.querySelector('[data-confirm-ok]').addEventListener('click', () => { finish(true); modal.hide(); });
    dialog.addEventListener('hidden.bs.modal', () => finish(false));
}
function finish(value) {
    const done = settle;
    settle = null;
    done?.(value);
}

function open(text, { danger = false, ok = '确定', cancel = true, anchor } = {}) {
    if (!dialog?.isConnected) { build(); }
    finish(false);
    dialog.querySelector('[data-confirm-text]').textContent = text;
    const okButton = dialog.querySelector('[data-confirm-ok]');
    okButton.textContent = ok;
    okButton.className = 'btn ' + (danger ? 'btn-danger' : 'btn-primary');
    dialog.querySelector('[data-confirm-cancel]').hidden = !cancel;
    return new Promise(resolve => {
        settle = resolve;
        modal.show(anchor || document.activeElement);
    });
}

const ask = (text, options = {}) => open(text, options);
const notice = text => open(text, { ok: '知道了', cancel: false }).then(() => undefined);

// guard 只登记检查函数；提交时与 data-confirm 的提示一起合并成一次确认。
const guards = new WeakMap();
function guard(form, check) {
    if (!guards.has(form)) { guards.set(form, []); }
    guards.get(form).push(check);
}

const api = { ask, notice, guard };
const early = window.AirOpsConfirm?.queue || [];
window.AirOpsConfirm = api;
early.forEach(call => call.resolve(api[call.name](...call.args)));

document.addEventListener('submit', async event => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement)) { return; }
    if ('confirmed' in form.dataset) { delete form.dataset.confirmed; return; }
    const submitter = event.submitter;
    const source = submitter?.dataset.confirm ? submitter : form;
    const messages = [];
    if (source.dataset.confirm) { messages.push(confirmText(form, source)); }
    for (const check of guards.get(form) || []) {
        const text = check(submitter);
        if (text) { messages.push(text); }
    }
    if (!messages.length) { return; }
    event.preventDefault();
    const anchor = submitter || form.querySelector('button[type="submit"], button:not([type])') || form;
    if (!await ask(messages.join('\n\n'), { danger: 'confirmDanger' in source.dataset, anchor })) { return; }
    if (!form.isConnected) { return; }
    form.dataset.confirmed = '';
    form.requestSubmit(submitter?.isConnected ? submitter : undefined);
}, true);

function confirmText(form, source) {
    let text = source.dataset.confirm;
    if (form.hasAttribute('data-batch-form')) {
        const names = [...document.querySelectorAll('[data-node-select]:checked')].map(input => input.dataset.name);
        if (names.length) text += '\n\n' + names.slice(0, 8).join('、') + (names.length > 8 ? ` 等共 ${names.length} 个` : '');
        // 批量切换：当前指向在订阅里直连 IP 的节点，DNS 切换改不到这些订阅条目；回切不提示
        if ('confirmIpOnly' in form.dataset && form.elements.failover_mode?.value !== 'RESTORE') {
            const warn = [...document.querySelectorAll('[data-node-select]:checked')].filter(input => input.dataset.ipOnly).map(input => `${input.dataset.name}（${input.dataset.ipOnly}）`);
            if (warn.length) text += '\n\n以下节点当前指向的部署位在订阅中直连服务器 IP，切换后仍会连原服务器：' + warn.join('、');
        }
    }
    return text;
}
