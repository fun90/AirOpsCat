#!/usr/bin/env python3
"""导出当前封禁快照，供 AirOpsCat 读取。"""
import grp
import ipaddress
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time


def run(*args):
    return subprocess.check_output(args, text=True, timeout=8)


active = {"端口扫描": set()}
for item in json.loads(run("nft", "-j", "list", "table", "inet", "airopscat_scan"))["nftables"]:
    entry = item.get("set", {})
    if entry.get("name") not in ("ban4", "ban6"):
        continue
    for elem in entry.get("elem", []):
        addr = elem if isinstance(elem, str) else elem.get("elem", {}).get("val")
        if isinstance(addr, str):
            active["端口扫描"].add(str(ipaddress.ip_address(addr)))

try:
    gid = grp.getgrnam("airopscat").gr_gid
except KeyError:
    gid = 0
with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir="/run", prefix=".airopscat-scan-", delete=False) as out:
    try:
        os.fchown(out.fileno(), 0, gid)
        os.fchmod(out.fileno(), 0o640)
        json.dump({"time": int(time.time()), "bans": {kind: sorted(ips) for kind, ips in active.items()}}, out, ensure_ascii=False)
        out.flush()
        os.replace(out.name, "/run/airopscat-scan-bans.json")
    finally:
        Path(out.name).unlink(missing_ok=True)
