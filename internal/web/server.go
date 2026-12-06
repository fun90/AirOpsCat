// Package web 注册路由、中间件和管理页面 handler。
package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fun90/airopscat/internal/deploy"
	"github.com/fun90/airopscat/internal/guard"
	"github.com/fun90/airopscat/internal/singbox"
	"github.com/fun90/airopscat/internal/traffic"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fun90/airopscat/internal/auth"
	"github.com/fun90/airopscat/internal/crypto"
	"github.com/fun90/airopscat/internal/dbbackup"
	"github.com/fun90/airopscat/internal/store"
	assets "github.com/fun90/airopscat/web"
)

type Server struct {
	rotating            sync.Map // 正在换端口封禁的服务器 ID，防止重复提交
	DNSAutoDomains      string   // 自动 DNS 域名 ID 白名单或 all；空表示关闭
	MaintenanceDeployer *deploy.Deployer
	ScriptDir           string // AIROPSCAT_SCRIPTS_DIR 优先于系统配置目录
	Guard               *guard.Aggregator
	Tasks               map[string]*taskState
	Backup              *dbbackup.Manager
	DNSBaseURL          string // 仅测试注入；生产为空，使用固定的 Cloudflare 地址
	TrafficServers      string
	limitMu             sync.Mutex
	limitApplied        map[int64]string // 服务器最近一次成功应用的限速指纹
	MonitorServers      string           // 显式启用 SSH 监控采集的服务器（ID 列表或 all），空表示关闭
	NotifyDisabled      bool             // 开发/演示库带真实 Bark 配置时关闭外发通知
	LocalDashboardFile  string           // 仅在 AIROPSCAT_OUTBOUND_DISABLED=1 本地验收模式生效；实时上报非空时忽略
	Version             string           // 运行版本（由 main.version 注入），展示在页面底部
	IntroStaticDir      string           // 产品介绍页静态产物输出目录；为空时仅内存静态缓存
	DB                  *sql.DB
	Auth                *auth.Service
	Field               *crypto.Cipher // 敏感字段加密
	Deployer            *deploy.Deployer
	loginRate           *auth.RateLimiter
	probeLoad           func(string) ([]byte, error) // 测试可注入探测程序；生产使用内嵌产物
	pages               map[string]*template.Template
	static              *staticSet
	scanBanState        scanAlerts
	introStatic         *introStaticCache
	probeMatcher        atomic.Pointer[store.SensitiveProbeMatcher]
	probeBanHours       atomic.Int64

	deployQ *deployQueue // 后台部署任务队列
	// trafficCollect 仅测试注入；生产为空，经 SSH 读取内核统计。
	trafficCollect func(context.Context, *sql.DB, *crypto.Cipher, int64) (map[string]traffic.Counters, error)
}

type ctxKey int

const (
	userKey ctxKey = iota
	tokenKey
)

func New(db *sql.DB, a *auth.Service, field *crypto.Cipher) (*Server, error) {
	s := &Server{DB: db, Auth: a, Field: field, loginRate: auth.NewRateLimiter(15, time.Minute), pages: map[string]*template.Template{}, introStatic: &introStaticCache{}}
	s.Deployer = deploy.NewDeployer(db, field, func(ctx context.Context, id int64) ([]byte, error) {
		in, err := store.LoadServerConfigInput(ctx, db, id, store.LoadOptions{})
		if err != nil {
			return nil, err
		}
		return singbox.BuildServerConfig(*in)
	})
	s.Deployer.Prepare = func(ctx context.Context, id int64) (*deploy.Prepared, error) {
		captured, err := store.CaptureDeployment(ctx, db, id, store.LoadOptions{})
		if err != nil {
			return nil, err
		}
		body, err := singbox.BuildServerConfig(*captured.Input)
		if err != nil {
			return nil, err
		}
		return &deploy.Prepared{Config: body, Revision: captured.Revision, Snapshots: captured.Snapshots, LimitsKey: limitsKey(captured.Input)}, nil
	}
	s.Deployer.BeforeApply = s.trafficBeforeRestart
	s.Deployer.Applied = func(id int64, key string) {
		s.markLimits(id, key)
		// 整机下发成功即视为部署恢复
		store.AlertResolve(context.Background(), db, alertDeployFail, "server", id, time.Now())
	}
	s.MaintenanceDeployer = deploy.NewDeployer(db, field, nil)
	s.MaintenanceDeployer.CommandTimeout = 30 * time.Minute
	s.Guard = guard.New(db)
	s.deployQ = s.newDeployQueue()
	s.reloadProbeMatcher(context.Background())
	s.reloadProbeBanHours(context.Background())
	s.initTasks()
	staticFS, err := fs.Sub(assets.FS, "static")
	if err != nil {
		return nil, err
	}
	if s.static, err = loadStatic(staticFS); err != nil {
		return nil, err
	}
	tfs := templateFS{FS: assets.FS, static: s.static}
	base, err := template.New("").Funcs(funcs).ParseFS(tfs, baseTemplates...)
	if err != nil {
		return nil, err
	}
	for _, name := range pageNames {
		t, err := template.Must(base.Clone()).ParseFS(tfs, "templates/"+name+".html")
		if err != nil {
			return nil, err
		}
		s.pages[name] = t
	}
	return s, nil
}

// Handler 返回完整的 HTTP 处理链。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", s.static))
	mux.HandleFunc("GET /healthz", s.healthz)
	s.subscriptionRoutes(mux)
	s.introRoutes(mux)
	mux.HandleFunc("POST /api/open/guard-sync", s.guardSync)
	mux.HandleFunc("POST /api/open/monitor-report", s.monitorReport)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.login)
	mux.Handle("POST /logout", s.requireUser(http.HandlerFunc(s.logout)))
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/admin", http.StatusFound) })

	admin := http.NewServeMux()
	admin.HandleFunc("GET /admin", s.dashboard)
	s.serverRoutes(admin)
	s.tagRoutes(admin)
	s.nodeRoutes(admin)
	s.realitySNIRoutes(admin)
	s.deployRoutes(admin)
	s.accountRoutes(admin)
	s.userRoutes(admin)
	s.routeRuleRoutes(admin)
	s.transactionRoutes(admin)
	s.renewalRoutes(admin)
	s.settingsRoutes(admin)
	s.backupRoutes(admin)
	s.dnsRoutes(admin)
	s.alertRoutes(admin)
	s.monitorRoutes(admin)
	s.maintenanceRoutes(admin)
	admin.HandleFunc("GET /admin/tasks", s.taskPage)
	admin.HandleFunc("POST /admin/tasks/{task}/run", s.taskRun)
	admin.HandleFunc("GET /admin/deploy-jobs", s.deployJobsPage)
	mux.Handle("/admin", s.requireRole("ADMIN", admin))
	mux.Handle("/admin/", s.requireRole("ADMIN", admin))

	return recoverer(securityHeaders(probeGuard(sameOrigin(compressResponses(mux)), time.Now, s.matchSensitiveProbe, s.probeBanDuration, s.recordHTTPBan)))
}

func (s *Server) reloadProbeMatcher(ctx context.Context) {
	if s.DB == nil {
		s.probeMatcher.Store(store.DefaultSensitiveProbeMatcher())
		return
	}
	var raw string
	err := s.DB.QueryRowContext(ctx, `SELECT coalesce(config_value,'') FROM system_config WHERE config_key = ?`, store.SensitiveProbePathsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		s.probeMatcher.Store(store.DefaultSensitiveProbeMatcher())
		return
	}
	if err != nil {
		slog.Warn("读取敏感路径配置失败，回退默认规则", "err", err)
		s.probeMatcher.Store(store.DefaultSensitiveProbeMatcher())
		return
	}
	_, matcher, err := store.ParseSensitiveProbePaths(raw)
	if err != nil {
		slog.Warn("解析敏感路径配置失败，回退默认规则", "err", err)
		s.probeMatcher.Store(store.DefaultSensitiveProbeMatcher())
		return
	}
	s.probeMatcher.Store(matcher)
}

func (s *Server) reloadProbeBanHours(ctx context.Context) {
	s.probeBanHours.Store(int64(store.SecurityBanHours(ctx, s.DB)))
}

func (s *Server) probeBanDuration() time.Duration {
	h := s.probeBanHours.Load()
	if h <= 0 {
		h = store.DefaultSecurityBanHours
	}
	return time.Duration(h) * time.Hour
}

func (s *Server) matchSensitiveProbe(urlPath string) bool {
	if m := s.probeMatcher.Load(); m != nil {
		return m.Match(urlPath)
	}
	return store.DefaultSensitiveProbeMatcher().Match(urlPath)
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.DB.PingContext(ctx); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) render(w http.ResponseWriter, page string, status int, data map[string]any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	name := "layout"
	if page == "login" || page == "intro" {
		name = page + ".html"
	}
	if err := s.pages[page].ExecuteTemplate(w, name, data); err != nil {
		slog.Error("渲染页面失败", "page", page, "err", err)
	}
}

// pageData 组装管理页面公共数据。
func (s *Server) pageData(r *http.Request, title, nav string) map[string]any {
	q := r.URL.Query()
	pageURL := ""
	if page := adminPageURL(r.URL.RequestURI()); page != nil {
		pageURL = page.String()
	}
	d := map[string]any{
		"Query":   q.Encode(),
		"Msg":     q.Get("msg"),
		"Err":     q.Get("err"),
		"Title":   title,
		"Nav":     nav,
		"User":    r.Context().Value(userKey).(*store.User),
		"CSRF":    s.Auth.CSRFToken(r.Context().Value(tokenKey).(string)),
		"Version": s.Version,
		"PageURL": pageURL,
		// 导航栏据此提示后台部署进行中
		"DeployActive": s.deployQ.activeJobs(),
	}
	// 自动部署关闭时，layout 统一提示待部署并提供「立即部署」；开启时由后台部署处理，不提示。
	if !s.autoDeployOn(r.Context()) {
		if ids, err := store.PendingDeployServers(r.Context(), s.DB); err == nil {
			d["PendingDeploy"] = len(ids)
		} else {
			slog.Warn("读取待部署服务器失败", "err", err)
		}
	}
	return d
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		if u, _ := s.Auth.Verify(r.Context(), c.Value); u != nil {
			http.Redirect(w, r, "/admin", http.StatusFound)
			return
		}
	}
	s.render(w, "login", http.StatusOK, map[string]any{"Title": "登录", "Version": s.Version})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.loginRate.Allow(auth.ClientIP(r)) {
		http.Error(w, "登录请求过于频繁，请稍后再试", http.StatusTooManyRequests)
		return
	}
	email := r.PostFormValue("email")
	u, err := s.Auth.Login(r.Context(), email, r.PostFormValue("password"))
	if err != nil {
		var locked *auth.LockedError
		msg := err.Error()
		if !errors.Is(err, auth.ErrBadCredentials) && !errors.Is(err, auth.ErrDisabled) && !errors.As(err, &locked) {
			slog.Error("登录失败", "err", err)
			msg = "系统错误，请稍后再试"
		}
		s.render(w, "login", http.StatusUnauthorized, map[string]any{"Title": "登录", "Error": msg, "Email": email, "Version": s.Version})
		return
	}
	maxAge := auth.SessionMaxAge
	if r.PostFormValue("remember") == "on" {
		maxAge = auth.RememberMaxAge
	}
	// 每次登录都签发新令牌，不沿用请求中已有的会话
	auth.SetCookie(w, r, s.Auth.IssueToken(u, maxAge), maxAge)
	http.Redirect(w, r, "/admin", http.StatusSeeOther)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	auth.ClearCookie(w, r)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// requireUser 校验会话；非 GET/HEAD 请求还要校验 CSRF 令牌。
func (s *Server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(auth.CookieName)
		var u *store.User
		if err == nil {
			u, err = s.Auth.Verify(r.Context(), c.Value)
			if err != nil {
				slog.Error("校验会话失败", "err", err)
			}
		}
		if u == nil {
			if r.Method == http.MethodGet {
				http.Redirect(w, r, "/login", http.StatusFound)
			} else {
				http.Error(w, "未登录", http.StatusUnauthorized)
			}
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.Auth.CheckCSRF(c.Value, r.PostFormValue("csrf")) {
			http.Error(w, "CSRF 校验失败", http.StatusForbidden)
			return
		}
		ctx := context.WithValue(context.WithValue(r.Context(), userKey, u), tokenKey, c.Value)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) requireRole(role string, next http.Handler) http.Handler {
	return s.requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(userKey).(*store.User).Role != role {
			http.Error(w, "无权访问", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// sameOrigin 拒绝来自其他站点的表单提交；对外接口（订阅、开放 API）不经浏览器，不做检查。
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || u.Host != r.Host {
					http.Error(w, "跨站请求被拒绝", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if auth.IsHTTPS(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// matchETag 按 RFC 9110 弱比较规则匹配 If-None-Match（兼容反向代理 gzip 后转为弱 ETag W/"..."）。
func matchETag(header, etag string) bool {
	if header == "" {
		return false
	}
	want := strings.TrimPrefix(etag, "W/")
	for part := range strings.SplitSeq(header, ",") {
		tag := strings.TrimSpace(part)
		if tag == "*" || strings.TrimPrefix(tag, "W/") == want {
			return true
		}
	}
	return false
}

func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				slog.Error("请求处理 panic", "path", r.URL.Path, "panic", v)
				http.Error(w, "系统内部错误", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// baseTemplates 是每个页面共用的布局与公共片段。
var baseTemplates = []string{"templates/layout.html", "templates/pager.html", "templates/components.html"}

var pageNames = []string{"login", "intro", "dashboard", "servers", "server_form", "tags", "nodes", "node_form", "reality_sni", "accounts", "account_form", "account_bindings", "users", "tasks", "route_rules", "route_rule_form", "transactions", "renewals", "settings", "logs", "backups", "dns_providers", "domains", "dns_records", "alerts", "monitor", "monitor_detail", "maintenance", "deploy_jobs"}

// pageURL 用结构化参数生成完整地址，避免 html/template 把筛选分隔符编码进 q。
func pageURL(query string, page int) string {
	values, _ := url.ParseQuery(query)
	values.Set("page", strconv.Itoa(page))
	values.Del("msg")
	values.Del("err")
	return "?" + values.Encode()
}

var funcs = template.FuncMap{
	"pageURL":   pageURL,
	"navURL":    navURL,
	"withQuery": withQuery,
	"hasPrefix": strings.HasPrefix,
	"gb":        func(b int64) string { return fmt.Sprintf("%.2f GB", float64(b)/(1<<30)) },
	"dbtime": func(v any) string {
		switch t := v.(type) {
		case time.Time:
			return store.FormatTime(t)
		case *time.Time:
			if t != nil {
				return store.FormatTime(*t)
			}
		}
		return ""
	},
	// dbminute 与 dbtime 同时区，只保留到分钟，用于列表的紧凑展示。
	"dbminute": func(v any) string {
		if t, ok := v.(*time.Time); ok && t != nil {
			return t.In(store.Shanghai).Format("2006-01-02 15:04")
		}
		return ""
	},
	"cents":       store.FormatCents,
	"deref":       func(p *int64) int64 { return *p },
	"installText": installText,
	"accountName": accountName,
	"json":        func(v any) string { b, _ := json.Marshal(v); return string(b) },
	"add":         func(a, b int) int { return a + b },
	// dict 把键值对打包成 map，给子模板传多个参数。
	"dict": func(kv ...any) map[string]any {
		m := make(map[string]any, len(kv)/2)
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	},
	"sub": func(a, b int) int { return a - b },
	// list 把参数打包成切片，供模板 range 固定选项。
	"list":       func(v ...any) []any { return v },
	"act":        act,
	"when":       when,
	"rowActions": rowActions,
	"seq": func(n int) []int {
		r := make([]int, n)
		for i := range r {
			r[i] = i + 1
		}
		return r
	},
}

// idFrom 读取路径 ID，沿用调用方忽略解析错误的行为；需返回 404 的入口使用 pathID。
func idFrom(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

// pathID 要求指定的路径参数是正整数，无效时返回 404。
func pathID(w http.ResponseWriter, r *http.Request, key string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// pageParams 解析分页参数。
func pageParams(r *http.Request) (page, size int) {
	page, _ = strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	return page, 20
}

// fail 记录内部错误并返回通用提示，不把数据库细节暴露给页面。
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	slog.Error("请求失败", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "系统内部错误", http.StatusInternalServerError)
}
