package assets

import (
	"bytes"
	"encoding/xml"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// 校验模板与页面脚本中使用的 CSS 类均已在样式表中定义，避免拼写错误或遗漏规则。
// shortcut: 只查模板和页面脚本里字面的 class="..."，Go 代码与 classList 动态加的类不覆盖。
func TestTemplateClassesDefined(t *testing.T) {
	var css []byte
	for _, f := range []string{"static/css/coss.css", "static/css/app.css", "static/css/intro.css", "static/vendor/tom-select.bootstrap5.min.css"} {
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		css = append(css, b...)
	}
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`\.(-?[_a-zA-Z][\w-]*)`).FindAllSubmatch(css, -1) {
		defined[string(m[1])] = true
	}
	// 不带样式的语义类与脚本钩子
	for _, c := range []string{"tag-edit"} {
		defined[c] = true
	}
	action := regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	attr := regexp.MustCompile(`class="([^"]*)"`)
	pages, _ := fs.Glob(FS, "templates/*.html")
	scripts, _ := fs.Glob(FS, "static/js/*.js")
	for _, f := range append(pages, scripts...) {
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range attr.FindAllSubmatch(action.ReplaceAll(b, []byte(" ")), -1) {
			for _, c := range strings.Fields(string(m[1])) {
				if !defined[c] && !strings.ContainsAny(c, "$'+") {
					t.Errorf("%s：类 %s 未在样式表中定义", f, c)
				}
			}
		}
	}
}

// 校验 Lucide SVG sprite XML 合法、symbol 内无嵌套 svg，且静态引用的图标均已定义。
func TestLucideSpriteValidAndReferenced(t *testing.T) {
	raw, err := FS.ReadFile("static/icons/lucide.svg")
	if err != nil {
		t.Fatal(err)
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	symbols := map[string]bool{}
	inSymbol := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("lucide.svg XML 语法错误：%v", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if el.Name.Local == "symbol" {
				inSymbol = true
				for _, a := range el.Attr {
					if a.Name.Local == "id" && a.Value != "" {
						symbols[a.Value] = true
					}
				}
			} else if inSymbol && el.Name.Local == "svg" {
				t.Errorf("lucide.svg：<symbol> 内存在嵌套 <svg>")
			}
		case xml.EndElement:
			if el.Name.Local == "symbol" {
				inSymbol = false
			}
		}
	}
	if len(symbols) == 0 {
		t.Fatal("lucide.svg 未解析出任何 symbol")
	}
	refRe := regexp.MustCompile(`lucide\.svg(?:\?[^#"'\s]*)?#([a-z0-9-]+)`)
	pages, _ := fs.Glob(FS, "templates/*.html")
	scripts, _ := fs.Glob(FS, "static/js/*.js")
	for _, f := range append(pages, scripts...) {
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range refRe.FindAllSubmatch(b, -1) {
			id := string(m[1])
			if !symbols[id] {
				t.Errorf("%s：引用了未在 lucide.svg 中定义的图标 #%s", f, id)
			}
		}
	}
}

// 模板及应用脚本中的本地 CSS、JS、SVG 字面引用须能被服务端替换为内容哈希。
func TestStaticReferencesHaveVersionMarker(t *testing.T) {
	ref := regexp.MustCompile(`["'](/static/[\w./-]+\.(?:css|js|svg))((?:\?[^"'#\s]*)?)["'#]`)
	version := regexp.MustCompile(`^\?v=[A-Za-z0-9_.-]+(?:&|$)`)
	pages, _ := fs.Glob(FS, "templates/*.html")
	scripts, _ := fs.Glob(FS, "static/js/*.js")
	for _, file := range append(pages, scripts...) {
		content, err := FS.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range ref.FindAllStringSubmatch(string(content), -1) {
			if !version.MatchString(match[2]) {
				t.Errorf("%s：静态资源 %s 缺少 ?v= 版本标记", file, match[1])
			}
		}
	}
}

// 校验模板与 ES module 引用的 /static/js/*.js URL 一致，避免同一模块因 query 不同被浏览器实例化两份。
func TestStaticJSModuleURLConsistency(t *testing.T) {
	refRe := regexp.MustCompile(`(?:src=|from\s+|import\s*\()['"](/static/js/[^'"?]+(?:\?[^'"]*)?)['"]`)
	seen := map[string]map[string][]string{}
	pages, _ := fs.Glob(FS, "templates/*.html")
	scripts, _ := fs.Glob(FS, "static/js/*.js")
	for _, f := range append(pages, scripts...) {
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range refRe.FindAllSubmatch(b, -1) {
			full := string(m[1])
			base, _, _ := strings.Cut(full, "?")
			if seen[base] == nil {
				seen[base] = map[string][]string{}
			}
			seen[base][full] = append(seen[base][full], f)
		}
	}
	for base, urls := range seen {
		if len(urls) > 1 {
			t.Errorf("脚本 %s 存在多个不同引用 URL（会导致 ES module 重复实例化）：%v", base, urls)
		}
	}
}

// 确认与提示统一走 confirm-modal.js（window.AirOpsConfirm），页面脚本和模板不调用原生弹窗。
func TestNoNativeDialogs(t *testing.T) {
	native := regexp.MustCompile(`(?:^|[^.\w])(?:window\.)?(?:confirm|alert|prompt)\s*\(`)
	pages, _ := fs.Glob(FS, "templates/*.html")
	scripts, _ := fs.Glob(FS, "static/js/*.js")
	for _, f := range append(pages, scripts...) {
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if native.MatchString(line) || strings.Contains(line, "window.confirm(") || strings.Contains(line, "window.alert(") {
				t.Errorf("%s:%d：使用了原生弹窗，改用 window.AirOpsConfirm", f, i+1)
			}
		}
	}
}

// 页面模式检查失败时提示修复方向，避免为通过测试而放宽规则。
func explainPagePatternFailure(t *testing.T) {
	if t.Failed() {
		t.Log("按上述规则修改模板，不要放宽或删除规则；确需新页面模式时，先在 docs/ui.md 说明并经用户确认，再同步调整规则")
	}
}

// 页面模式的结构约束（docs/ui.md「页面模式」）。公共片段只在 components.html 定义，页面模板按片段组装；
// 违反时给出文件与行号，改法见 docs/ui.md。
func TestTemplatesFollowPagePatterns(t *testing.T) {
	defer explainPagePatternFailure(t)
	type rule struct {
		re     *regexp.Regexp
		why    string
		allow  map[string]bool // 允许出现的模板
		unless string          // 匹配片段里含有它时不算违反
	}
	shared := map[string]bool{"templates/components.html": true}
	rules := []rule{
		{regexp.MustCompile(`\son(?:click|change|input|submit)=`), "行内事件处理：用 data-* 属性 + 页面脚本，筛选表单用 data-auto-submit", nil, ""},
		{regexp.MustCompile(`<form method="get"[^>]*>`), "GET 筛选表单要带 data-auto-submit，用 filter-bar / searchBar 片段", nil, "data-auto-submit"},
		{regexp.MustCompile(`<button[^>]*>\s*搜索\s*</button>`), "不设「搜索」按钮，筛选栏自动提交", nil, ""},
		{regexp.MustCompile(`style="max-width:\s*\d+px`), "固定宽度写成样式类（form-narrow、filter-bar 等）", nil, ""},
		{regexp.MustCompile(`class="btn btn-outline-secondary">返回</a>`), "编辑页返回用 backLink 片段放在标题左侧", nil, ""},
		{regexp.MustCompile(`d-none d-md-flex gap-1|aria-label="更多操作"`), "行操作用 rowActions 片段，PC 与移动端共用一份", shared, ""},
		{regexp.MustCompile(`<form [^>]*>(?:<input [^>]*>)*<button [^>]*class="dropdown-item text-(?:danger|warning)"`), "危险菜单项必须带确认；列表行内的由 rowActions 按 Tone 生成", map[string]bool{"templates/components.html": true, "templates/layout.html": true}, "data-confirm"},
		{regexp.MustCompile(`class="card-footer text-end"><a [^>]*>取消</a>`), "编辑页保存栏用 formActions 片段", nil, ""},
		{regexp.MustCompile(`badge[^"]*"[^>]*>(?:启用|已启用|已同步|已恢复|正常|已部署)</span>`), "只标非常态，正常状态不显示徽标", nil, ""},
		{regexp.MustCompile(`>已停用<`), "启停类术语统一为「启用 / 已禁用」", nil, ""},
		{regexp.MustCompile(`<form method="post" action="[^"]*/(?:delete|clear-host-key|retire|auth-code|reboot|period-reset|migrate-cancel|unblock-port)"[^>]*>`), "删除、重置、重启等操作必须带 data-confirm", nil, "data-confirm"},
		{regexp.MustCompile(`\(act "post".*"Tone" "(?:danger|warn)".*`), "Tone 为 danger / warn 的 act 必须带 Confirm", nil, `"Confirm"`},
	}
	pages, _ := fs.Glob(FS, "templates/*.html")
	for _, f := range pages {
		if f == "templates/intro.html" || f == "templates/login.html" {
			continue // 对外页面，不属于控制台页面模式
		}
		b, err := FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			for _, r := range rules {
				if r.allow[f] {
					continue
				}
				for _, m := range r.re.FindAllString(line, -1) {
					if r.unless != "" && strings.Contains(m, r.unless) {
						continue
					}
					t.Errorf("%s:%d：%s", f, i+1, r.why)
					break
				}
			}
		}
	}
}

// 列表页（带 card sheet 的表格或列表）有空状态、PC 与移动端共用行操作；编辑表单页用保存栏片段。
func TestListAndFormPagesUseSharedFragments(t *testing.T) {
	defer explainPagePatternFailure(t)
	pages, _ := fs.Glob(FS, "templates/*.html")
	for _, f := range pages {
		b, _ := FS.ReadFile(f)
		s := string(b)
		name := strings.TrimSuffix(strings.TrimPrefix(f, "templates/"), ".html")
		if strings.HasSuffix(name, "_form") && !strings.Contains(s, `{{template "formActions"`) {
			t.Errorf("%s：编辑表单页应使用 formActions 保存栏", f)
		}
		if strings.HasSuffix(name, "_form") && strings.Contains(s, `{{define "actions"}}<a href="{{.EditReturn}}"`) {
			t.Errorf("%s：返回入口应为 back 块里的 backLink", f)
		}
		if strings.Contains(s, `<div class="card sheet">`) && strings.Contains(s, `<form method="post"`) && !strings.Contains(s, `{{template "rowActions"`) &&
			!strings.Contains(s, "data-batch-form") && name != "maintenance" {
			t.Errorf("%s：列表行内的提交操作应由 rowActions 生成", f)
		}
	}
}
