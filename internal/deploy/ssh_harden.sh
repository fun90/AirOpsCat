#!/usr/bin/env bash
# 由迁移命令在独立密钥连接上执行，参数为服务端实际接收 SSH 的端口。
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
port=$1
marker=$2
ban_hours=${3:-6}
[[ $port =~ ^[0-9]+$ ]] && (( port > 0 && port <= 65535 )) || exit 1
[[ $ban_hours =~ ^[1-9][0-9]*$ ]] && (( ban_hours <= 720 )) || exit 1
systemctl is-active --quiet ssh.service || { echo '需要运行中的 Debian/Ubuntu ssh.service' >&2; exit 1; }
exec 9>/run/airopscat-ssh-hardening.lock
flock -x -w 30 9 || { echo '已有 SSH 加固任务持锁' >&2; exit 1; }
sshd -t
# 此流程管理默认配置文件。自定义守护进程参数和条件认证策略需单独核查。
pid=$(systemctl show ssh.service -p MainPID --value)
if [[ -s /etc/default/ssh ]]; then source /etc/default/ssh; fi
[[ -z ${SSHD_OPTS:-} && $(readlink -f "/proc/$pid/exe") == /usr/sbin/sshd ]] || { echo 'SSH 服务使用自定义启动参数或程序' >&2; exit 1; }
python3 - <<'PY'
import glob, os, shlex

def inspect(path, stack):
    if path in stack:
        raise SystemExit('sshd Include 循环')
    with open(path) as config:
        for line in config:
            words = shlex.split(line, comments=True)
            if not words:
                continue
            name, _, value = words[0].partition('=')
            if name.lower() == 'match':
                raise SystemExit('检测到 Match 条件配置，需单独审核')
            if name.lower() == 'include':
                for pattern in ([value] if value else []) + words[1:]:
                    for child in glob.glob(os.path.join('/etc/ssh', pattern)):
                        inspect(child, stack + [path])
inspect('/etc/ssh/sshd_config', [])
PY
# SSH 认证切换无需下载软件；已有 Fail2ban 时一并配置 sshd 封禁。
if command -v fail2ban-client >/dev/null && command -v nft >/dev/null && /usr/bin/python3 -c 'from systemd import journal' 2>/dev/null; then
  enable_jail=1
else
  enable_jail=0
fi
jail=/etc/fail2ban/jail.d/99-airopscat-sshd.local
work=$(mktemp -d)
policy=/etc/ssh/sshd_config.d/00-airopscat-key-only.conf
rollback() {
  status=$?
  if (( status != 0 )) && [[ -e $work/installed ]]; then
    if [[ -e $work/original ]]; then cp -p "$work/original" "$policy"; else rm -f "$policy"; fi
    sshd -t && systemctl reload ssh.service
  fi
  if (( status != 0 )) && [[ -e $work/jail-installed ]]; then
    if [[ -e $work/jail-original ]]; then cp -p "$work/jail-original" "$jail"; else rm -f "$jail"; fi
    if systemctl is-active --quiet fail2ban; then fail2ban-client reload >&2; fi
  fi
  rm -rf "$work" "$marker"
}
trap rollback EXIT
trap 'exit 1' HUP TERM INT
if (( enable_jail )); then
cat > "$work/jail" <<EOF
[sshd]
enabled = true
backend = systemd
port = $port
banaction = nftables-multiport
maxretry = 5
findtime = 10m
bantime = ${ban_hours}h
EOF
if [[ -f $jail ]]; then cp -p "$jail" "$work/jail-original"; fi
touch "$work/jail-installed"
install -m 0644 "$work/jail" "$jail"
fail2ban-client -t >&2
systemctl enable --now fail2ban >&2
fail2ban-client reload >&2
fail2ban-client status sshd >&2
fi
cat > "$work/policy" <<'EOF'
PubkeyAuthentication yes
PasswordAuthentication no
KbdInteractiveAuthentication no
AuthenticationMethods publickey
EOF
if [[ -f $policy ]]; then cp -p "$policy" "$work/original"; fi
install -d -m 0755 /etc/ssh/sshd_config.d
touch "$work/installed"
install -m 0644 "$work/policy" "$policy"
sshd -t
sshd -T > "$work/effective"
for setting in 'pubkeyauthentication yes' 'passwordauthentication no' 'kbdinteractiveauthentication no' 'authenticationmethods publickey'; do
  grep -Fxq "$setting" "$work/effective" || { echo "SSH 生效配置未通过检查：$setting" >&2; exit 1; }
done
systemctl reload ssh.service
mkdir -m 0700 "$marker"
for ((attempt=0; attempt<90; attempt++)); do
  [[ ! -f $marker/confirmed ]] || exit 0
  sleep 1
done
echo '等待新密钥连接确认超时，恢复 SSH 配置' >&2
exit 1
