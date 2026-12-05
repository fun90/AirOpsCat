// AirOpsCat 主程序：读取环境变量、打开数据库、启动 HTTP 服务。
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/crypto"
	"github.com/fun90/airopscat/internal/dbbackup"
	"github.com/fun90/airopscat/internal/deploy"
	"github.com/fun90/airopscat/internal/dns"
	"github.com/fun90/airopscat/internal/store"
	"github.com/fun90/airopscat/internal/web"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		slog.Error("启动失败", "err", err)
		os.Exit(1)
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func run() error {
	secret := os.Getenv("AIROPSCAT_SECRET_KEY")
	if len(secret) < crypto.MinSecretLen {
		return fmt.Errorf("AIROPSCAT_SECRET_KEY 必须是至少 %d 个字符的随机串（可用 openssl rand -base64 48 生成）", crypto.MinSecretLen)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbPath := env("AIROPSCAT_DB", "/var/lib/airopscat/airopscat.db")
	if len(os.Args) > 1 && (os.Args[1] == "harden-ssh" || os.Args[1] == "scan-guard") {
		if len(os.Args) < 3 || len(os.Args) > 4 {
			return errors.New("用法：airopscat harden-ssh <SSH 私钥文件> [服务器 ID] 或 airopscat scan-guard <防护文件目录> [服务器 ID]")
		}
		var ids []int64
		if len(os.Args) == 4 {
			id, err := strconv.ParseInt(os.Args[3], 10, 64)
			if err != nil || id <= 0 {
				return errors.New("服务器 ID 无效")
			}
			ids = append(ids, id)
		}
		if os.Getenv("AIROPSCAT_OUTBOUND_DISABLED") == "1" {
			return errors.New("已禁用外发连接")
		}
		field, err := crypto.New(crypto.DeriveKey(secret, "field"))
		if err != nil {
			return err
		}
		db, err := store.OpenExisting(ctx, dbPath)
		if err != nil {
			return err
		}
		defer db.Close()
		d := deploy.NewDeployer(db, field, nil)
		d.CommandTimeout = 5 * time.Minute
		if os.Args[1] == "scan-guard" {
			return d.InstallScanGuard(ctx, os.Args[2], os.Stdout, ids...)
		}
		key, err := os.ReadFile(os.Args[2])
		if err != nil {
			return err
		}
		return d.HardenSSH(ctx, string(key), os.Stdout, ids...)
	}
	db, err := store.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := store.EnsureSettings(ctx, db); err != nil {
		return err
	}
	if err := ensureAdmin(ctx, db); err != nil {
		return err
	}

	a := auth.NewService(db, crypto.DeriveKey(secret, "session"), crypto.DeriveKey(secret, "csrf"))
	field, err := crypto.New(crypto.DeriveKey(secret, "field"))
	if err != nil {
		return err
	}
	srv, err := web.New(db, a, field)
	if err != nil {
		return err
	}
	srv.Version = version
	srv.IntroStaticDir = env("AIROPSCAT_INTRO_STATIC_DIR", filepath.Join(filepath.Dir(dbPath), "intro-static"))
	if err := srv.RebuildIntroStatic(ctx); err != nil {
		slog.Warn("预热产品介绍页静态缓存失败", "err", err)
	}
	hs := &http.Server{
		Addr:              env("AIROPSCAT_LISTEN", "127.0.0.1:8080"),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	ln, err := net.Listen("tcp", hs.Addr)
	if err != nil {
		return err
	}
	srv.Backup = &dbbackup.Manager{DB: db, Dir: env("AIROPSCAT_BACKUP_DIR", "/var/lib/airopscat/backup")}
	outboundOff := os.Getenv("AIROPSCAT_OUTBOUND_DISABLED") == "1"
	deploy.OutboundDisabled, dns.OutboundDisabled = outboundOff, outboundOff
	srv.NotifyDisabled = outboundOff || os.Getenv("AIROPSCAT_NOTIFY_DISABLED") == "1"
	if outboundOff {
		srv.LocalDashboardFile = os.Getenv("AIROPSCAT_LOCAL_DASHBOARD_FILE")
	}
	srv.DNSAutoDomains = os.Getenv("AIROPSCAT_DNS_AUTO_DOMAINS")
	srv.ScriptDir = os.Getenv("AIROPSCAT_SCRIPTS_DIR")
	srv.MonitorServers = os.Getenv("AIROPSCAT_MONITOR_SERVERS")
	srv.TrafficServers = os.Getenv("AIROPSCAT_TRAFFIC_SERVERS")
	if os.Getenv("AIROPSCAT_TASKS_DISABLED") != "1" {
		srv.StartTasks(ctx)
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	slog.Info("AirOpsCat 已启动", "version", version, "listen", hs.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	// systemd TimeoutStopSec=30：HTTP 关停与等待后台部署并行，部署最多等 20 秒，超时则中断并落库结果。
	deployCtx, cancelDeploy := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancelDeploy()
	deployDone := make(chan error, 1)
	go func() { deployDone <- srv.ShutdownDeploys(deployCtx) }()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = hs.Shutdown(shutdownCtx)
	if derr := <-deployDone; derr != nil {
		slog.Warn("后台部署未正常结束", "err", derr)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ensureAdmin 只在空库（一个用户都没有）时创建首个管理员；已有用户但没有管理员视为数据异常，拒绝启动而不是自动提权。
func ensureAdmin(ctx context.Context, db *sql.DB) error {
	total, admins, err := store.CountUsers(ctx, db)
	if err != nil {
		return err
	}
	if admins > 0 {
		return nil
	}
	if total > 0 {
		return errors.New("库中有用户但没有 ADMIN，请检查数据后手动修复")
	}
	email := env("AIROPSCAT_ADMIN_EMAIL", "admin@airopscat.local")
	password := os.Getenv("AIROPSCAT_ADMIN_PASSWORD")
	if password == "" {
		return errors.New("首次初始化必须设置 AIROPSCAT_ADMIN_PASSWORD")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := store.CreateUser(ctx, db, email, hash, "ADMIN", "管理员"); err != nil {
		return err
	}
	slog.Info("已创建初始管理员", "email", email)
	return nil
}
