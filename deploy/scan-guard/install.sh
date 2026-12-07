#!/usr/bin/env bash
# 在受管主机本机安装独立的 nftables 扫描检测。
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
packages=()
command -v nft >/dev/null || packages+=(nftables)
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