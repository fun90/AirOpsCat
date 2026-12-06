# AirOpsCat 服务器配置

## Go 正式安装与发布

正式资产仓库为 `fun90/AirOpsCat`。需要 Linux、systemd、root，以及 Bash、curl、OpenSSL、tar、sha256sum、flock、iproute2（`ss`）、shadow-utils（`useradd`/`groupadd`）和常规 GNU 工具。安装器仅接受完整版本 `v1.2.3` 或 `1.2.3`，不接受 `latest`、预发布后缀或其他下载地址。

发布资产：

| 文件 | 内容 |
| --- | --- |
| `airopscat-linux-amd64.tar.gz` | 唯一普通文件 `airopscat-linux-amd64` |
| `airopscat-linux-arm64.tar.gz` | 唯一普通文件 `airopscat-linux-arm64` |
| `airopscat.service` | 与本版本对应的 systemd 单元 |
| `install.sh` | 安装器 |
| `checksums.txt` | 上述四个文件的 SHA-256 |

两个二进制均使用 `CGO_ENABLED=0`、`-tags timetzdata` 构建，内嵌时区数据和 Linux amd64/arm64 原生端口探测程序。CI 和发布构建先运行 `go generate ./internal/probeassets` 生成探测产物，再使用 `go.mod` 中的 Go 版本执行 `go vet ./...`、`go test ./...`；CI 另运行安装器自检查。手动构建控制端前也必须执行该生成命令；未生成时仍可运行不依赖真实产物的单元测试，但实际探测会明确报告准备失败。发布 workflow 仅允许 `v*` tag push，进一步要求 tag 精确匹配 `vX.Y.Z`，且 tag commit 是远端 `release/go` 分支的祖先；只有 `fun90/AirOpsCat` 的发布 job 获得 `contents: write`。`workflow_dispatch` 只构建和上传 Actions artifacts，不创建 Release。

### 将密码资产迁移为 SSH 密钥登录

在控制端加载与服务相同的 `AIROPSCAT_DB` 和 `AIROPSCAT_SECRET_KEY` 后，使用有权读取私钥并写入数据库的服务账户运行：

```sh
airopscat harden-ssh /path/to/management_ed25519
```

命令逐台处理受管资产，也可以在私钥路径后附加服务器 ID。外部服务器和已标记 `KEY` 的记录直接跳过。每台服务器可单独指定无口令管理私钥。控制端仅向服务器追加公钥，逐台验证新连接后才启用密钥强制认证。请勿在迁移期间编辑这些资产的 SSH 凭据。后续运行会替换 `authorized_keys` 的运维脚本时，需保留管理公钥。

远端流程适用于使用默认 `ssh.service`、OpenSSH 配置包含 `sshd_config.d/*.conf`、支持 APT 与 systemd journal 的 Debian/Ubuntu 主机。登录账户须为 root 或可免交互执行 sudo。带 `Match` 条件的配置会报告待人工审核。若主机已有 Fail2ban、nftables 和 Python journal 模块，迁移会同时启用 SSH 封禁规则，默认同一来源 10 分钟内累计 5 次失败后封禁 SSH 端口 1 小时。可在远端用 `fail2ban-client status sshd` 查看状态。

命令重载 sshd 后从新连接验证认证方式，再将加密私钥写回原服务器记录。远端在 90 秒内没有收到新连接确认时恢复 SSH 配置。单台失败会报告服务器 ID 并继续，进程最终返回非零状态。保留迁移私钥可用同一命令重试，包括远端配置已生效、数据库尚未写回的情况。

### 扫描自动封禁

AirOpsCat HTTP 服务通过路径片段判断敏感探测。默认覆盖配置和密钥（如 `.env`、`.env.*`、`.aws`、`.vscode`、`id_ed25519`、`docker-compose.yml`）、版本库（`.git`、`.svn`、`.hg`）、常见数据库备份（`backup.sql`、`database.sql`）、第三方后台与 Webshell（WordPress、phpMyAdmin、Adminer、`eval-stdin.php`）、及常见框架或设备漏洞入口（`cgi-bin`、`boaform/admin`、`autodiscover/autodiscover.xml`、`debug/pprof`、`actuator/*`、`nacos/v1`、`druid/index.html`）。规则可在「系统配置 → 监控与告警 → 控制台敏感路径」（`airopscat.security.sensitive-paths`）查看与增删，保存即生效，留空表示关闭检测；内置防自锁校验，禁止配置会拦截正常入口的规则。登录、管理 API、订阅备注、健康检查和证书验证入口按正常路径处理。同一公网 IP 在 2 分钟内命中 3 次后，封禁其访问本应用 1 小时。计数和封禁存于进程内存。反向代理应与应用运行在同一主机，由 Nginx 用 `$proxy_add_x_forwarded_for` 追加实际客户端地址，且应用端口不对公网开放。

在 Debian/Ubuntu 主机上以 root 运行 `bash deploy/scan-guard/install.sh` 启用主机级防护。也可在控制端加载服务环境后运行 `airopscat scan-guard deploy/scan-guard [服务器 ID]`，使用已验证的 SSH 主机指纹与密钥凭据，逐台部署到启用的受管服务器。脚本安装独立 nftables 表，跳过 SSH、已建立连接、已有监听的探测端口，对同一 IP 连续访问多个未监听的高风险 TCP 端口自动封禁 1 小时。用 `nft list table inet airopscat_scan` 查看计数及封禁。单个端口和 UDP 探测不计入。

主机有 VLESS + REALITY 入站时，脚本按当前 sing-box 配置生成 Fail2ban 规则。规则针对反复以普通 TLS 连接访问 REALITY 端口、触发伪装站点回落的来源。默认同一来源在 2 分钟内累计 8 次命中 `REALITY: processed invalid connection` 后，封禁其访问这些入站 TCP 端口 1 小时。VLESS 未知 UUID、普通断连和握手超时不计入。当前内核在结束回落处理后写出这条错误日志，因此该规则按已记录的次数封禁，无法按回落字节数或在单条长连接传输中触发。入站标签、端口或日志路径有变更时重新运行脚本。用 `fail2ban-client status airopscat-reality` 查看状态。

在「系统配置 → Bark 通知」填好服务地址和设备 Key 后，AirOpsCat 每两分钟采集主机封禁状态，每 15 分钟最多发送一条 Bark 摘要。窗口内同一来源 IP 和规则只显示一组，列出涉及的服务器。若控制端的 SSH 公钥指纹与某台受管资产唯一匹配且本地快照有效，则直接采集本地快照，省略该资产的 SSH 采集。控制台敏感路径直接记录，端口扫描与 REALITY 由控制端采集封禁快照。升级后需在控制端与受管主机重新运行扫描防护安装脚本，安装每 30 秒刷新一次的快照定时器。AirOpsCat 首次读取某台主机时会汇报仍在生效的封禁，重启后可能再次汇报。

### 订阅模板与周期任务

订阅模板的目录入口为控制台配置 `airopscat.config.templates.dir`；空值使用进程工作目录下的 `./config`。实际读取 `<目录>/subscription-go/`，单个文件不存在时使用内置模板。导入时丢弃旧 Java 模板目录配置，避免把 Qute 模板当作 Go 模板；不支持 `AIROPSCAT_TEMPLATES_DIR`。

Hysteria2/AnyTLS 的客户端 SNI 取节点字段 `$node.sni`，不再读入站 `tls.server_name`：访问地址为域名时用该域名，否则用服务器证书域名（指向该服务器、已同步的首条非通配 A 记录，与证书脚本同口径），都没有时兼容旧入站值。模板引用缺失字段会渲染失败，因此先升级二进制，再更新模板目录中使用 `$node.sni` 的模板；旧模板在新二进制下照常可用。

周期不短于 1 小时的任务（备份、历史清理等）把每次开始时间记入数据库，重启后按上次开始时间续排：已到期或从未执行的在启动 5 分钟后执行，其余等到上次开始时间加一个周期，因此频繁重启不会推迟每日任务；短周期任务仍在启动后等待一个周期。各任务分别串行，不保证上海时间某个固定时刻执行。数据库备份经完整性检查后以 gzip 压缩发布为 `airopscat-<时间>.db.gz`，恢复前先 `gunzip`；升级前产生的未压缩 `.db` 备份照常列出、下载并按保留期清理。

### 端口连通探测

手动与定时探测通过 SSH 调用固定的 Go 原生程序，不使用 shell 的 `/dev/tcp`、`/dev/udp` 网络重定向。探测机及执行落地 TCP 检测的代理服务器需要 Linux amd64/arm64、可写且允许执行程序的 SSH 用户目录，以及 `uname`、`mktemp`、`sha256sum`、`cut` 等常规工具；无需预装 Go 或另开监听端口。

每条 SSH 连接首次检测时，控制端按架构将内嵌程序自动分发至 `$HOME/.local/lib/airopscat/probe-<SHA256>`，校验已有文件，缺失或损坏时在同目录临时上传、校验后原子替换。JSON 请求及 UDP 报文通过 SSH 标准输入传入，命令行不包含报文或混淆密码。TCP 建连与 UDP 等待回包均最多 5 秒；UDP 发送两个独立的 QUIC Initial 数据报，按需使用 salamander 封装，收到回包才记为可达。

程序准备失败不累计目标失败次数，也不清空已有探测结果；单次执行或传输失败跳过该目标，保留其上次结果。云安全告警是否消失需在实际探测机观察验收。

### 主机监控 agent

维护脚本 `12-monitor-agent.sh` 安装独立的 `airopscat-monitor-agent.service`，入口与落地服务器均可使用。先部署支持 `/api/open/monitor-report` 的中心版本，再从维护脚本页选择单台服务器安装。中心为该服务器生成独立 Token，只在数据库保存 SHA-256 摘要；安装时凭据通过私有临时文件传输，节点配置 `/etc/airopscat/monitor.env` 权限为 `0600`。重新安装会轮换 Token，旧 Token 立即失效；若安装失败需重新执行，不能继续依赖旧 agent。

agent 使用 Python 标准库，每 10 秒读取 `/proc` 中的 CPU、内存和网卡累计计数并通过 HTTPS 上报；中心根据运行时间与累计计数差值计算速率。首次采样、主机重启、计数重置和超过 30 秒的采样间隔只重建基线。网卡排除口径与原 SSH 采集一致。agent 每 5 分钟读取已安装的 `vnstat` 月流量，不以临时累计计数替代月流量；未安装 `vnstat` 时仍可采集其他指标。

首份有效上报到达后，该服务器的 CPU、内存、网速和月流量停止 SSH 采集；断报超过 30 秒后页面标记数据陈旧，不自动回退 SSH。尚未成功上报的服务器继续按 `AIROPSCAT_MONITOR_SERVERS` 使用原 SSH 采集。全局 `airopscat.server.monitor.enabled` 同时控制上报接收；账户计费的 gRPC 采集和 guard 不受此切换影响。恢复 SSH 采集时，应先停止节点监控 agent，再删除中心 `monitor_agent` 表中对应服务器的登记，并确认该服务器包含在 SSH 采集选择范围内。

首次上报会使用 schema 8 的 `monitor_agent` 表；升级前按下述流程备份，回滚时恢复完整数据库文件组。主机监控 agent 安装会设置开机自启；服务仅采集指标，不修改 sing-box 配置或重启代理内核。

### 首次安装

先从目标 Release 下载并检查安装器，不使用管道直接执行网络脚本。以下命令需 root，示例版本必须换为实际已发布的版本：

```bash
umask 077
version=v1.2.3
work=$(mktemp -d)
curl -fSL --proto '=https' --proto-redir '=https' \
    "https://github.com/fun90/AirOpsCat/releases/download/$version/install.sh" -o "$work/install.sh"
curl -fSL --proto '=https' --proto-redir '=https' \
    "https://github.com/fun90/AirOpsCat/releases/download/$version/checksums.txt" -o "$work/checksums.txt"
(cd "$work" && grep '  install.sh$' checksums.txt | sha256sum -c -)
bash "$work/install.sh" "$version"
rm -rf -- "$work"
```

安装器下载归档、单元和清单到私有暂存目录，校验 SHA-256 和归档成员后才停服。SHA-256 校验依赖 GitHub HTTPS 与同一 Release 清单的可信性，不是独立签名。

| 路径 | 所有者与权限 | 用途 |
| --- | --- | --- |
| `/usr/local/bin/airopscat` | `root:root 0755` | 原子替换的二进制 |
| `/etc/airopscat` | `root:root 0700` | 配置目录 |
| `/etc/airopscat/airopscat.env` | `root:root 0600` | secret、数据库路径与监听地址 |
| `/etc/airopscat/initial-admin.env` | `root:root 0600` | 一次生成的初始管理员凭据 |
| `/var/lib/airopscat` | `airopscat:airopscat 0700` | SQLite 与应用持久状态 |
| `/var/backups/airopscat/<version>.<随机后缀>/` | `root:root 0700` | 每次安装前的文件组备份 |

服务使用独立的非 root 用户和组 `airopscat`。systemd 由管理器读取 root 配置后传递环境；应用进程无需读取 `/etc/airopscat`。主配置格式为无引号的 `KEY=value`：

```ini
AIROPSCAT_SECRET_KEY=<安装器生成的64位十六进制随机串>
AIROPSCAT_DB=/var/lib/airopscat/airopscat.db
AIROPSCAT_LISTEN=127.0.0.1:8080
```

secret 仅在缺少配置且没有已有数据库时生成；已有库缺少 secret 将中止安装，以免失去解密能力。升级保留 secret 与管理员凭据，不输出密码或 secret，不执行环境文件内容。安装器拒绝其他 DB 或监听路径，避免备份错误的数据库。配置不得含续行、重复配置或 shell 语法。

首次管理员邮箱为 `admin@airopscat.local`，密码在 `initial-admin.env`，只在空库创建管理员时生效。请在 root 终端私下读取，勿将其复制到日志；首次登录立即改密。升级不会再次生成或重置密码。确认管理员已创建后，可用 `truncate -s 0 /etc/airopscat/initial-admin.env` 清除初始凭据；保留空文件供 systemd 读取，安装器在已有数据库时保留它。空数据库必须配置 `AIROPSCAT_ADMIN_PASSWORD`；缺少密码时应用拒绝初始化，不会生成密码或将密码写入日志。

默认仅监听 `127.0.0.1:8080`，通过本机反向代理或 SSH 隧道访问。服务日志写入 journal，以下日志轮转配置适用于原有文件日志部署，不是 Go 服务的必需安装步骤。

```bash
systemctl status airopscat.service --no-pager
curl --fail http://127.0.0.1:8080/healthz
journalctl -u airopscat.service -n 50 --no-pager
```

### 升级与恢复

再次运行指定版本安装命令即可。备份和恢复的前提是该数据库只有本 systemd 服务写入；升级前应停止手工启动的应用、导入器和其他写入进程。安装期间使用 `/run/airopscat/install.lock` 排除并发安装。

安装器先停止服务，随后把存在的 `airopscat.db`、`airopscat.db-wal`、`airopscat.db-shm` 一起复制到同一个备份目录，并保存旧二进制、单元、主配置及管理员文件。不执行 `VACUUM`，不在运行中裸拷贝 WAL。备份失败时不替换程序，原先运行的服务会尝试重新启动。

替换后有界等待服务 active、MainPID 对应新二进制、该 PID 监听 8080，以及 `/healthz` 成功。失败或收到 INT/TERM 时，先停止新版，再恢复旧二进制、单元、配置和完整数据库组；旧组不存在的 WAL/SHM 会删除。数据库迁移可能已执行，因此绝不能只换回旧二进制。原先运行的服务恢复启动，原先停止的服务保持停止；原先未启用的服务撤销启用。成功安装会启动服务并启用开机自启。

如果停服或恢复本身失败，脚本保留备份并报错，不宣称恢复成功。断电、SIGKILL、磁盘损坏无法由 trap 自动恢复，需人工处理。人工恢复时先确定备份目录确为目标升级前备份，并按以下顺序执行：

```bash
systemctl stop airopscat.service
# 在 root shell 设置为脚本报告的实际目录，勿使用猜测的路径。
backup=/var/backups/airopscat/<实际目录>
set -e
# complete 仅在全部文件备份成功后创建；不完整备份禁止恢复。
test -f "$backup/complete"
test -f "$backup/was-active"
test -f "$backup/was-enabled"
if [ "$(cat "$backup/was-enabled")" = 0 ] && \
    [ "$(systemctl show airopscat.service --property LoadState --value)" != not-found ]; then
    systemctl disable airopscat.service
fi
for path in /usr/local/bin/airopscat /etc/systemd/system/airopscat.service \
    /etc/airopscat/airopscat.env /etc/airopscat/initial-admin.env \
    /var/lib/airopscat/airopscat.db /var/lib/airopscat/airopscat.db-wal \
    /var/lib/airopscat/airopscat.db-shm; do
    saved="$backup/$(basename "$path")"
    if [ -f "$saved" ]; then
        cp -p -- "$saved" "$path.restore"
        mv -f -- "$path.restore" "$path"
    else
        rm -f -- "$path"
    fi
done
for path in /var/lib/airopscat/airopscat.db{,-wal,-shm}; do
    if [ -f "$path" ]; then chown airopscat:airopscat "$path"; fi
done
systemctl daemon-reload
if [ "$(cat "$backup/was-active")" = 1 ]; then
    systemctl start airopscat.service
fi
```

恢复会丢弃备份时点之后的数据；保留失败现场用于排查时，也必须先停服再保存完整数据库组。备份可能含 secret、初始密码及业务数据，不应上传为公开附件，按运维保留策略人工清理。脚本不会自动删除历史备份。

### 本地自检查

```bash
bash -n deploy/install.sh
bash deploy/install.sh --self-test
```

自检查无需 root，只使用临时目录和 mock systemctl/chown，验证首次配置和凭据权限、密码不重建、checksum 拒绝，以及新版已改写 schema 后整组回滚（包括移除旧组不存在的 WAL/SHM）。另覆盖首次安装失败后移除本次文件并可重试。首次失败可留下独立用户和空目录，备份保留用于排查。它不访问网络、不操作宿主服务，不能替代真实 Linux systemd、用户所有权、SQLite 迁移与双架构运行测试。

## 日志轮转

| 仓库文件 | 服务器安装路径 |
| --- | --- |
| `logrotate/airopscat` | `/etc/logrotate.d/airopscat` |
| `systemd/airopscat-logrotate.service` | `/etc/systemd/system/airopscat-logrotate.service` |
| `systemd/airopscat-logrotate.timer` | `/etc/systemd/system/airopscat-logrotate.timer` |

策略：

- 每日轮转，每小时检查一次。
- 最多保留 14 份，且最长保留 14 天。
- 单个日志超过 100 MB 时提前轮转。
- 压缩历史日志，使用 `copytruncate` 避免重启 AirOpsCat。

### 安装

```bash
install -o root -g root -m 0644 deploy/logrotate/airopscat \
    /etc/logrotate.d/airopscat
install -o root -g root -m 0644 deploy/systemd/airopscat-logrotate.service \
    /etc/systemd/system/airopscat-logrotate.service
install -o root -g root -m 0644 deploy/systemd/airopscat-logrotate.timer \
    /etc/systemd/system/airopscat-logrotate.timer

logrotate --debug /etc/logrotate.d/airopscat
systemd-analyze verify \
    /etc/systemd/system/airopscat-logrotate.service \
    /etc/systemd/system/airopscat-logrotate.timer
systemctl daemon-reload
systemctl enable --now airopscat-logrotate.timer
systemctl start airopscat-logrotate.service
```

### 验证

```bash
systemctl status airopscat-logrotate.timer --no-pager
systemctl show airopscat-logrotate.service -p Result
systemctl list-timers airopscat-logrotate.timer --no-pager
```

### 卸载

```bash
systemctl disable --now airopscat-logrotate.timer
rm -f /etc/systemd/system/airopscat-logrotate.timer
rm -f /etc/systemd/system/airopscat-logrotate.service
rm -f /etc/logrotate.d/airopscat
systemctl daemon-reload
```
