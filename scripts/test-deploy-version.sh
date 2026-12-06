#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/.." && pwd)
mock=$(mktemp -d)
trap 'rm -rf -- "$mock"' EXIT
cat > "$mock/ssh" <<'SH'
#!/usr/bin/env bash
set -eu
while [[ "$1" == -o ]]; do shift 2; done
[[ "$#" == 2 && "$1" == mock ]] || exit 65
command=$2
case "$command" in
    'test "$(id -u)" -eq 0')
        echo root >> "$CALLS"
        test "$CASE" != nonroot
        ;;
    "bash -s -- 'v1.2.3'")
        echo install >> "$CALLS"
        cmp -s "$INSTALLER" -
        test "$CASE" != install_failed
        ;;
    'systemctl is-active airopscat.service && curl --fail --silent http://127.0.0.1:8080/healthz')
        systemctl() { echo active >> "$CALLS"; test "$CASE" != inactive; }
        curl() { echo health >> "$CALLS"; test "$CASE" != unhealthy; }
        eval "$command"
        ;;
    'journalctl '* )
        echo version >> "$CALLS"
        if [[ "$CASE" == wrong_version ]]; then echo v0.0.0; else echo v1.2.3; fi
        ;;
    *) exit 65 ;;
esac
SH
chmod +x "$mock/ssh"
export PATH="$mock:$PATH" AIROPSCAT_DEPLOY_HOST=mock INSTALLER="$repo/deploy/install.sh" CALLS="$mock/calls"

check() {
    local scenario=$1 expected_status=$2 expected_calls=$3 status=0
    : > "$CALLS"
    CASE=$scenario bash "$repo/deploy/deploy-version.sh" v1.2.3 || status=$?
    if [[ "$status" != "$expected_status" || "$(paste -sd' ' "$CALLS")" != "$expected_calls" ]]; then
        echo "部署检查结果不符：$scenario（状态 $status，阶段 $(paste -sd' ' "$CALLS")）" >&2
        exit 1
    fi
}

check healthy 0 'root install active health version'
check nonroot 1 'root'
check install_failed 1 'root install'
check inactive 1 'root install active'
check unhealthy 1 'root install active health'
check wrong_version 1 'root install active health version'
