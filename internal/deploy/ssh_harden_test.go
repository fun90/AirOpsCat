package deploy

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fun90/airopscat/internal/crypto"
	"github.com/fun90/airopscat/internal/store"
	"golang.org/x/crypto/ssh"
)

func migrationKey(t *testing.T) string {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(key, "")
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(block))
}

func TestHardeningProbesLiveAuthMethods(t *testing.T) {
	for _, method := range []string{"key", "password", "interactive", "none"} {
		t.Run(method, func(t *testing.T) {
			port, _, _, hk := startSSHServer(t, func(cfg *ssh.ServerConfig) {
				if method != "password" {
					cfg.PasswordCallback = nil
				}
				cfg.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }
				cfg.NoClientAuth = method == "none"
				if method == "interactive" {
					cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, ask ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
						_, err := ask(c.User(), "", []string{"Password?"}, []bool{false})
						return nil, err
					}
				}
			})
			c, _ := crypto.New(make([]byte, 32))
			secret, _ := c.Encrypt(migrationKey(t))
			d := NewDeployer(nil, c, nil)
			r, err := d.verifyKeyOnly(context.Background(), &store.SSHTarget{IP: "127.0.0.1", Port: port, Auth: secret, HostKey: ssh.FingerprintSHA256(hk.PublicKey())})
			if r != nil {
				r.Close()
			}
			if (err == nil) != (method == "key") {
				t.Fatalf("%s: %v", method, err)
			}
		})
	}
}

type migrationRemote struct {
	Remote
	ready     chan struct{}
	confirmed chan struct{}
	mu        sync.Mutex
	hardenCmd string
}

func (m *migrationRemote) Run(ctx context.Context, cmd string) (string, string, int, error) {
	if strings.HasPrefix(cmd, "test -d ") {
		select {
		case <-m.ready:
			return "", "", 0, nil
		default:
			return "", "", 1, nil
		}
	}
	m.mu.Lock()
	m.hardenCmd = cmd
	m.mu.Unlock()
	close(m.ready)
	select {
	case <-m.confirmed:
		return "", "", 0, nil
	case <-ctx.Done():
		return "", "", -1, ctx.Err()
	}
}

func TestHardeningPersistsVerifiedKeyAndSkipsOnRetry(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	m := &migrationRemote{Remote: &fakeRemote{&fakeHost{}}, ready: make(chan struct{}), confirmed: make(chan struct{})}
	var once sync.Once
	port, _, _, hk := startSSHServer(t, func(cfg *ssh.ServerConfig) {
		cfg.PasswordCallback = nil
		cfg.PublicKeyCallback = func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) {
			once.Do(func() { close(m.confirmed) })
			return nil, nil
		}
	})
	db := newTestDB(t)
	if err := store.EnsureSettings(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSettings(ctx, db, nil, map[string]string{store.SecurityBanHoursKey: "18"}); err != nil {
		t.Fatal(err)
	}
	sid := exec(t, db, `INSERT INTO server (ip, ssh_port, auth_type, host_key) VALUES ('127.0.0.1',?,'PASSWORD',?)`, port, ssh.FingerprintSHA256(hk.PublicKey()))
	c, _ := crypto.New(make([]byte, 32))
	d := NewDeployer(db, c, nil)
	d.Dial = func(context.Context, *store.SSHTarget) (Remote, error) { return m, nil }
	key := migrationKey(t)
	var log bytes.Buffer
	if err := d.HardenSSH(ctx, key, &log); err != nil {
		t.Fatal(err, log.String())
	}
	m.mu.Lock()
	cmd := m.hardenCmd
	m.mu.Unlock()
	if !strings.HasSuffix(cmd, " 18") {
		t.Fatalf("SSH 加固命令未传入配置的封禁时长：%s", cmd)
	}
	target, err := store.SSHTargetByID(ctx, db, sid)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := c.Decrypt(target.Auth)
	if err != nil || saved != key || target.AuthType != "KEY" {
		t.Fatal("已验证的密钥未加密保存")
	}
	if err := d.HardenSSH(ctx, key, &log); err != nil || !strings.Contains(log.String(), "跳过") {
		t.Fatal(err, log.String())
	}
}

func TestHardeningSkipsKeysAndKeepsPasswordOnFailure(t *testing.T) {
	db := newTestDB(t)
	id := addServer(t, db, false, false)
	exec(t, db, `INSERT INTO server (ip,auth_type,auth) VALUES ('192.0.2.2','KEY','original')`)
	c, _ := crypto.New(make([]byte, 32))
	d := NewDeployer(db, c, nil)
	host := &fakeHost{}
	var attempts []string
	d.Dial = func(ctx context.Context, target *store.SSHTarget) (Remote, error) {
		if target.ID != id {
			t.Fatal("不应连接密钥服务器")
		}
		attempts = append(attempts, target.AuthType)
		if target.AuthType == "PASSWORD" {
			return host.dial(ctx, target)
		}
		return nil, errors.New("拒绝密钥")
	}
	var report bytes.Buffer
	if err := d.HardenSSH(context.Background(), migrationKey(t), &report); err == nil {
		t.Fatal("应报告失败")
	}
	if strings.Join(attempts, ",") != "KEY,PASSWORD,KEY" || len(host.cmds) != 1 || !strings.Contains(report.String(), "跳过") {
		t.Fatalf("%v %s", attempts, report.String())
	}
	if count(t, db, `SELECT count(*) FROM server WHERE auth_type='PASSWORD' OR (auth_type='KEY' AND auth='original')`) != 2 {
		t.Fatal("凭据被修改")
	}
}
