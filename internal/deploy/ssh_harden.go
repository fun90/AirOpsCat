package deploy

import (
	"context"
	"crypto/rand"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fun90/airopscat/internal/store"
	"golang.org/x/crypto/ssh"
)

//go:embed ssh_harden.sh
var hardenScript string

// HardenSSH 在显式维护命令中串行处理资产，单台故障不阻塞后续主机。
func (d *Deployer) HardenSSH(ctx context.Context, privateKey string, report io.Writer, onlyID ...int64) error {
	signer, err := ssh.ParsePrivateKey([]byte(privateKey))
	if err != nil {
		return errors.New("无法读取 SSH 私钥，请提供 AirOpsCat 支持的无口令私钥")
	}
	public := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	encrypted, err := d.Cipher.Encrypt(privateKey)
	if err != nil {
		return err
	}
	query := `SELECT id FROM server WHERE external_server=0`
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
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if len(onlyID) > 0 && len(ids) == 0 {
		return errors.New("未找到指定的受管服务器")
	}
	var failures int
	for _, id := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		message, err := d.hardenServer(ctx, id, encrypted, public)
		if err != nil {
			failures++
			message = err.Error()
		}
		fmt.Fprintf(report, "服务器 %d：%s\n", id, message)
	}
	if failures > 0 {
		return fmt.Errorf("%d 台服务器未完成加固", failures)
	}
	return nil
}

func checkedRun(ctx context.Context, r Remote, cmd string) error {
	_, stderr, code, err := r.Run(ctx, cmd)
	if err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("远端退出码 %d：%s", code, strings.TrimSpace(stderr))
	}
	return nil
}

func (d *Deployer) hardenServer(ctx context.Context, id int64, encrypted, public string) (string, error) {
	t, err := store.SSHTargetByID(ctx, d.DB, id)
	if err != nil {
		return "", err
	}
	if t == nil {
		return "记录已移除", nil
	}
	if t.External {
		return "外部资产，跳过", nil
	}
	if t.AuthType == "KEY" {
		return "已使用密钥，跳过", nil
	}
	if t.AuthType != "PASSWORD" && t.AuthType != "" {
		return "", errors.New("未知认证类型")
	}
	candidate := *t
	candidate.AuthType = "KEY"
	candidate.Auth = encrypted
	// 优先尝试目标密钥，也可恢复上一次重载后、数据库更新前的中断。
	session, keyErr := d.Dial(ctx, &candidate)
	if keyErr != nil {
		if errors.Is(keyErr, ErrHostKeyMismatch) {
			return "", keyErr
		}
		password, err := d.Dial(ctx, t)
		if err != nil {
			return "", fmt.Errorf("密钥和原登录凭据均未通过连接验证：%w", err)
		}
		defer password.Close()
		if err := checkedRun(ctx, password, `set -eu; umask 077; mkdir -p "$HOME/.ssh"; f="$HOME/.ssh/authorized_keys"; touch "$f"; chmod 700 "$HOME/.ssh"; chmod 600 "$f"; grep -Fqx -- `+shQuote(public)+` "$f" || printf '\n%s\n' `+shQuote(public)+` >> "$f"`); err != nil {
			return "", err
		}
		session, err = d.Dial(ctx, &candidate)
		if err != nil {
			return "", fmt.Errorf("新密钥验证失败，保留密码登录：%w", err)
		}
	}
	defer session.Close()
	if err := d.applySSHPolicy(ctx, session, &candidate); err != nil {
		return "", err
	}
	res, err := d.DB.ExecContext(ctx, `UPDATE server SET auth_type='KEY', auth=?, update_time=? WHERE id=? AND coalesce(auth_type,'PASSWORD')=? AND coalesce(auth,'')=? AND ip=? AND coalesce(ssh_port,22)=? AND coalesce(username,'')=?`, encrypted, store.FormatTime(d.now()), id, t.AuthType, t.Auth, t.IP, t.Port, t.Username)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", errors.New("服务器记录已变更，请核对凭据")
	}
	return "已验证密钥登录并关闭密码登录", nil
}

// 重载后的新 SSH 连接才能确认策略。未收到确认时，远端脚本自行恢复旧配置。
func (d *Deployer) applySSHPolicy(ctx context.Context, session Remote, target *store.SSHTarget) error {
	banHours := store.SecurityBanHours(ctx, d.DB)
	marker := "/run/airopscat-ssh-" + rand.Text()
	root := `as_root() { if [ "$(id -u)" = 0 ]; then "$@"; else sudo -n "$@"; fi; }; `
	command := root + `set -- $SSH_CONNECTION; as_root bash -c ` + shQuote(hardenScript) + ` -- "$4" ` + shQuote(marker) + fmt.Sprintf(" %d", banHours)
	done := make(chan error, 1)
	go func() { done <- checkedRun(ctx, session, command) }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			if err == nil {
				return errors.New("远端未等待密钥复验")
			}
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_, _, code, err := session.Run(ctx, "test -d "+shQuote(marker))
			if err != nil {
				return err
			}
			if code != 0 {
				continue
			}
			verify, err := d.verifyKeyOnly(ctx, target)
			if err != nil {
				return fmt.Errorf("重载后密钥复验失败：%w", err)
			}
			err = checkedRun(ctx, verify, root+"as_root touch "+shQuote(marker+"/confirmed"))
			verify.Close()
			if err != nil {
				return err
			}
			return <-done
		}
	}
}
