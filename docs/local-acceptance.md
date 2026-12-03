# 本地验收

改动能在控制台或订阅输出中看到效果时，验证通过后由 agent 自行启动本地实例，交给用户验收，不必等用户开口。

## 何时启动

- 启动：改了 `web/templates/`、`web/static/`、`internal/web/` 的页面行为，或改了订阅、docs-info 等用户可直接请求的输出。
- 不启动：纯后端任务、运维脚本、部署与发布、文档、只改测试；用户本轮要求不启动时。

## 步骤

1. **先过验证**：`go vet ./...`、`go test ./...` 通过后再启动。完成：两项通过；失败就修复，不拿坏版本给用户验收。
2. **启动**：运行 `scripts/local-prod.sh --daemon`（本轮已有快照仅重启时加 `--no-pull`，即 `scripts/local-prod.sh --no-pull --daemon`）。主机取自环境变量 `AIROPSCAT_DEPLOY_HOST`，缺失时读 `~/.airopscat-local/deploy-host`（单行，权限 600）。脚本会自动替换上一轮本地实例，并在新进程监听且 `/healthz` 返回 200 后才退出 0；Go 代码与模板没有热加载，每次改动后都要重启。完成：命令退出 0 并输出「已就绪 http://127.0.0.1:8080」及局域网地址。
3. **自查**：启动脚本已把管理员会话令牌写到 `~/.airopscat-local/token`。用 `curl -b "airopscat_session=$(cat ~/.airopscat-local/token)"` 请求改动页面；页面改动用 `node scripts/screenshot.mjs <路径> [宽度]` 截图查看，或用 `node scripts/screenshot.mjs --all`（全部控制台页面）、`--mobile-all`（常用列表）、`--check <路径...>` 批量检查横向溢出，退出码 1 表示溢出。完成：能指出改动出现在哪个具体 URL 的哪个位置。
4. **交给用户**：回复里写明验收 URL（如 `http://127.0.0.1:8080/admin/nodes/<id>/edit`；脚本默认监听 `0.0.0.0`，同时给出日志里的局域网地址供手机访问），以及该看哪个位置、生产数据里哪条记录能体现效果。说明实例仍在运行、外发已禁用。每个 URL 单独成行（如列表项 `- 本机：<URL>`），行内 URL 后面不接任何文字或中文标点，否则终端会把后续中文识别进链接。

## 约束

- 只用 `scripts/local-prod.sh`，不要自己拼环境变量。它会关闭后台任务和通知，并禁止 SSH 与 DNS 外发；维护页脚本取自同工作区的 `../profile/airopscat/shell/`，可列出和预览，但执行会因外发禁用而在连接阶段失败。
- 生产快照含真实账户数据：不要把页面内容、订阅链接或授权码贴进回复。
- 脚本因缺少 `AIROPSCAT_DEPLOY_HOST` 或 secret 文件失败时，向用户报告失败原因，不要改用其他数据库凑合验收。
