---
name: airopscat-ui
description: 改 AirOpsCat 控制台页面的流程：按页面模式组装、过结构测试和全页截图。改 web/templates、web/static（页面、模板、样式、前端脚本）或做页面验证时使用。
---

# AirOpsCat 控制台页面

规则的唯一来源是 [docs/ui.md](../../../docs/ui.md)「页面模式」；本技能只给改页面的顺序。

1. **对号入座**：读 `docs/ui.md`「页面模式」，判断要改的页面属于哪一类，打开该类的参照模板（表格在「页面模式」开头）和 `web/templates/components.html` 里对应片段的注释。完成：能说出这页用哪几个片段（如 `statusTabs` + `searchBar` + `rowActions` + `emptyRow`）。
2. **按片段组装**：页面结构、行操作、保存栏、确认、危险操作全部用现成片段与 `act` / `when` / `rowActions`；需要片段没有的能力时，扩展片段或 `internal/web/row_actions.go`，所有页面同时受益，不在单页手写。完成：改动的模板里没有手写的按钮组、下拉菜单或确认逻辑。
3. **测试**：`go vet ./...`、`go test ./...`。`web/assets_test.go` 的页面模式检查报错时，按报错的规则改模板。改了导航、页面脚本或公共布局，再跑 `node --test scripts/nav-progress.test.mjs`。完成：全部通过，浏览器回归实际执行而非跳过。
4. **截图**：按 [本地验收](../../../docs/local-acceptance.md) 启动本地实例，运行 `node scripts/screenshot.mjs --all --width=390` 和 `--width=1280`，逐张查看改动页面。完成：两次退出码都是 0，改动页面在两种宽度下与参照页的结构一致。
5. **交付**：清理废弃选择器（`docs/ui.md` 收尾条目），把改动页面的验收地址交给用户。

规则本身要变（新增页面类型、改交互约定）时，先改 `docs/ui.md` 和 `web/assets_test.go` 的对应规则，再改页面。
