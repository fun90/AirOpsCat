package deploy

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fun90/airopscat/internal/store"
)

// InstallScanGuard 将发布包配套的防护文件下发到受管主机，用已保存的 SSH 主机指纹校验连接。
func (d *Deployer) InstallScanGuard(ctx context.Context, directory string, report io.Writer, onlyID ...int64) error {
	banHours := store.SecurityBanHours(ctx, d.DB)
	var script strings.Builder
	script.WriteString(`set -eu; umask 077; dir=$(mktemp -d); trap 'rm -rf "$dir"' EXIT; `)
	for _, name := range []string{"install.sh", "ports.nft.in", "reality.conf.in", "export-bans.py"} {
		content, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return err
		}
		script.WriteString("printf %s " + shQuote(string(content)) + ` > "$dir/` + name + `"; `)
	}
	banEnv := fmt.Sprintf("AIROPSCAT_SCAN_BAN_HOURS=%d", banHours)
	script.WriteString(`if [ "$(id -u)" = 0 ]; then ` + banEnv + ` bash "$dir/install.sh"; else sudo -n env ` + banEnv + ` "SSH_CONNECTION=${SSH_CONNECTION:-}" bash "$dir/install.sh"; fi`)
	query := `SELECT id FROM server WHERE external_server=0 AND disabled=0`
	var args []any
	if len(onlyID) > 0 {
		query += ` AND id=?`
		args = append(args, onlyID[0])
	}
	rows, err := d.DB.QueryContext(ctx, query+` ORDER BY id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if len(ids) == 0 {
		return fmt.Errorf("未找到启用的受管服务器")
	}
	failures := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := d.installScanGuard(ctx, id, script.String()); err != nil {
			failures++
			fmt.Fprintf(report, "服务器 %d：%v\n", id, err)
			continue
		}
		fmt.Fprintf(report, "服务器 %d：已启用扫描防护\n", id)
	}
	if failures > 0 {
		return fmt.Errorf("%d 台服务器未完成部署", failures)
	}
	return nil
}

func (d *Deployer) installScanGuard(ctx context.Context, id int64, script string) error {
	t, err := store.SSHTargetByID(ctx, d.DB, id)
	if err != nil {
		return err
	}
	if t == nil || t.Disabled || t.External || t.AuthType != "KEY" || t.HostKey == "" {
		return fmt.Errorf("需要启用的受管资产、密钥凭据和已验证的主机指纹")
	}
	remote, err := d.Dial(ctx, t)
	if err != nil {
		return err
	}
	defer remote.Close()
	return checkedRun(ctx, remote, "bash -c "+shQuote(script))
}
