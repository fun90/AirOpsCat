# UI 开发与验证

## 设计原则

- 统一使用 `coss.com/ui` 视觉与交互体系：样式定义在 `web/static/css/coss.css`（设计令牌、栅格/工具类与基础组件），业务专属微调写在 `web/static/css/app.css`；交互原语由 `web/static/js/coss-ui.js` 提供，图标统一使用 `web/static/icons/lucide.svg`（Lucide SVG sprite）。新增模板类须已在样式表中定义，`web/assets_test.go` 会校验遗漏。
- 模板和 JS/CSS 引用静态资源写成 `/static/<路径>?v=1`：服务端启动时把 `?v=` 的值改写为内容哈希，带当前哈希的请求按一年 immutable 缓存，改动文件无需手动调版本号；不带 `?v=` 的引用只缓存一天。
- `layout.html` 只引入全局脚本，所有页面必须一致（局部导航比较资源列表，不一致就整页刷新）。只在部分页面用到的较大脚本登记到 `web/static/js/page.js` 的 `PAGE_SCRIPTS`（触发选择器 → 脚本），页面出现对应元素时才加载；脚本内部仍用 `AirOpsPage.register` 挂载。
- 行内 `style` 仅用于运行时动态值（如标签颜色、进度条百分比）。宽度等固定约束写成样式类。
- 靠布局表达，页面只保留状态型提示（错误、未绑定服务商这类当前状态）。操作说明写进字段下的 `form-hint` 或确认弹窗。
- 页面按下方「页面模式」组装；同一件事在所有页面只有一种做法。新页面先套用已有模式，确需新模式时先在本文档补充再实现。
- 移动端按 390px 检查换行与横向溢出，截图工具见 [本地验收](local-acceptance.md)。
- 页面模式由测试约束：`web/assets_test.go` 的 `TestTemplatesFollowPagePatterns`、`TestListAndFormPagesUseSharedFragments` 逐行检查模板（行内事件、搜索按钮、写死宽度、手写行操作、缺确认的危险操作、正常状态徽标等），`TestNoNativeDialogs` 禁止原生弹窗；`internal/web/row_actions.go` 在渲染时拒绝缺确认文案的危险操作。测试报错时按报错里的规则改模板，不要放宽规则；确需新模式，先改本文档和对应规则。
- 多轮 UI 改动收尾时，对照 `git diff` 清理已废弃的选择器与冗余模板包装，再运行 `node scripts/screenshot.mjs --all --width=390` 与 `--width=1280`：覆盖全部列表页、新建页和各列表第一条记录的详情 / 编辑页，两次都退出码 0 才算通过（1 表示横向溢出）；只验单页用 `--check <路径...>`。

## 页面模式

公共片段在 `web/templates/components.html`：`backLink`（返回）、`formActions`（保存栏）、`formModalNew` / `formModalOpen` / `formModalClose`（弹窗编辑）、`searchBar` / `filterToggle` / `filterClear`（筛选栏）、`statusTabs`（状态标签页）、`rowActions`（行操作）、`emptyRow`（空状态）、`dangerRow`（危险操作行）。Go 端：行操作分组在 `internal/web/row_actions.go`，状态标签页在 `internal/web/status_tabs.go`，弹窗编辑的地址与跳转在 `internal/web/form_modal.go`。用法见片段处的注释。

| 页面类型 | 参照 |
|---|---|
| 简单列表 | `users.html`、`domains.html` |
| 带状态标签页与筛选下拉的列表 | `servers.html`、`accounts.html`、`nodes.html` |
| 列表 + 弹窗编辑 | `users.html`、`domains.html`、`tags.html` |
| 简单编辑页 | `route_rule_form.html` |
| 复杂编辑页 | `server_form.html`、`account_form.html`、`node_form.html` |

### 列表页

- **结构**：页头（标题 + 主操作）→ 一张 `card sheet`：筛选栏、表格或列表、分页。
- **主操作**：页头右侧放一个主按钮「+ 新增 X」，带 `plus` 图标；业务专有动作（如开户）沿用业务词。
- **状态筛选**：服务器异常、账户状态、告警状态、节点部署状态这类「按状态切换」的维度，用表头标签页并带计数；其他维度用下拉框。
- **筛选栏**：搜索框加筛选下拉框，宽度由栅格决定。下拉框选中即筛，搜索框回车或失焦即搜，不设「搜索」按钮。移动端把筛选下拉折叠到搜索框旁的 ⌄；存在筛选条件时显示「清除」。
- **行操作**：名称链接即编辑入口，操作里不放「编辑」。剩余操作有 2 个及以下时直接平铺（PC 显示文字按钮，移动端显示图标按钮）；3 个及以上时，PC 平铺最常用的 1 个，再加「更多」，移动端全部收进 ⋮。行操作由公共片段生成，PC 与移动端共用同一份定义。
- **危险操作**：放在操作菜单最后，用分隔线隔开。不可恢复的操作（删除、清除密钥、重置授权码）用 `text-danger`，可恢复但影响线上的操作（重启、切走流量）用 `text-warning`。
- **批量**：PC 与移动端一致，进入批量模式后显示复选框和底部批量栏。
- **空状态**：「暂无 X」；有筛选条件时显示「没有符合条件的 X」加「清除筛选」。
- **状态徽标**：只标非常态（已禁用、已过期、失败、待删除），正常状态不显示徽标。启停类术语统一为「启用 / 已禁用」。
- **移动端摘要**：PC 端隐藏的列，在名称下方以一行小号次要文字呈现，字段之间靠间距分隔。

### 编辑页

- **选用**：字段不超过一屏、没有大块编辑器（JSON 编辑器、多选部署位）和运维侧栏的新增/编辑，一律用弹窗编辑（用户、DNS 服务商、域名、DNS 记录、收支流水、标签、Reality SNI）；其余用编辑页。
- **简单编辑页**：一张表单卡片，统一窄版（`max-width` 约 720px，左对齐），字段两列栅格，移动端单列。
- **复杂编辑页**（服务器、节点、账户）：概览卡（标题用 `edit-hero-title`）、`edit-layout` 双栏（`edit-main` 主表单 + `edit-side` 运维侧栏，宽屏加 `edit-layout-split`），字段用 `edit-section` / `edit-grid` / `edit-span-*`，危险操作放 `danger-card`。表单跨多张卡片时（节点），保存栏加 `form-actions-standalone` 单独成条。
- **返回**：页头标题左侧放 ← 图标按钮，返回服务端生成的来源地址。
- **保存栏**：固定在视口底部，包含「取消」和主按钮。新建页的主按钮是「创建」，编辑页是「保存」；业务专有动作沿用业务词（如立即开户）。
- **错误**：字段错误显示在字段下方；无法归属到字段的错误，放在表单顶部的一条 `alert-danger`。
- **危险操作**：统一放在页面底部的「危险操作」卡片，颜色规则同列表页。

### 弹窗编辑

- **结构**：标准列表页，页头主操作用 `formModalNew`，`content` 末尾用 `formModalOpen` + 字段 + `formModalClose` 组成表单弹窗。两列字段加 `Wide`（宽版约 720px），字段栅格同简单编辑页；单列字段用默认宽度。
- **返回**：弹窗标题左侧的箭头返回当前列表，保留筛选和分页；从其他页面带 `done` 进入时返回该来源页。
- **地址**：名称链接（或「编辑」行操作）指向 `withQuery $.ListURL "edit" .ID`，新增为 `?new=1`；列表地址保留筛选与分页。旧的 `/new`、`/{id}/edit` 地址跳转到对应弹窗（`redirectLegacyForm`）。其他页面进入新增时带 `done=<来源>`，保存后回到来源。
- **服务端**：列表处理器读 `edit` / `new` 装载表单，交给 `formModalData`；表单提交携带 `list`（所在列表地址）和可选的 `done`。校验失败以 422 在 `modalListRequest` 还原的列表上重新渲染并自动打开弹窗，保留输入，密码与 Token 不回显；成功用 `redirectModalSaved` 跳回。
- **前端**：`form-modal.js` 自动打开带 `data-form-open` 的弹窗，并把地址栏换成 `data-form-url`；关闭后去掉 `edit`、`new`、`done`。
- 行操作表单带 `"Fields" (dict "back" $.ListURL)`，操作后回到当前筛选列表。
- 订阅定制（`account_bindings.html`）的弹窗含部署位联动与来源参数，沿用 `form-modal.js` 的自动打开，表单由该页自行组装。

### 弹窗与确认

- 所有确认和提示都使用 coss 模态框：表单用 `data-confirm`（危险操作再加 `data-confirm-danger`），脚本内调用 `confirm-modal.js` 提供的接口。原生 `confirm`、`alert`、`prompt` 一律改用模态框；只有离开页面的提醒沿用浏览器的 `beforeunload`。
- 需要确认的操作：影响线上或不可撤销的，包括删除、重启、重置、部署、强制部署、禁用、切换流量、换端口。无需确认的操作：可撤销的本地操作，包括启用、确认告警、标记恢复。单个操作和批量操作采用同一规则。
- 弹窗底部按钮右对齐：「取消」（`btn-link`）在前，主按钮在后。

### 部署状态

- 界面按「操作后自动部署」开关（`airopscat.deploy.auto.enabled`）呈现。开启时，待部署由后台部署和定时重试任务处理；页面只用导航栏的部署进度标识显示状态，不显示待部署提醒，也不放「部署待部署」按钮。
- 自动部署关闭时，由 layout 统一显示一条待部署提示条，附「立即部署」按钮。

## 局部导航验证

修改导航、页面脚本生命周期或公共布局时，运行浏览器回归。编辑页的入口地址、返回目标与保存跳转由服务端生成，相关流程由 `go test ./internal/web` 验证。

```bash
node --test scripts/nav-progress.test.mjs
```

需要 Node.js 22+ 和 Chrome，无需安装 npm 依赖。默认使用 macOS 的 Chrome 路径；其他环境通过 `CHROME_BIN` 指定 Chrome/Chromium 可执行文件。确认测试实际执行且全部通过；未找到浏览器时会标记跳过，不能作为验证通过。
