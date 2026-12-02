package store

import (
	"context"
	"database/sql"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
)

var introVersion atomic.Uint64

func init() {
	introVersion.Store(1)
}

// IntroVersion 返回当前进程内的产品介绍页静态版本信号，供缓存与静态生成判断失效。
func IntroVersion() uint64 {
	return introVersion.Load()
}

// BumpIntroVersion 递增产品介绍页静态版本信号，通知介绍页静态缓存重建。
func BumpIntroVersion() uint64 {
	return introVersion.Add(1)
}

// IntroRegion 描述产品介绍页展示的服务地区卡片信息（不含内部节点标识或服务器信息）。
type IntroRegion struct {
	Name      string `json:"name"`
	EnName    string `json:"enName"`
	Flag      string `json:"flag"`
	Area      string `json:"area"`
	Highlight string `json:"highlight"`
	Tag       string `json:"tag"`
	MultiLine bool   `json:"multiLine"`
}

type introRegionMeta struct {
	Order     int
	EnName    string
	Flag      string
	Area      string
	Highlight string
	Tag       string
}

var introRegionPresets = map[string]introRegionMeta{
	"香港":   {1, "Hong Kong", "🇭🇰", "亚太高速", "超低延迟 · 港台流媒体秒开", "极速直连"},
	"台湾":   {2, "Taiwan", "🇹🇼", "亚太高速", "原生本地内容 · 动画疯畅看", "原生直连"},
	"新加坡":  {3, "Singapore", "🇸🇬", "亚太高速", "亚太枢纽 · 办公游戏低抖动", "亚太枢纽"},
	"日本":   {4, "Japan", "🇯🇵", "亚太高速", "东京大阪专线 · 4K 追番低延迟", "4K 专线"},
	"韩国":   {5, "South Korea", "🇰🇷", "亚太高速", "首尔高带宽 · 游戏韩剧直连", "低延迟"},
	"美国":   {6, "United States", "🇺🇸", "北美旗舰", "ChatGPT / Claude / 4K 全解锁", "AI 全解锁"},
	"英国":   {7, "United Kingdom", "🇬🇧", "欧洲直连", "伦敦原生出口 · 英区服务畅通", "欧洲优选"},
	"德国":   {8, "Germany", "🇩🇪", "欧洲直连", "法兰克福骨干 · 欧美流媒体稳连", "中欧骨干"},
	"马来西亚": {9, "Malaysia", "🇲🇾", "亚太高速", "吉隆坡直连 · 东南亚稳定出口", "东南优选"},
	"越南":   {10, "Vietnam", "🇻🇳", "亚太高速", "本地原生出口 · 东南亚直达", "本地原生"},
	"加拿大":  {11, "Canada", "🇨🇦", "北美旗舰", "北美高冗余 · 科研流媒体直连", "北美稳连"},
	"澳大利亚": {12, "Australia", "🇦🇺", "大洋洲专线", "悉尼高速节点 · 澳新稳定覆盖", "大洋洲专线"},
	"法国":   {13, "France", "🇫🇷", "欧洲直连", "巴黎大带宽 · 欧洲本地直连", "欧洲专线"},
	"荷兰":   {14, "Netherlands", "🇳🇱", "欧洲直连", "阿姆斯特丹 · 大吞吐低丢包", "大带宽"},
}

var introRegionNotePattern = regexp.MustCompile(`\s*[（(][^）)]*[）)]\s*`)

func normalizeIntroRegion(raw string) string {
	s := introRegionNotePattern.ReplaceAllString(strings.TrimSpace(raw), "")
	s = strings.TrimSpace(s)
	if s == "" || s == "其他" {
		return ""
	}
	return s
}

// ActiveServiceRegions 返回当前启用且存在有效部署位的代理节点覆盖的服务地区列表。
func ActiveServiceRegions(ctx context.Context, db *sql.DB) ([]IntroRegion, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT COALESCE(NULLIF(o.region, ''), n.region) AS effective_region
		FROM node n
		LEFT JOIN node o ON o.id = n.out_id
		WHERE n.type = 0
		  AND n.disabled = 0
		  AND EXISTS (
			SELECT 1 FROM node_server ns
			WHERE ns.node_id = n.id AND ns.deployed != 2
		  )`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		name := normalizeIntroRegion(raw)
		if name == "" {
			continue
		}
		counts[name]++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	type entry struct {
		region IntroRegion
		count  int
		order  int
	}
	items := make([]entry, 0, len(counts))
	for name, count := range counts {
		meta, ok := introRegionPresets[name]
		if !ok {
			meta = introRegionMeta{
				Order:     1000,
				EnName:    "Global Edge",
				Flag:      "🌐",
				Area:      "全球节点",
				Highlight: "多协议智能调度 · 稳定直连",
				Tag:       "高速专线",
			}
		}
		items = append(items, entry{
			region: IntroRegion{
				Name:      name,
				EnName:    meta.EnName,
				Flag:      meta.Flag,
				Area:      meta.Area,
				Highlight: meta.Highlight,
				Tag:       meta.Tag,
				MultiLine: count > 1,
			},
			count: count,
			order: meta.Order,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].order != items[j].order {
			return items[i].order < items[j].order
		}
		if items[i].count != items[j].count {
			return items[i].count > items[j].count
		}
		return items[i].region.Name < items[j].region.Name
	})

	out := make([]IntroRegion, len(items))
	for i := range items {
		out[i] = items[i].region
	}
	return out, nil
}
