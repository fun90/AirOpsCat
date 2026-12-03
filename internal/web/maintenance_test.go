package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fun90/airopscat/internal/crypto"
	"github.com/fun90/airopscat/internal/deploy"
	"github.com/fun90/airopscat/internal/maintenance"
	"github.com/fun90/airopscat/internal/store"
)

type maintenanceRemote struct {
	calls []string
	fail  bool
	env   []byte
}

func (f *maintenanceRemote) Run(_ context.Context, c string) (string, string, int, error) {
	f.calls = append(f.calls, c)
	if strings.Contains(c, "mktemp") {
		return "/tmp/airopscat-maintenance.Test123", "", 0, nil
	}
	if f.fail {
		return "", "", 12, nil
	}
	return "", "", 0, nil
}
func (f *maintenanceRemote) WriteFile(_ context.Context, path string, body []byte) error {
	if strings.HasSuffix(path, "/env") {
		f.env = append([]byte(nil), body...)
	}
	return nil
}
func (f *maintenanceRemote) Close() error { return nil }
func TestMaintenanceFlow(t *testing.T) {
	_, a := newTestServer(t)
	field, _ := crypto.New(crypto.DeriveKey("0123456789abcdef0123456789abcdef", "field"))
	s, err := New(a.DB, a, field)
	if err != nil {
		t.Fatal(err)
	}
	s.ScriptDir = t.TempDir()
	os.WriteFile(filepath.Join(s.ScriptDir, "01-test.sh"), []byte("# @title: 测试\necho ok\n"), 0600)
	os.WriteFile(filepath.Join(s.ScriptDir, "99-smoke.sh"), []byte("# @title: 冒烟\n# @reboot-prompt: true\nexit 0\n"), 0600)
	script, _ := maintenance.Read(s.ScriptDir, "01-test.sh")
	token, _ := field.Encrypt("secret-token")
	if _, err := a.DB.Exec(`INSERT INTO system_config(config_key,config_value,group_key)VALUES('airopscat.api.token',?,'open')`, token); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO server(id,ip,name)VALUES(1,'192.0.2.1','测试')`); err != nil {
		t.Fatal(err)
	}
	remote := &maintenanceRemote{}
	dials := 0
	s.MaintenanceDeployer.Dial = func(context.Context, *store.SSHTarget) (deploy.Remote, error) { dials++; return remote, nil }
	h := s.Handler()
	c := login(t, h, "admin@example.com")
	csrf := a.CSRFToken(c.Value)
	v := url.Values{"csrf": {csrf}, "server_id": {"1"}, "script": {script.Name}, "hash": {script.Hash}, "confirm": {"run"}}
	if w := do(h, "GET", "/admin/maintenance", nil, c, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "预览脚本") ||
		!strings.Contains(w.Body.String(), `href="/admin/servers" class="btn btn-icon btn-ghost-secondary page-back" aria-label="返回"`) ||
		!strings.Contains(w.Body.String(), `value="99-smoke.sh" data-hash="`) || strings.Count(w.Body.String(), "data-reboot-prompt") != 1 {
		t.Fatal("维护页应包含返回按钮且只为声明 @reboot-prompt 的脚本标记重启确认", w.Code)
	}
	editBack := navURL("/admin/servers/1/edit", "/admin/servers")
	if w := do(h, "GET", navURL("/admin/maintenance?server_id=1", editBack), nil, c, nil); w.Code != 200 ||
		!strings.Contains(w.Body.String(), `href="`+editBack+`" class="btn btn-icon btn-ghost-secondary page-back" aria-label="返回"`) {
		t.Fatal("维护页应保留传入的返回地址", w.Code)
	}
	noCSRF := url.Values{"server_id": {"1"}}
	if w := do(h, "POST", "/admin/maintenance/run", noCSRF, c, nil); w.Code != 403 {
		t.Fatal(w.Code)
	}
	v.Set("confirm", "")
	if w := do(h, "POST", "/admin/maintenance/run", v, c, nil); w.Code != 422 {
		t.Fatal(w.Code)
	}
	v.Set("confirm", "run")
	v.Set("hash", "wrong")
	if w := do(h, "POST", "/admin/maintenance/run", v, c, nil); w.Code != 409 {
		t.Fatal(w.Code)
	}
	v.Set("hash", script.Hash)
	a.DB.Exec(`UPDATE server SET external_server=1 WHERE id=1`)
	if w := do(h, "POST", "/admin/maintenance/run", v, c, nil); w.Code != 422 {
		t.Fatal(w.Code)
	}
	if dials != 0 {
		t.Fatal("校验失败不得连接")
	}
	a.DB.Exec(`UPDATE server SET external_server=0 WHERE id=1`)
	if w := do(h, "POST", "/admin/maintenance/run", v, c, nil); w.Code != http.StatusSeeOther {
		t.Fatal(w.Code, w.Body.String())
	}
	if dials != 1 {
		t.Fatal(dials)
	}
	var detail string
	a.DB.QueryRow(`SELECT detail FROM system_log WHERE category='MAINTENANCE'`).Scan(&detail)
	if !strings.Contains(detail, script.Hash) || strings.Contains(detail, "secret-token") {
		t.Fatal(detail)
	}
	headers := map[string]string{"Accept": "application/json"}
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 200 || !strings.Contains(w.Body.String(), `"success":true`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if err := os.WriteFile(filepath.Join(s.ScriptDir, "04-certificates-acme.sh"), []byte("# @title: ACME\necho ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	acme, err := maintenance.Read(s.ScriptDir, "04-certificates-acme.sh")
	if err != nil {
		t.Fatal(err)
	}
	v.Set("script", acme.Name)
	v.Set("hash", acme.Hash)
	before := dials
	for _, email := range []string{"", "invalid", "test@localhost", "Name <test@example.test>", "test@example.test\nextra"} {
		v.Set("acme_email", email)
		if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 422 {
			t.Fatal("无效邮箱未拒绝", w.Code)
		}
	}
	if dials != before {
		t.Fatal("校验失败仍连接服务器")
	}
	v.Set("acme_email", "test@example.test")
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if !strings.Contains(string(remote.env), "ACME_EMAIL='test@example.test'") {
		t.Fatal("邮箱未传入私有环境文件")
	}
	v.Set("script", script.Name)
	v.Set("hash", script.Hash)
	v.Del("acme_email")
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 200 {
		t.Fatal("普通步骤不应要求邮箱", w.Code)
	}
	if err := os.WriteFile(filepath.Join(s.ScriptDir, "05-certificates-install.sh"), []byte("# @title: 证书\necho ok\n"), 0600); err != nil {
		t.Fatal(err)
	}
	certScript, err := maintenance.Read(s.ScriptDir, "05-certificates-install.sh")
	if err != nil {
		t.Fatal(err)
	}
	v.Set("script", certScript.Name)
	v.Set("hash", certScript.Hash)
	beforeCert := dials
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 422 || !strings.Contains(w.Body.String(), "A 记录") {
		t.Fatal("无已同步非通配 A 记录时应提前拒绝", w.Code, w.Body.String())
	}
	if dials != beforeCert {
		t.Fatal("证书前置校验失败不得连接服务器")
	}
	if _, err := a.DB.Exec(`INSERT INTO domain(id,domain)VALUES(1,'example.test')`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(`INSERT INTO domain_dns_record(domain_id,server_id,name,full_name,type,content,status)VALUES(1,1,'moved','moved.example.test','A','198.51.100.9','SYNCED')`); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 422 || !strings.Contains(w.Body.String(), "未指向本机 IP") {
		t.Fatal("A 记录均指向其他 IP 时应提前拒绝", w.Code, w.Body.String())
	}
	if dials != beforeCert {
		t.Fatal("A 记录未指向本机时不得连接服务器")
	}
	if _, err := a.DB.Exec(`INSERT INTO domain_dns_record(domain_id,server_id,name,full_name,type,content,status)VALUES(1,NULL,'idle','idle.example.test','A','192.0.2.1','SYNCED')`); err != nil {
		t.Fatal(err)
	}
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 200 {
		t.Fatal("按 content 匹配到的已同步 A 记录应允许申请证书", w.Code, w.Body.String())
	}
	if !strings.Contains(string(remote.env), "server_hosts=('moved.example.test' 'idle.example.test' )") {
		t.Fatal("按 content 匹配到的域名未传入环境文件", string(remote.env))
	}
	v.Set("script", script.Name)
	v.Set("hash", script.Hash)
	remote.fail = true
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 502 {
		t.Fatal("失败不得返回200或重定向", w.Code)
	}
	s.MaintenanceDeployer.Dial = func(context.Context, *store.SSHTarget) (deploy.Remote, error) {
		return nil, errors.New("已禁用外发连接")
	}
	if w := do(h, "POST", "/admin/maintenance/run", v, c, headers); w.Code != 502 || !strings.Contains(w.Body.String(), "连接服务器失败：已禁用外发连接") ||
		!strings.HasPrefix(w.Header().Get("Content-Type"), "text/plain") {
		t.Fatal("连接失败应以纯文本返回具体原因", w.Code, w.Body.String())
	}
	var logged string
	a.DB.QueryRow(`SELECT message FROM system_log WHERE category='MAINTENANCE' ORDER BY id DESC LIMIT 1`).Scan(&logged)
	if logged != "连接服务器失败：已禁用外发连接" {
		t.Fatal("系统日志应记录连接失败原因", logged)
	}
}
