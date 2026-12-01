package store

import (
	"bytes"
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"
)

func TestActiveServiceRegions(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "intro.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	for _, q := range []string{
		`INSERT INTO server(id,name,ip,region) VALUES(1,'s1','203.0.113.10','美国'),(2,'s2','203.0.113.11','香港')`,
		// 落地节点：英国
		`INSERT INTO node(id,name,type,protocol,port,region,disabled) VALUES(10,'landing-uk',1,'shadowsocks',9000,'英国',0)`,
		// 有效代理节点：美国（2条 -> MultiLine）、香港（直连1条 + 外部1条 -> 合并为香港且 MultiLine）、中转到英国落地（应识别为英国）、其他（跳过）
		`INSERT INTO node(id,name,type,protocol,port,out_id,region,disabled) VALUES
			(1,'us-1',0,'hysteria2',443,NULL,'美国',0),
			(2,'us-2',0,'vless-reality',8443,NULL,'美国',0),
			(3,'hk-1',0,'vless-reality',443,NULL,'香港',0),
			(4,'hk-ext',0,'vless',444,NULL,'香港（外部）',0),
			(5,'relay-to-uk',0,'vless',445,10,'新加坡',0),
			(6,'other-node',0,'vless',446,NULL,'其他',0),
			(7,'disabled-jp',0,'vless',447,NULL,'日本',1),
			(8,'deleting-de',0,'vless',448,NULL,'德国',0)`,
		`INSERT INTO node_server(id,node_id,server_id,deployed) VALUES
			(1,1,1,1),
			(2,2,1,0),
			(3,3,2,1),
			(4,4,2,1),
			(5,5,1,1),
			(6,6,1,1),
			(7,7,1,1),
			(8,8,1,2)`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	regions, err := ActiveServiceRegions(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(regions) != 3 {
		t.Fatalf("期望 3 个有效服务地区，实际 %d：%+v", len(regions), regions)
	}
	// 预设排序顺序：香港 -> 美国 -> 英国
	if regions[0].Name != "香港" || !regions[0].MultiLine {
		t.Fatalf("第 1 个地区应为香港且 MultiLine=true：%+v", regions[0])
	}
	if regions[1].Name != "美国" || !regions[1].MultiLine {
		t.Fatalf("第 2 个地区应为美国且 MultiLine=true：%+v", regions[1])
	}
	if regions[2].Name != "英国" || regions[2].MultiLine {
		t.Fatalf("第 3 个地区应为英国且 MultiLine=false：%+v", regions[2])
	}
}

func TestIntroCodeSettingValidation(t *testing.T) {
	db, ctx := testSettingsDB(t)
	if err := EnsureSettings(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"abc", "bad code", "bad/code", "bad?code"} {
		if err := SaveSettings(ctx, db, nil, map[string]string{IntroCodeKey: bad}); err == nil {
			t.Fatalf("非法校验码 %q 应当被拒绝", bad)
		}
	}
	if err := SaveSettings(ctx, db, nil, map[string]string{IntroCodeKey: "vip_2026-ok"}); err != nil {
		t.Fatalf("合法校验码保存失败：%v", err)
	}
	if got := ConfigValue(ctx, db, IntroCodeKey); got != "vip_2026-ok" {
		t.Fatalf("读回校验码不匹配：%q", got)
	}
	if err := SaveSettings(ctx, db, nil, map[string]string{IntroCodeKey: ""}); err != nil {
		t.Fatalf("清空校验码应允许：%v", err)
	}
	if got := ConfigValue(ctx, db, IntroCodeKey); got != "" {
		t.Fatalf("清空后应为空：%q", got)
	}
}

func TestIntroContactSettingsValidation(t *testing.T) {
	db, ctx := testSettingsDB(t)
	if err := EnsureSettings(ctx, db); err != nil {
		t.Fatal(err)
	}

	// EnsureSettings 应初始化两个联系配置键
	items, err := Settings(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	foundNum, foundQR := false, false
	for _, item := range items {
		if item.Key == IntroContactNumberKey {
			foundNum = true
		}
		if item.Key == IntroContactQRCodeKey && item.Type == "image" {
			foundQR = true
		}
	}
	if !foundNum || !foundQR {
		t.Fatalf("EnsureSettings 缺少联系配置键：num=%v qr=%v", foundNum, foundQR)
	}

	// 联系号码：合法文本、超长与换行拒绝
	for _, bad := range []string{
		strings.Repeat("a", 65),
		"wx_123\n456",
		"wx_123\r456",
	} {
		if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactNumberKey: bad}); err == nil {
			t.Fatalf("非法联系号码 %q 应当被拒绝", bad)
		}
	}
	if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactNumberKey: "WeChat: AirOps_01/"}); err != nil {
		t.Fatalf("合法联系号码保存失败：%v", err)
	}
	if got := RawConfigValue(ctx, db, IntroContactNumberKey); got != "WeChat: AirOps_01/" {
		t.Fatalf("RawConfigValue 应保留末尾斜杠：%q", got)
	}

	// 合法图片格式（PNG / JPEG / WebP / GIF）
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	jpgBytes := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x01\x00\x00\x01\x00\x01\x00\x00\xff\xd9")
	webpBytes := []byte("RIFF\x1a\x00\x00\x00WEBPVP8 \x0e\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	gifBytes := []byte("GIF89a\x01\x00\x01\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff!\xf9\x04\x01\x00\x00\x00\x00,\x00\x00\x00\x00\x01\x00\x01\x00\x00\x02\x02D\x01\x00;")
	for _, sample := range [][]byte{pngBytes, jpgBytes, webpBytes, gifBytes} {
		dataURL, err := EncodeImageDataURL(sample)
		if err != nil {
			t.Fatalf("EncodeImageDataURL 失败：%v", err)
		}
		if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactQRCodeKey: dataURL}); err != nil {
			t.Fatalf("保存合法 data URL 失败：%v", err)
		}
		stored := RawConfigValue(ctx, db, IntroContactQRCodeKey)
		mime, decoded, ok := ParseImageDataURL(stored)
		if !ok || mime == "" || !bytes.Equal(decoded, sample) {
			t.Fatalf("ParseImageDataURL 还原失败：ok=%v mime=%q", ok, mime)
		}
	}

	// 合法外链 URL 与清空
	if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactQRCodeKey: "https://cdn.example.com/qr.png"}); err != nil {
		t.Fatalf("保存合法图片 URL 失败：%v", err)
	}
	if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactQRCodeKey: ""}); err != nil {
		t.Fatalf("清空二维码配置失败：%v", err)
	}

	// 非法图片输入
	oversize := make([]byte, MaxSettingImageBytes+1)
	copy(oversize, pngBytes)
	if _, err := EncodeImageDataURL(oversize); err == nil {
		t.Fatal("超过 2MB 的图片应当被拒绝")
	}
	badInputs := []string{
		"ftp://example.com/qr.png",
		"javascript:alert(1)",
		"https://user:pass@example.com/qr.png",
		"data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`)),
		"data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("plain text not png")),
		"data:image/png;base64," + base64.StdEncoding.EncodeToString(jpgBytes),
		"data:image/png;base64," + base64.StdEncoding.EncodeToString(oversize),
	}
	for _, bad := range badInputs {
		if err := SaveSettings(ctx, db, nil, map[string]string{IntroContactQRCodeKey: bad}); err == nil {
			t.Fatalf("非法二维码配置 %q 应当被拒绝", bad[:min(len(bad), 48)])
		}
	}
}
