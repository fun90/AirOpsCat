// 协议变化或点「重新生成」时初始化入站；替换非系统生成的配置前先确认，加载失败保留原配置。
window.AirOpsPage.register(function () {
    var protocol = document.querySelector('#protocol');
    var type = document.querySelector('#type');
    var ta = document.querySelector('#inbound');
    var regenerate = document.querySelector('[data-regenerate-inbound]');
    if (!protocol || !type || !ta || !regenerate) { return; }
    var sniPanel = document.querySelector('[data-reality-sni]');
    var sniSelect = document.querySelector('#reality-sni');
    var sniStatus = document.querySelector('[data-reality-sni-status]');
    var sniApply = document.querySelector('[data-apply-reality-sni]');
    function syncSNI() {
        if (!sniPanel) { return; }
        sniPanel.hidden = protocol.value !== 'vless-reality';
        sniStatus.textContent = '';
        var host = '';
        try { host = JSON.parse(ta.value).tls.server_name; } catch (_) {}
        sniSelect.value = Array.from(sniSelect.options).some(function (o) { return o.value === host; }) ? host : '';
    }
    if (sniApply) {
        sniApply.addEventListener('click', function () {
            sniStatus.classList.remove('text-danger', 'text-success');
            try {
                if (protocol.disabled) { throw new Error('请等待入站配置生成完成'); }
                if (protocol.value !== 'vless-reality' || !sniSelect.value) { throw new Error('请先选择 Reality 候选域名'); }
                var obj;
                try { obj = JSON.parse(ta.value); } catch (_) { throw new Error('入站 JSON 不合法，请先修正'); }
                if (!obj || obj.type !== 'vless' || !obj.tls || !obj.tls.reality || obj.tls.reality.enabled !== true) { throw new Error('当前配置不是已启用的 Reality 入站'); }
                var handshake = obj.tls.reality.handshake;
                if (!handshake || typeof handshake !== 'object' || Array.isArray(handshake)) { throw new Error('当前配置缺少有效的 Reality 握手目标'); }
                obj.tls.server_name = sniSelect.value;
                handshake.server = sniSelect.value;
                handshake.server_port = 443;
                ta.value = JSON.stringify(obj, null, 2);
                ta.dispatchEvent(new Event('input', {bubbles: true}));
                sniStatus.classList.add('text-success');
                sniStatus.textContent = '域名已应用，请保存节点。';
            } catch (e) {
                sniStatus.classList.add('text-danger');
                sniStatus.textContent = e.message;
            }
        });
        ta.addEventListener('input', syncSNI);
    }
    var previous = protocol.value;
    var previousType = type.value;
    var serial = 0;
    // 新增页的初始配置由系统生成，切换协议时无需确认。
    var generated = ta.form.dataset.nodeId === '0' ? ta.value : null;
    // 新建节点的访问地址取首个待添加部署位；编辑时以已保存的部署位为准。
    function firstAdd() {
        var add = ta.form.dataset.nodeId === '0' && ta.form.querySelector('[data-add-list] input[name="add_server"]');
        return add ? add.value : '';
    }
    function options() {
        Array.from(protocol.options).forEach(function (o) {
            var landing = o.value === 'socks' || o.value === 'shadowsocks';
            o.disabled = landing !== (type.value === '1');
        });
    }
    async function initialize(force) {
        var selected = protocol.value;
        if (selected === previous && !force) { return; }
        if (ta.value.trim() && ta.value.trim() !== '{}' && ta.value !== generated && !await window.AirOpsConfirm.ask((force ? '重新生成' : '切换协议') + '会替换当前入站配置，是否继续？')) {
            protocol.value = previous;
            type.value = previousType;
            options();
            return;
        }
        var original = ta.value;
        var request = ++serial;
        protocol.disabled = true;
        type.disabled = true;
        regenerate.disabled = true;
        regenerate.classList.add('btn-loading');
        var submit = ta.form.querySelector('[type="submit"]');
        submit.disabled = true;
        try {
            var query = new URLSearchParams({protocol: selected, node_id: ta.form.dataset.nodeId, server_id: firstAdd(), region: ta.form.elements.region.value, type: type.value});
            var response = await fetch('/admin/nodes/default-inbound?' + query, {cache: 'no-store'});
            if (!response.ok) { throw new Error(response.status === 400 ? await response.text() : '初始化入站配置失败'); }
            var text = await response.text();
            JSON.parse(text);
            if (request !== serial) { return; }
            if (ta.value !== original) { throw new Error('加载期间配置已被编辑'); }
            if (query.get('region') !== ta.form.elements.region.value || query.get('type') !== type.value || query.get('protocol') !== protocol.value || query.get('server_id') !== firstAdd()) { throw new Error('加载期间节点地区或协议已变化'); }
            ta.value = text;
            generated = text;
            ta.dispatchEvent(new Event('input', {bubbles: true}));
            previous = selected;
            previousType = type.value;
        } catch (e) {
            if (request !== serial) { return; }
            protocol.value = previous;
            type.value = previousType;
            options();
            window.AirOpsConfirm.notice(e.message + '；已保留原配置，请检查后重试');
        } finally {
            protocol.disabled = false;
            type.disabled = false;
            regenerate.disabled = false;
            regenerate.classList.remove('btn-loading');
            submit.disabled = false;
            syncSNI();
        }
    }
    protocol.addEventListener('change', function () { initialize(false); });
    regenerate.addEventListener('click', function () { initialize(true); });
    // 新建节点改动部署位后，未手动编辑的证书类配置跟随新的访问地址。
    var addList = ta.form.querySelector('[data-add-list]');
    var lastAdd = firstAdd();
    var observer = new MutationObserver(function () {
        if (firstAdd() === lastAdd) { return; }
        lastAdd = firstAdd();
        // 清空部署位时保持原配置，等选定新部署位再生成。
        if (lastAdd && ta.value === generated && (protocol.value === 'hysteria2' || protocol.value === 'anytls')) { initialize(true); }
    });
    if (addList && ta.form.dataset.nodeId === '0') { observer.observe(addList, {childList: true}); }
    type.addEventListener('change', function () {
        options();
        if (protocol.selectedOptions[0].disabled) {
            protocol.value = Array.from(protocol.options).find(function (o) { return !o.disabled; }).value;
        }
        initialize(false);
    });
    options();
    syncSNI();
    return function () { ++serial; observer.disconnect(); };
});
