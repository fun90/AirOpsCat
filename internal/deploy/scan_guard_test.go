package deploy

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fun90/airopscat/internal/store"
)

func TestInstallScanGuardInjectsBanHours(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"install.sh", "ports.nft.in", "reality.conf.in", "export-bans.py"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("# "+name+"\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}

	ctx := context.Background()
	db := newTestDB(t)
	exec(t, db, `INSERT INTO server (ip, name, ssh_port, auth_type, username, host_key, disabled, external_server) VALUES ('203.0.113.10','s1',22,'KEY','root','SHA256:test',0,0)`)

	host := &fakeHost{}
	d := newTestDeployer(db, host)
	var report bytes.Buffer
	if err := d.InstallScanGuard(ctx, dir, &report); err != nil {
		t.Fatalf("默认封禁时长下发失败：%v (%s)", err, report.String())
	}
	if len(host.cmds) != 1 || !strings.Contains(host.cmds[0], "AIROPSCAT_SCAN_BAN_HOURS=6") {
		t.Fatalf("默认封禁时长未注入 AIROPSCAT_SCAN_BAN_HOURS=6：%v", host.cmds)
	}

	if err := store.EnsureSettings(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveSettings(ctx, db, nil, map[string]string{store.SecurityBanHoursKey: "24"}); err != nil {
		t.Fatal(err)
	}
	host.cmds = nil
	report.Reset()
	if err := d.InstallScanGuard(ctx, dir, &report); err != nil {
		t.Fatalf("自定义封禁时长下发失败：%v (%s)", err, report.String())
	}
	if len(host.cmds) != 1 || !strings.Contains(host.cmds[0], "AIROPSCAT_SCAN_BAN_HOURS=24") {
		t.Fatalf("自定义封禁时长未注入 AIROPSCAT_SCAN_BAN_HOURS=24：%v", host.cmds)
	}
}
