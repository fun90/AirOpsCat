#!/usr/bin/env bash
# 在受管主机本机安装独立的 nftables 扫描检测和可选的 REALITY 日志封禁。
set -euo pipefail
export PATH=/usr/sbin:/usr/bin:/sbin:/bin
(( EUID == 0 )) || { echo '需要 root 权限' >&2; exit 1; }
base=$(cd -- "$(dirname -- "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
exec 9>/run/airopscat-scan-guard.lock
flock -x -w 30 9
export DEBIAN_FRONTEND=noninteractive
apt_opts=(-o Acquire::Retries=0 -o Acquire::http::Timeout=8 -o Acquire::https::Timeout=8 -o DPkg::Lock::Timeout=30)
install_packages() {
  if ! apt-get "${apt_opts[@]}" install -y "$@" >&2; then
    apt-get "${apt_opts[@]}" update -q >&2
    apt-get "${apt_opts[@]}" install -y "$@" >&2
  fi
}
ban_hours="${AIROPSCAT_SCAN_BAN_HOURS:-6}"
[[ $ban_hours =~ ^[1-9][0-9]*$ ]] && (( ban_hours <= 720 )) || { echo "封禁时长无效：$ban_hours（需为 1-720 的整数小时）" >&2; exit 1; }
command -v python3 >/dev/null || install_packages python3
ports=$(sshd -T | awk '$1 == "port" {print $2}')
# 包含 socket activation 或端口映射下当前实际接收管理连接的本地端口。
if [[ -n ${SSH_CONNECTION:-} ]]; then read -r _ _ _ local_port <<< "$SSH_CONNECTION"; ports+=$'\n'"$local_port"; fi
while read -r port; do [[ $port =~ ^[0-9]+$ ]] && ((port>0 && port<=65535)) || exit 1; done <<< "$ports"
ports=$(sort -nu <<< "$ports" | paste -sd, -)
sed -e "s/SSH_PORTS/$ports/" -e "s/BAN_HOURS/${ban_hours}h/" "$base/ports.nft.in" > "$work/ports.nft"
config=/etc/sing-box/config.json
if [[ -f $config ]]; then
  python3 - "$config" "$base/reality.conf.in" "$work" "$ban_hours" <<'PY'
import json, pathlib, re, sys
config = json.loads(pathlib.Path(sys.argv[1]).read_text())
ban_hours = int(sys.argv[4])
ports, tags = set(), set()
for inbound in config.get('inbounds', []):
    if inbound.get('type') != 'vless' or not inbound.get('tls', {}).get('reality', {}).get('enabled'):
        continue
    tag, port = inbound.get('tag'), inbound.get('listen_port')
    if not isinstance(tag, str) or not re.fullmatch(r'[\w.-]+', tag) or type(port) is not int or not 1 <= port <= 65535:
        raise SystemExit('REALITY 入站标签或端口无效')
    ports.add(port)
    tags.add(re.escape(tag))
if ports:
    logfile = config.get('log', {}).get('output', '')
    if not re.fullmatch(r'/[\w./-]+', logfile) or not pathlib.Path(logfile).is_file():
        raise SystemExit('未找到 sing-box 配置指定的日志文件')
    work = pathlib.Path(sys.argv[3])
    template = pathlib.Path(sys.argv[2]).read_text()
    (work / 'filter.conf').write_text(template.replace('REALITY_TAGS', '|'.join(sorted(tags))))
    (work / 'jail.local').write_text('[airopscat-reality]\nenabled = true\nfilter = airopscat-reality\nbackend = polling\nusedns = no\nlogpath = ' + logfile + ' tail\nport = ' + ','.join(map(str, sorted(ports))) + '\nbanaction = nftables-multiport\nmaxretry = 8\nfindtime = 2m\nbantime = ' + str(ban_hours) + 'h\n')
PY
fi
packages=()
command -v nft >/dev/null || packages+=(nftables)
if [[ -f $work/jail.local ]] && ! command -v fail2ban-client >/dev/null; then packages+=(fail2ban); fi
if (( ${#packages[@]} )); then install_packages "${packages[@]}"; fi
# 通过单个事务替换自有表，不清空 INPUT 链或第三方规则。
if nft list table inet airopscat_scan >/dev/null 2>&1; then echo 'delete table inet airopscat_scan' > "$work/apply"; else : > "$work/apply"; fi
cat "$work/ports.nft" >> "$work/apply"
nft -c -f "$work/apply"
install -d -m 0755 /etc/airopscat
unit=/etc/systemd/system/airopscat-scan-guard.service
cat > "$work/unit" <<'UNIT'
[Unit]
Description=AirOpsCat 端口扫描防护
After=nftables.service netfilter-persistent.service
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/bin/sh -ec '/usr/sbin/nft list table inet airopscat_scan >/dev/null 2>&1 || /usr/sbin/nft -f /etc/airopscat/scan-guard.nft'
[Install]
WantedBy=multi-user.target
UNIT
if ! cmp -s "$work/ports.nft" /etc/airopscat/scan-guard.nft || ! nft list table inet airopscat_scan >/dev/null 2>&1; then nft -f "$work/apply"; fi
install -m 0644 "$work/ports.nft" /etc/airopscat/scan-guard.nft
install -m 0644 "$work/unit" "$unit"
systemctl daemon-reload
systemctl enable --now airopscat-scan-guard.service
if [[ -f $work/jail.local ]]; then
  filter=/etc/fail2ban/filter.d/airopscat-reality.conf
  jail=/etc/fail2ban/jail.d/airopscat-reality.local
  # Debian 的内置 sshd jail 可能仍指向缺失的 auth.log。只在检测到这个错误时改用 journal。
  if ! fail2ban-client -t > "$work/fail2ban-check" 2>&1; then
    if grep -Fq 'Have not found any log file for sshd jail' "$work/fail2ban-check" && /usr/bin/python3 -c 'from systemd import journal'; then
      printf '[sshd]\nbackend = systemd\n' > "$work/journal.local"
      install -m 0644 "$work/journal.local" /etc/fail2ban/jail.d/99-airopscat-sshd-journal.local
      if ! fail2ban-client -t >&2; then
        rm -f /etc/fail2ban/jail.d/99-airopscat-sshd-journal.local
        exit 1
      fi
    else
      cat "$work/fail2ban-check" >&2
      exit 1
    fi
  fi
  if [[ -f $filter ]]; then cp -p "$filter" "$work/old-filter"; fi
  if [[ -f $jail ]]; then cp -p "$jail" "$work/old-jail"; fi
  install -m 0644 "$work/filter.conf" "$filter"
  install -m 0644 "$work/jail.local" "$jail"
  wait_fail2ban() {
    local attempt
    for ((attempt=0; attempt<20; attempt++)); do
      if fail2ban-client ping >/dev/null 2>&1; then return 0; fi
      sleep 1
    done
    journalctl -u fail2ban -n 12 --no-pager -o cat >&2
    return 1
  }
  if ! { fail2ban-client -t && systemctl enable --now fail2ban && wait_fail2ban && fail2ban-client reload && fail2ban-client status airopscat-reality; } >&2; then
    if [[ -f $work/old-filter ]]; then mv "$work/old-filter" "$filter"; else rm -f "$filter"; fi
    if [[ -f $work/old-jail ]]; then mv "$work/old-jail" "$jail"; else rm -f "$jail"; fi
    if systemctl is-active --quiet fail2ban; then fail2ban-client reload >&2; fi
    echo 'REALITY 规则验证失败，已恢复原有规则' >&2
    exit 1
  fi
elif [[ -f /etc/fail2ban/jail.d/airopscat-reality.local ]]; then
  rm -f /etc/fail2ban/jail.d/airopscat-reality.local
  fail2ban-client reload
fi
exporter=/usr/local/libexec/airopscat-export-scan-bans
install -D -m 0755 "$base/export-bans.py" "$exporter"
cat > /etc/systemd/system/airopscat-export-scan-bans.service <<'UNIT'
[Unit]
Description=AirOpsCat 封禁状态快照
After=airopscat-scan-guard.service fail2ban.service
[Service]
Type=oneshot
ExecStart=/usr/local/libexec/airopscat-export-scan-bans
UNIT
cat > /etc/systemd/system/airopscat-export-scan-bans.timer <<'UNIT'
[Unit]
Description=定期刷新 AirOpsCat 封禁状态
[Timer]
OnActiveSec=10s
OnUnitActiveSec=30s
AccuracySec=5s
[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload
systemctl start airopscat-export-scan-bans.service
systemctl enable --now airopscat-export-scan-bans.timer