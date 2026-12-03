package web

import "net/url"

// statusTab 是列表表头的状态标签页（docs/ui.md「列表页 · 状态筛选」），由 components.html 的 statusTabs 渲染。
type statusTab struct {
	Label, URL string
	Active     bool
	Count      int
	Alert      bool // 有数量时需要关注
}

// tabDef 定义一个状态值：Value 为空表示「全部」。
type tabDef struct {
	Label, Value string
	Alert        bool
	Count        int
}

// statusTabs 生成标签页链接：保留其他查询参数，切换 param 的值，页码回到第一页。
func statusTabs(q url.Values, param string, defs []tabDef) []statusTab {
	cur := q.Get(param)
	tabs := make([]statusTab, 0, len(defs))
	for _, d := range defs {
		next := url.Values{}
		for k, v := range q {
			if k != "page" && k != param && k != "msg" && k != "err" {
				next[k] = v
			}
		}
		if d.Value != "" {
			next.Set(param, d.Value)
		}
		u := "?" + next.Encode()
		if u == "?" {
			u = "?" + param + "="
		}
		tabs = append(tabs, statusTab{d.Label, u, cur == d.Value, d.Count, d.Alert && d.Count > 0})
	}
	return tabs
}

// countTabs 用 count 逐个统计状态值的数量。
func countTabs(defs []tabDef, count func(value string) (int, error)) ([]tabDef, error) {
	for i := range defs {
		n, err := count(defs[i].Value)
		if err != nil {
			return nil, err
		}
		defs[i].Count = n
	}
	return defs, nil
}
