#!/usr/bin/env bash
# 用生产库只读快照在本机启动调试实例；关闭后台任务、通知、SSH 与 DNS 外发。
# 用法：scripts/local-prod.sh [--no-pull] [--daemon]；需 AIROPSCAT_DEPLOY_HOST（或 ~/.airopscat-local/deploy-host）与本机 secret 文件。
set -euo pipefail
no_pull=0
daemon=0
for arg in "$@"; do
	case "$arg" in
		--no-pull) no_pull=1 ;;
		--daemon) daemon=1 ;;
		*) echo "未知参数：$arg（支持 --no-pull、--daemon）" >&2; exit 64 ;;
	esac
done
dir="${AIROPSCAT_LOCAL_DIR:-$HOME/.airopscat-local}"
# 非交互 shell 读不到 ~/.zshrc，回退到本机文件 $dir/deploy-host（单行主机名，权限 600）
host="${AIROPSCAT_DEPLOY_HOST:-}"
[[ -n "$host" || ! -r "$dir/deploy-host" ]] || host=$(tr -d '\n' < "$dir/deploy-host")
secret_file="${AIROPSCAT_LOCAL_SECRET_FILE:-$dir/secret}"
# 默认监听所有网卡，便于局域网内手机验收；只想本机访问时设 AIROPSCAT_LISTEN=127.0.0.1:8080
listen="${AIROPSCAT_LISTEN:-0.0.0.0:8080}"
remote_db=/var/lib/airopscat/airopscat.db
remote_env=/etc/airopscat/airopscat.env
ssh_opts=(-o BatchMode=yes -o ConnectTimeout=10)

mkdir -p "$dir" && chmod 700 "$dir"
[[ -r "$secret_file" ]] || { echo "缺少 secret 文件：$secret_file（与生产 AIROPSCAT_SECRET_KEY 相同，权限 600）" >&2; exit 64; }
secret=$(tr -d '\n' < "$secret_file")

if (( ! no_pull )); then
	[[ -n "$host" && "$host" != -* ]] || { echo '请配置 AIROPSCAT_DEPLOY_HOST（或写入 $dir/deploy-host）；本次未启动，端口上的旧实例仍是旧版本' >&2; exit 64; }
	# sqlite 在线备份：只读打开，不停服、不裸拷 WAL
	ssh "${ssh_opts[@]}" "$host" "set -e; t=\$(mktemp -d); trap 'rm -rf \$t' EXIT; sqlite3 -readonly $remote_db \".backup \$t/a.db\"; gzip -c \$t/a.db" > "$dir/prod.db.gz.tmp"
	rm -f "$dir"/prod.db{,-wal,-shm}
	gunzip -c "$dir/prod.db.gz.tmp" > "$dir/prod.db" && rm -f "$dir/prod.db.gz.tmp"
	chmod 600 "$dir/prod.db"
	[[ $(sqlite3 "$dir/prod.db" 'PRAGMA integrity_check') == ok ]] || { echo '快照完整性检查失败' >&2; exit 1; }
	# 只比较哈希，不传输或打印 secret
	remote_hash=$(ssh "${ssh_opts[@]}" "$host" "grep '^AIROPSCAT_SECRET_KEY=' $remote_env | cut -d= -f2- | tr -d '\n' | sha256sum | cut -c1-64")
	local_hash=$(printf %s "$secret" | shasum -a 256 | cut -c1-64)
	[[ "$remote_hash" == "$local_hash" ]] || { echo '本机 secret 与生产不一致，加密字段将无法解密' >&2; exit 1; }
fi
[[ -f "$dir/prod.db" ]] || { echo "缺少 $dir/prod.db，去掉 --no-pull 重新拉取" >&2; exit 1; }

# 端口被上一轮 go run 的本地实例占用时替换它；其他进程占用则停止
port=${listen##*:}
for pid in $(lsof -tiTCP:"$port" -sTCP:LISTEN 2>/dev/null); do
	# comm 在 Linux 上只有进程名（不含 go-build 路径），取 args 的首段才是完整可执行路径
	cmd=$(ps -o args= -p "$pid" | awk '{print $1}')
	[[ "$cmd" == */go-build*/airopscat ]] || { echo "端口 $port 被其他进程占用：$cmd" >&2; exit 1; }
	kill "$pid"; while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
	echo "已停止旧的本地实例 $pid"
done

cd "$(dirname "$0")/.."
# 生产库里的脚本目录是服务器路径；本地默认用同工作区 profile 仓库的维护脚本，可用 AIROPSCAT_SCRIPTS_DIR 覆盖
scripts_dir="${AIROPSCAT_SCRIPTS_DIR:-$PWD/../profile/airopscat/shell}"
[[ -d "$scripts_dir" ]] || echo "未找到维护脚本目录 $scripts_dir，维护页将无脚本可选" >&2
# 管理员会话令牌供 curl -b "airopscat_session=$(cat $dir/token)" 与 scripts/screenshot.mjs 自查页面，12 小时有效
rm -f "$dir/token"
AIROPSCAT_SECRET_KEY="$secret" AIROPSCAT_DB="$dir/prod.db" go run ./scripts/localtoken "$dir/token"
if (( ! no_pull )); then
	remote_listen=$(ssh "${ssh_opts[@]}" "$host" "grep '^AIROPSCAT_LISTEN=' $remote_env | tail -n 1 | cut -d= -f2- | tr -d '\r\n'" 2>/dev/null || true)
	remote_addr=${remote_listen:-127.0.0.1:8080}
	[[ "$remote_addr" == 0.0.0.0:* ]] && remote_addr="127.0.0.1:${remote_addr#0.0.0.0:}"
	[[ "$remote_addr" == :* ]] && remote_addr="127.0.0.1$remote_addr"
	# 通过 stdin 传 Cookie，避免凭据出现在远端进程命令行或落盘
	if ! printf 'header = "Cookie: airopscat_session=%s"\n' "$(cat "$dir/token")" \
		| ssh "${ssh_opts[@]}" "$host" "curl -fsS --max-time 10 -K - 'http://$remote_addr/admin'" \
		| go run ./scripts/localdash "$dir/dashboard.json"; then
		echo "告警：未拉取到线上运行情况实时快照，概览拓扑将显示为空" >&2
		rm -f "$dir/dashboard.json"
	fi
fi
lan_ip=$(ipconfig getifaddr en0 2>/dev/null || ipconfig getifaddr en1 2>/dev/null || true)
if (( ! daemon )); then
	[[ ${listen%:*} == 0.0.0.0 && -n "$lan_ip" ]] && echo "局域网访问 http://$lan_ip:$port"
	echo "启动 http://$listen （数据库 $dir/prod.db，外发已禁用，会话令牌 $dir/token）"
	AIROPSCAT_SECRET_KEY="$secret" AIROPSCAT_DB="$dir/prod.db" AIROPSCAT_LISTEN="$listen" \
		AIROPSCAT_BACKUP_DIR="$dir/backup" AIROPSCAT_SCRIPTS_DIR="$scripts_dir" \
		AIROPSCAT_LOCAL_DASHBOARD_FILE="$dir/dashboard.json" \
		AIROPSCAT_TASKS_DISABLED=1 AIROPSCAT_OUTBOUND_DISABLED=1 \
		exec go run ./cmd/airopscat
fi

log_file="$dir/run.log"
: > "$log_file"
AIROPSCAT_SECRET_KEY="$secret" AIROPSCAT_DB="$dir/prod.db" AIROPSCAT_LISTEN="$listen" \
	AIROPSCAT_BACKUP_DIR="$dir/backup" AIROPSCAT_SCRIPTS_DIR="$scripts_dir" \
	AIROPSCAT_LOCAL_DASHBOARD_FILE="$dir/dashboard.json" \
	AIROPSCAT_TASKS_DISABLED=1 AIROPSCAT_OUTBOUND_DISABLED=1 \
	nohup go run ./cmd/airopscat >"$log_file" 2>&1 </dev/null &
runner_pid=$!
ready=0
for ((i=0; i<150; i++)); do
	if ! kill -0 "$runner_pid" 2>/dev/null; then
		echo "本地实例提前退出，日志尾部：" >&2
		tail -n 30 "$log_file" >&2 || true
		exit 1
	fi
	if lsof -tiTCP:"$port" -sTCP:LISTEN >/dev/null 2>&1 && [[ $(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/healthz" || true) == 200 ]]; then
		ready=1
		break
	fi
	sleep 0.2
done
if (( ! ready )); then
	echo "等待本地实例就绪超时，日志尾部：" >&2
	tail -n 30 "$log_file" >&2 || true
	kill "$runner_pid" 2>/dev/null || true
	exit 1
fi
listen_pid=$(lsof -tiTCP:"$port" -sTCP:LISTEN 2>/dev/null | head -n 1)
[[ ${listen%:*} == 0.0.0.0 && -n "$lan_ip" ]] && echo "局域网访问 http://$lan_ip:$port"
echo "已就绪 http://127.0.0.1:$port （PID ${listen_pid}，外发已禁用，日志 ${log_file}）"
