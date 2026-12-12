package store

import (
	"context"
	"database/sql"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// SensitiveProbePathsKey 控制控制台 HTTP 敏感路径探测检测列表；留空表示关闭检测。
const SensitiveProbePathsKey = "airopscat.security.sensitive-paths"

// SecurityBanHoursKey 控制扫描与探测防护的默认封禁时长（小时，1–720）。
const (
	SecurityBanHoursKey     = "airopscat.security.ban-hours"
	DefaultSecurityBanHours = 6
	MaxSecurityBanHours     = 720
)

// ParseSecurityBanHours 校验并解析封禁时长（小时，范围 1–720）。
func ParseSecurityBanHours(raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > MaxSecurityBanHours {
		return 0, fmt.Errorf("%w：扫描封禁时长必须为 1–%d 之间的整数小时", ErrInvalid, MaxSecurityBanHours)
	}
	return n, nil
}

// SecurityBanHours 从数据库读取扫描封禁时长（小时），缺失或无效时回退默认值。
func SecurityBanHours(ctx context.Context, db *sql.DB) int {
	if db == nil {
		return DefaultSecurityBanHours
	}
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT coalesce(config_value,'') FROM system_config WHERE config_key = ?`, SecurityBanHoursKey).Scan(&raw); err != nil {
		return DefaultSecurityBanHours
	}
	n, err := ParseSecurityBanHours(raw)
	if err != nil {
		return DefaultSecurityBanHours
	}
	return n
}

// previousDefaultSensitiveProbePaths 用于识别仍在使用旧默认规则的数据库配置。
var previousDefaultSensitiveProbePaths = strings.Join([]string{
	".git",
	".svn",
	".hg",
	".ds_store",
	".env",
	".env.*",
	".aws",
	".ssh",
	".kube",
	".vscode",
	".idea",
	".htpasswd",
	".htaccess",
	".npmrc",
	".netrc",
	".bash_history",
	"id_rsa",
	"id_ed25519",
	"authorized_keys",
	"docker-compose.yml",
	"docker-compose.yaml",
	"backup.sql",
	"dump.sql",
	"db.sql",
	"database.sql",
	"backup.zip",
	"backup.tar.gz",
	"web.config",
	"wp-config.php",
	"config.php",
	"configuration.php",
	"wp-admin",
	"wp-login.php",
	"wp-includes",
	"wp-content",
	"xmlrpc.php",
	"wlwmanifest.xml",
	"phpmyadmin",
	"adminer.php",
	"phpinfo.php",
	"info.php",
	"eval-stdin.php",
	"shell.php",
	"server-status",
	"server-info",
	"cgi-bin",
	"hnap1",
	"boaform/admin",
	"autodiscover/autodiscover.xml",
	"owa/auth",
	"debug/pprof",
	"actuator/env",
	"actuator/configprops",
	"actuator/heapdump",
	"actuator/logfile",
	"actuator/threaddump",
	"actuator/gateway",
	"vendor/phpunit",
	"_ignition/execute-solution",
	"jenkins/script",
	"jenkins/scripttext",
	"solr/admin",
	"nacos/v1",
	"druid/index.html",
	"geoserver/web",
}, "\n")

// DefaultSensitiveProbePaths 包含常见探测路径以及 AirOpsCat 的部署文件路径。
var DefaultSensitiveProbePaths = strings.Join([]string{
	previousDefaultSensitiveProbePaths,
	"etc/airopscat",
	"var/lib/airopscat",
	"var/backups/airopscat",
	"airopscat.env",
	"initial-admin.env",
	"airopscat.db",
	"airopscat.db-wal",
	"airopscat.db-shm",
}, "\n")

const maxSensitiveProbeRules = 500
const maxSensitiveProbeRuleLen = 128

// builtInNormalPaths 用于防止管理员配置过于宽泛的规则导致控制台自身入口或开放接口被误封。
var builtInNormalPaths = []string{
	"",
	"/",
	"/admin",
	"/admin/settings",
	"/admin/backups",
	"/admin/logs",
	"/admin/servers",
	"/admin/nodes",
	"/admin/accounts",
	"/login",
	"/logout",
	"/healthz",
	"/static/css/app.css",
	"/api/open/guard-sync",
	"/api/open/monitor-report",
	"/api/open/docs-info/example",
	"/subscribe/config/example/ios/clash",
	"/subscribe/nodes/example/clash",
	"/subscribe/rules/clash/direct",
	"/intro",
	"/.well-known/acme-challenge/example",
	"/actuator/health",
}

// SensitiveProbeMatcher 是不可变的敏感路径匹配器，支持并发安全替换和读取。
type SensitiveProbeMatcher struct {
	segments map[string]struct{}
	prefixes []string
	multi    [][]string
}

var defaultSensitiveProbeMatcher = mustParseDefaultSensitiveProbePaths()

func mustParseDefaultSensitiveProbePaths() *SensitiveProbeMatcher {
	_, m, err := ParseSensitiveProbePaths(DefaultSensitiveProbePaths)
	if err != nil {
		panic(err)
	}
	return m
}

// DefaultSensitiveProbeMatcher 返回内置默认敏感路径匹配器。
func DefaultSensitiveProbeMatcher() *SensitiveProbeMatcher {
	return defaultSensitiveProbeMatcher
}

// Match 判断请求路径是否命中任一敏感路径规则。
func (m *SensitiveProbeMatcher) Match(urlPath string) bool {
	if m == nil || (len(m.segments) == 0 && len(m.prefixes) == 0 && len(m.multi) == 0) {
		return false
	}
	clean := strings.ToLower(path.Clean(urlPath))
	parts := strings.Split(strings.TrimPrefix(clean, "/"), "/")
	// 订阅地址的末尾可以是用户自定义备注，其中可以含任意路径片段。
	if len(parts) > 5 && parts[0] == "subscribe" && parts[1] == "config" {
		parts = parts[:5]
	}
	for i, part := range parts {
		if _, ok := m.segments[part]; ok {
			return true
		}
		for _, prefix := range m.prefixes {
			if strings.HasPrefix(part, prefix) {
				return true
			}
		}
		for _, seq := range m.multi {
			if len(seq) > i+1 {
				continue
			}
			matched := true
			start := i + 1 - len(seq)
			for j, want := range seq {
				if parts[start+j] != want {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
	}
	return false
}

// ParseSensitiveProbePaths 解析、校验并规范化敏感路径规则文本（每行一条）。
func ParseSensitiveProbePaths(raw string) (string, *SensitiveProbeMatcher, error) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	lines := strings.Split(raw, "\n")

	m := &SensitiveProbeMatcher{
		segments: make(map[string]struct{}),
	}
	seen := make(map[string]struct{})
	normalized := make([]string, 0, len(lines))

	for _, line := range lines {
		rule := strings.ToLower(strings.TrimSpace(line))
		if rule == "" {
			continue
		}
		rule = strings.Trim(rule, "/")
		if rule == "" {
			return "", nil, fmt.Errorf("%w：敏感路径规则不能为空斜杠", ErrInvalid)
		}
		if len(rule) > maxSensitiveProbeRuleLen {
			return "", nil, fmt.Errorf("%w：单条敏感路径规则不能超过 %d 字符：%s", ErrInvalid, maxSensitiveProbeRuleLen, rule)
		}
		if strings.ContainsAny(rule, " \t?#\\") {
			return "", nil, fmt.Errorf("%w：敏感路径规则不能包含空白、?、# 或反斜杠：%s", ErrInvalid, rule)
		}
		if _, exists := seen[rule]; exists {
			continue
		}
		if len(normalized) >= maxSensitiveProbeRules {
			return "", nil, fmt.Errorf("%w：敏感路径规则总数不能超过 %d 条", ErrInvalid, maxSensitiveProbeRules)
		}

		if strings.Contains(rule, "*") {
			if strings.Contains(rule, "/") || !strings.HasSuffix(rule, "*") {
				return "", nil, fmt.Errorf("%w：通配符 * 仅支持单段前缀形式（如 .env.*）：%s", ErrInvalid, rule)
			}
			prefix := strings.TrimSuffix(rule, "*")
			if strings.Contains(prefix, "*") || len(prefix) < 2 {
				return "", nil, fmt.Errorf("%w：前缀规则长度至少需要 2 个字符且仅末尾允许 *：%s", ErrInvalid, rule)
			}
			if err := checkRuleSelfLock(rule, func(probe *SensitiveProbeMatcher) {
				probe.prefixes = append(probe.prefixes, prefix)
			}); err != nil {
				return "", nil, err
			}
			m.prefixes = append(m.prefixes, prefix)
		} else {
			segs := strings.Split(rule, "/")
			for _, seg := range segs {
				if seg == "" || seg == "." || seg == ".." {
					return "", nil, fmt.Errorf("%w：敏感路径规则片段无效：%s", ErrInvalid, rule)
				}
			}
			if len(segs) == 1 {
				if err := checkRuleSelfLock(rule, func(probe *SensitiveProbeMatcher) {
					probe.segments[segs[0]] = struct{}{}
				}); err != nil {
					return "", nil, err
				}
				m.segments[segs[0]] = struct{}{}
			} else {
				if err := checkRuleSelfLock(rule, func(probe *SensitiveProbeMatcher) {
					probe.multi = append(probe.multi, segs)
				}); err != nil {
					return "", nil, err
				}
				m.multi = append(m.multi, segs)
			}
		}

		seen[rule] = struct{}{}
		normalized = append(normalized, rule)
	}

	return strings.Join(normalized, "\n"), m, nil
}

func checkRuleSelfLock(rule string, add func(*SensitiveProbeMatcher)) error {
	probe := &SensitiveProbeMatcher{segments: make(map[string]struct{})}
	add(probe)
	for _, normalPath := range builtInNormalPaths {
		if probe.Match(normalPath) {
			return fmt.Errorf("%w：敏感路径规则 %q 会误拦截系统正常路径 %s", ErrInvalid, rule, normalPath)
		}
	}
	return nil
}
