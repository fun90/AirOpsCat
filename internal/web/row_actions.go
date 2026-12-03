package web

import (
	"fmt"
	"html"
	"html/template"
	"regexp"
	"slices"
	"strings"
)

// 列表行操作的统一生成规则（docs/ui.md「列表页 · 行操作」）：
//   - 名称链接即编辑入口，操作里不放「编辑」；
//   - 共 ≤2 个操作：全部平铺，PC 显示文字按钮，移动端显示图标按钮；
//   - ≥3 个操作：PC 平铺第一个普通操作并加「更多」，移动端全部收进 ⋮；
//   - 有 Tone 的操作（warn 可恢复但影响线上，danger 不可恢复）排到菜单最后，前面加分隔线。
//
// 模板写法：{{template "rowActions" (rowActions $.CSRF (act "post" "测试连接" $url) (when .Cond (act ...)))}}

// rowAction 是一个行操作。Kind：link 跳转、post 提交表单、modal 打开弹窗（URL 为弹窗选择器）。
type rowAction struct {
	Kind, Label, Icon, URL string
	Confirm                string            // 非空时提交前确认
	Tone                   string            // ""、warn、danger
	Fields                 map[string]string // post 的额外隐藏字段（csrf 自动带上）
	Attrs                  template.HTMLAttr // 额外 data-* 属性
	Blank, Disabled        bool
}

// rowActionsView 是 rowActions 子模板的输入。
type rowActionsView struct {
	CSRF    string
	Inline  []rowAction // PC 平铺
	Menu    []rowAction // 「更多」菜单；为空时不出下拉
	Divider int         // Menu 中第一个有 Tone 的下标，-1 表示无分隔线
	Compact bool        // ≤2 个操作：移动端同样平铺，按钮只显示图标
}

var dataAttrName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// act 构造行操作；opts 为键值对：Icon、Confirm、Tone、Blank、Disabled、Fields（dict）、Data（dict，生成 data-* 属性）。
func act(kind, label, url string, opts ...any) (rowAction, error) {
	a := rowAction{Kind: kind, Label: label, URL: url}
	switch kind {
	case "link", "post", "modal":
	default:
		return a, fmt.Errorf("act：未知类型 %q", kind)
	}
	if len(opts)%2 != 0 {
		return a, fmt.Errorf("act %q：选项需成对出现", label)
	}
	for i := 0; i < len(opts); i += 2 {
		key, _ := opts[i].(string)
		v := opts[i+1]
		switch key {
		case "Icon":
			a.Icon = fmt.Sprint(v)
		case "Confirm":
			a.Confirm = fmt.Sprint(v)
		case "Tone":
			a.Tone = fmt.Sprint(v)
			if a.Tone != "" && a.Tone != "warn" && a.Tone != "danger" {
				return a, fmt.Errorf("act %q：未知 Tone %q", label, a.Tone)
			}
		case "Blank":
			a.Blank, _ = v.(bool)
		case "Disabled":
			a.Disabled, _ = v.(bool)
		case "Fields":
			m, _ := v.(map[string]any)
			a.Fields = make(map[string]string, len(m))
			for k, fv := range m {
				a.Fields[k] = fmt.Sprint(fv)
			}
		case "Data":
			m, _ := v.(map[string]any)
			keys := make([]string, 0, len(m))
			for k := range m {
				if !dataAttrName.MatchString(k) {
					return a, fmt.Errorf("act %q：非法 data 属性名 %q", label, k)
				}
				keys = append(keys, k)
			}
			slices.Sort(keys)
			var b strings.Builder
			for _, k := range keys {
				fmt.Fprintf(&b, ` data-%s="%s"`, k, html.EscapeString(fmt.Sprint(m[k])))
			}
			a.Attrs = template.HTMLAttr(b.String())
		default:
			return a, fmt.Errorf("act %q：未知选项 %q", label, key)
		}
	}
	// 危险与影响线上的操作必须确认（docs/ui.md「弹窗与确认」）；链接与弹窗由目标页面自行确认。
	if a.Tone != "" && a.Kind == "post" && a.Confirm == "" {
		return a, fmt.Errorf("act %q：Tone %s 的操作必须带 Confirm", label, a.Tone)
	}
	return a, nil
}

// when 在条件不成立时返回 nil，rowActions 会跳过它；条件按模板的真值规则判断（0、空串、nil 为假）。
func when(cond, v any) any {
	if ok, _ := template.IsTrue(cond); ok {
		return v
	}
	return nil
}

func toneRank(t string) int {
	switch t {
	case "warn":
		return 1
	case "danger":
		return 2
	}
	return 0
}

// rowActions 过滤空项、把有 Tone 的操作排到最后，并按数量决定平铺还是收进菜单。
func rowActions(csrf string, items ...any) (rowActionsView, error) {
	var list []rowAction
	for _, it := range items {
		switch a := it.(type) {
		case nil:
		case rowAction:
			list = append(list, a)
		default:
			return rowActionsView{}, fmt.Errorf("rowActions：不支持的参数 %T", it)
		}
	}
	slices.SortStableFunc(list, func(a, b rowAction) int { return toneRank(a.Tone) - toneRank(b.Tone) })
	v := rowActionsView{CSRF: csrf, Divider: -1}
	if len(list) <= 2 {
		v.Inline, v.Compact = list, true
		return v, nil
	}
	if list[0].Tone == "" {
		v.Inline = list[:1]
	}
	v.Menu = list
	for i, a := range list {
		if a.Tone != "" {
			if i > 0 {
				v.Divider = i
			}
			break
		}
	}
	return v, nil
}
