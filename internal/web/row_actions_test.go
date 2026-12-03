package web

import (
	"bytes"
	"html/template"
	"strings"
	"testing"

	assets "github.com/fun90/airopscat/web"
)

func mustAct(t *testing.T, kind, label, url string, opts ...any) rowAction {
	t.Helper()
	a, err := act(kind, label, url, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func labels(list []rowAction) string {
	var s []string
	for _, a := range list {
		s = append(s, a.Label)
	}
	return strings.Join(s, ",")
}

func TestRowActionsGrouping(t *testing.T) {
	del := mustAct(t, "post", "删除", "/d", "Tone", "danger", "Confirm", "确定？")
	reboot := mustAct(t, "post", "重启", "/r", "Tone", "warn", "Confirm", "确定？")
	ping := mustAct(t, "post", "测试", "/p")
	view := mustAct(t, "link", "预览", "/v")

	// ≤2 个：全部平铺，移动端也平铺；nil 被跳过
	v, err := rowActions("c", del, nil, ping)
	if err != nil {
		t.Fatal(err)
	}
	if !v.Compact || v.Menu != nil || labels(v.Inline) != "测试,删除" {
		t.Fatalf("两个操作应平铺且危险操作在后：%+v", v)
	}

	// ≥3 个：PC 平铺首个普通操作，菜单含全部，有 Tone 的排到最后并加分隔线
	v, _ = rowActions("c", del, reboot, ping, view)
	if v.Compact || labels(v.Inline) != "测试" || labels(v.Menu) != "测试,预览,重启,删除" || v.Divider != 2 {
		t.Fatalf("分组错误：inline=%s menu=%s divider=%d", labels(v.Inline), labels(v.Menu), v.Divider)
	}

	// 全是危险操作：不平铺、不加分隔线
	v, _ = rowActions("c", del, reboot, del)
	if len(v.Inline) != 0 || v.Divider != -1 {
		t.Fatalf("全危险操作：inline=%s divider=%d", labels(v.Inline), v.Divider)
	}

	if _, err := act("post", "x", "/x", "Tone", "danger"); err == nil {
		t.Fatal("危险操作缺少确认应报错")
	}
	if _, err := act("post", "x", "/x", "Tone", "red"); err == nil {
		t.Fatal("未知 Tone 应报错")
	}
	if _, err := act("post", "x", "/x", "Data", map[string]any{"Bad Name": 1}); err == nil {
		t.Fatal("非法 data 属性名应报错")
	}
}

func TestRowActionsTemplate(t *testing.T) {
	tpl := template.Must(template.New("").Funcs(funcs).ParseFS(assets.FS, baseTemplates...))
	render := func(v rowActionsView) string {
		var b bytes.Buffer
		if err := tpl.ExecuteTemplate(&b, "rowActions", v); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	calib := mustAct(t, "modal", "校准", "#m", "Data", map[string]any{"id": 7, "name": `a"b`})
	del := mustAct(t, "post", "删除", "/d", "Tone", "danger", "Confirm", "确定？", "Fields", map[string]any{"back": "/x?a=1"})
	ping := mustAct(t, "post", "测试", "/p", "Icon", "plug-connected")

	v, _ := rowActions("tok", ping, calib, del)
	out := render(v)
	for _, want := range []string{
		`<input type="hidden" name="csrf" value="tok">`,
		`data-confirm="确定？" data-confirm-danger`,
		`<input type="hidden" name="back" value="/x?a=1">`,
		`data-id="7" data-name="a&#34;b"`,
		`class="dropdown-item d-md-none"`, // 平铺的首个操作在移动端菜单里再出现一次
		`<div class="dropdown-divider"></div>`,
		`class="dropdown-item text-danger"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("缺少 %s\n%s", want, out)
		}
	}

	v, _ = rowActions("tok", ping, del)
	out = render(v)
	if strings.Contains(out, "dropdown") || !strings.Contains(out, `aria-label="测试"`) || !strings.Contains(out, `btn btn-sm btn-outline-danger`) {
		t.Errorf("两个操作应平铺：\n%s", out)
	}
}
