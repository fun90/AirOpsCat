package main

import (
	"encoding/json"
	"testing"
)

func TestExtractSnapshot(t *testing.T) {
	page := `<!doctype html><html><body>
<span class="badge bg-green-lt ms-auto">6 台上报</span>
<div class="dash-kpi-value">18 <span class="dash-kpi-unit">账户</span></div>
<div class="dash-kpi-sub">42 连接 · 23:55</div>
<div class="card-body dash-flow" data-dash-flow data-topology="{&#34;serverCountries&#34;:[{&#34;code&#34;:&#34;HK&#34;,&#34;name&#34;:&#34;中国香港&#34;}],&#34;placementCount&#34;:3,&#34;serverCount&#34;:2}"></div>
</body></html>`
	out, err := extractSnapshot([]byte(page))
	if err != nil {
		t.Fatalf("extractSnapshot 返回错误：%v", err)
	}
	var got snapshot
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("结果 JSON 解析失败：%v", err)
	}
	if got.Online.Servers != 6 || got.Online.Accounts != 18 || got.Online.Connections != 42 || got.OnlineAt != "23:55" {
		t.Fatalf("Online 解析异常：%+v, onlineAt=%q", got.Online, got.OnlineAt)
	}
	var topo struct {
		ServerCountries []struct{ Code string `json:"code"` } `json:"serverCountries"`
		PlacementCount  int                                  `json:"placementCount"`
	}
	if err := json.Unmarshal(got.Topology, &topo); err != nil || len(topo.ServerCountries) != 1 || topo.ServerCountries[0].Code != "HK" || topo.PlacementCount != 3 {
		t.Fatalf("Topology 解析异常：%s", string(got.Topology))
	}

	if _, err := extractSnapshot([]byte(`<form action="/login"></form>`)); err == nil {
		t.Fatal("缺少拓扑时应报错")
	}
}
