// localdash 从线上 /admin 页面 HTML 提取概览「运行情况」拓扑与「实时在线」汇总写入只读 JSON 快照。
package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

type onlineSummary struct {
	Accounts    int   `json:"accounts"`
	Servers     int   `json:"servers"`
	Connections int64 `json:"connections"`
}

type snapshot struct {
	Topology json.RawMessage `json:"topology"`
	Online   onlineSummary   `json:"online"`
	OnlineAt string          `json:"onlineAt,omitempty"`
}

var (
	topologyRe = regexp.MustCompile(`data-topology="([^"]+)"`)
	serversRe  = regexp.MustCompile(`(\d+)\s*台上报`)
	accountsRe = regexp.MustCompile(`(\d+)\s*<span class="dash-kpi-unit">账户</span>`)
	connsRe    = regexp.MustCompile(`(\d+)\s*连接(?:\s*·\s*([0-9:]+))?`)
)

func extractSnapshot(pageHTML []byte) ([]byte, error) {
	src := string(pageHTML)
	tm := topologyRe.FindStringSubmatch(src)
	if len(tm) < 2 {
		return nil, fmt.Errorf("未找到概览拓扑数据（可能未登录或线上当前无在线节点）")
	}
	rawTopo := []byte(html.UnescapeString(tm[1]))
	if !json.Valid(rawTopo) {
		return nil, fmt.Errorf("概览拓扑 JSON 格式无效")
	}
	var check struct {
		ServerCountries []json.RawMessage `json:"serverCountries"`
	}
	if err := json.Unmarshal(rawTopo, &check); err != nil || len(check.ServerCountries) == 0 {
		return nil, fmt.Errorf("概览拓扑中无可用服务器国家数据")
	}

	var out snapshot
	out.Topology = json.RawMessage(rawTopo)
	if m := serversRe.FindStringSubmatch(src); len(m) >= 2 {
		out.Online.Servers, _ = strconv.Atoi(m[1])
	}
	if m := accountsRe.FindStringSubmatch(src); len(m) >= 2 {
		out.Online.Accounts, _ = strconv.Atoi(m[1])
	}
	if m := connsRe.FindStringSubmatch(src); len(m) >= 2 {
		out.Online.Connections, _ = strconv.ParseInt(m[1], 10, 64)
		if len(m) >= 3 {
			out.OnlineAt = m[2]
		}
	}
	return json.Marshal(out)
}

func run() error {
	if len(os.Args) != 2 {
		return fmt.Errorf("用法：localdash <输出文件>")
	}
	outPath := os.Args[1]
	pageHTML, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
	if err != nil {
		return fmt.Errorf("读取页面输入失败：%w", err)
	}
	data, err := extractSnapshot(pageHTML)
	if err != nil {
		return err
	}
	dir := filepath.Dir(outPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".localdash-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, outPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "提取概览快照失败：", err)
		os.Exit(1)
	}
}
