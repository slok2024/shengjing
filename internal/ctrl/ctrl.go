package ctrl

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"shengyan/internal/database"
	"shengyan/internal/server"
)

// 日志级别（用于控制台着色/图标）。
const (
	LevelInfo  = "info"
	LevelOK    = "ok"
	LevelWarn  = "warn"
	LevelError = "error"
)

// LogEntry 是一条带序号的后台运行日志，控制台按序号增量拉取。
type LogEntry struct {
	Seq   uint64
	Time  string
	Level string
	Text  string
}

// Status 是服务运行状态快照，供桌面控制台轮询显示。
type Status struct {
	Running         bool
	LastError       string
	Config          Config
	DBPath          string // 当前实际使用的数据库文件
	DBSize          int64
	DBStats         database.Stats
	DBAppVersion    string
	Host            string
	Port            int
	LocalURL        string
	LANURLs         []string
	UptimeSeconds   int64
	StartedAt       time.Time
	MaxConcurrent   int
	Active          int
	Waiting         int
	TotalRequests   uint64
	RefusedRequests uint64
	DBConnsOpen     int
	DBMaxConns      int
}

// Controller 管理数据库、HTTP 服务与可热应用的配置。
type Controller struct {
	mu      sync.Mutex
	cfg     Config
	cfgPath string
	assets  fs.FS
	logger  *log.Logger
	debug   bool

	db           *database.DB
	srv          *server.Server
	httpSrv      *http.Server
	running      bool
	startedAt    time.Time
	actualPort   int
	activeDBPath string
	lastErr      string

	// suppressBrowser 为运行时开关（命令行 -no-browser），只影响本次运行，不写入配置。
	suppressBrowser bool

	backupMu sync.Mutex

	logMu  sync.Mutex
	logs   []LogEntry
	logSeq uint64
}

const maxLogEntries = 600

// New 创建控制器。cfg 会被规整为合法范围；assets 为前端静态资源文件系统。
func New(cfg Config, cfgPath string, assets fs.FS, logger *log.Logger, debug bool) *Controller {
	if logger == nil {
		logger = log.Default()
	}
	return &Controller{cfg: cfg.Normalize(), cfgPath: cfgPath, assets: assets, logger: logger, debug: debug}
}

// Logf 追加一条运行日志，并同步写入底层日志文件/控制台。
func (c *Controller) Logf(level, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	now := time.Now()
	c.logMu.Lock()
	c.logSeq++
	c.logs = append(c.logs, LogEntry{Seq: c.logSeq, Time: now.Format("15:04:05"), Level: level, Text: msg})
	if len(c.logs) > maxLogEntries {
		c.logs = append([]LogEntry(nil), c.logs[len(c.logs)-maxLogEntries:]...)
	}
	c.logMu.Unlock()
	if c.logger != nil {
		c.logger.Printf("[%s] %s", level, msg)
	}
}

// LogsSince 返回序号大于 afterSeq 的日志，供界面增量刷新。
func (c *Controller) LogsSince(afterSeq uint64) []LogEntry {
	c.logMu.Lock()
	defer c.logMu.Unlock()
	if len(c.logs) == 0 || c.logs[len(c.logs)-1].Seq <= afterSeq {
		return nil
	}
	// 二分查找第一条 Seq > afterSeq 的记录
	idx := sort.Search(len(c.logs), func(i int) bool { return c.logs[i].Seq > afterSeq })
	out := make([]LogEntry, len(c.logs)-idx)
	copy(out, c.logs[idx:])
	return out
}

// SetSuppressBrowser 设置是否在本次运行中抑制自动打开浏览器（不改变持久化配置）。
func (c *Controller) SetSuppressBrowser(v bool) {
	c.mu.Lock()
	c.suppressBrowser = v
	c.mu.Unlock()
}

// ShouldAutoOpenBrowser 返回当前是否应自动用浏览器打开研读界面。
func (c *Controller) ShouldAutoOpenBrowser() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg.AutoOpenBrowser && !c.suppressBrowser
}

// Config 返回当前生效的配置副本。
func (c *Controller) Config() Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// ConfigPath 返回配置文件路径。
func (c *Controller) ConfigPath() string { return c.cfgPath }

// Running 返回服务是否处于运行状态。
func (c *Controller) Running() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.running
}

// Start 启动服务（打开数据库并监听 TCP 端口）。
func (c *Controller) Start() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return nil
	}
	return c.startLocked()
}

// Stop 停止服务并关闭数据库。
func (c *Controller) Stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.running && c.httpSrv == nil && c.db == nil {
		return
	}
	c.stopLocked("服务已停止，数据库已安全关闭")
}

// Reopen 重新打开当前配置的数据库并重启服务（用于数据库文件被外部更新后的重新载入）。
func (c *Controller) Reopen() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.Logf(LevelInfo, "正在重新载入数据库…")
	c.stopLocked("")
	if err := c.startLocked(); err != nil {
		return err
	}
	c.saveConfigLocked()
	return nil
}

// Apply 校验并应用新配置：
//   - 仅并发数/连接池变化：立即热生效，无需重启；
//   - 监听地址、端口、数据库路径变化：重启 HTTP 服务，失败时自动恢复原配置；
//   - 服务处于停止状态时：直接尝试以新配置启动。
func (c *Controller) Apply(newCfg Config) error {
	newCfg, err := prepareConfig(newCfg)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old := c.cfg
	needsRestart := newCfg.Host != old.Host || newCfg.Port != old.Port || newCfg.DBPath != old.DBPath

	if !needsRestart {
		c.cfg = newCfg
		if !c.running {
			if err := c.startLocked(); err != nil {
				c.cfg = old
				return err
			}
			c.saveConfigLocked()
			c.Logf(LevelOK, "设置已保存并启动服务")
			return nil
		}
		if newCfg.DBMaxConns != old.DBMaxConns && c.db != nil {
			c.db.SetMaxOpenConns(newCfg.DBMaxConns)
			c.Logf(LevelOK, "数据库连接池上限已调整为 %d（立即生效）", newCfg.DBMaxConns)
		}
		if newCfg.MaxConcurrent != old.MaxConcurrent && c.srv != nil {
			c.srv.SetMaxConcurrent(newCfg.MaxConcurrent)
			c.Logf(LevelOK, "最大并发请求数已调整为 %d（立即生效）", newCfg.MaxConcurrent)
		}
		if newCfg.AutoOpenBrowser != old.AutoOpenBrowser {
			if newCfg.AutoOpenBrowser {
				c.Logf(LevelOK, "已开启：启动后自动在浏览器打开研读界面")
			} else {
				c.Logf(LevelOK, "已关闭：启动后自动在浏览器打开研读界面")
			}
		}
		c.saveConfigLocked()
		return nil
	}

	wasRunning := c.running
	if wasRunning {
		c.Logf(LevelInfo, "正在应用新设置并重启服务…")
		c.stopLocked("")
	}
	c.cfg = newCfg
	if err := c.startLocked(); err != nil {
		c.Logf(LevelWarn, "新设置无法启动服务：%v，正在恢复原设置…", err)
		c.cfg = old
		if wasRunning {
			if err2 := c.startLocked(); err2 != nil {
				c.Logf(LevelError, "恢复原设置失败：%v", err2)
				return fmt.Errorf("%v；且恢复原设置失败：%v", err, err2)
			}
			c.Logf(LevelInfo, "已恢复原设置并重新启动服务")
		}
		return err
	}
	c.saveConfigLocked()
	return nil
}

// prepareConfig 清理输入并做完整校验（与 Normalize 不同，越界数值会明确报错而不是静默修正）。
func prepareConfig(cfg Config) (Config, error) {
	cfg.DBPath = strings.TrimSpace(cfg.DBPath)
	if cfg.DBPath != "" {
		if abs, err := filepath.Abs(cfg.DBPath); err == nil {
			cfg.DBPath = abs
		}
	}
	switch strings.ToLower(strings.TrimSpace(cfg.Host)) {
	case "localhost", "local", "本机", "仅本机":
		cfg.Host = HostLocal
	case "lan", "any", "all", "所有网卡", "局域网":
		cfg.Host = HostLAN
	default:
		cfg.Host = strings.TrimSpace(cfg.Host)
	}
	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c *Controller) saveConfigLocked() {
	if err := SaveConfig(c.cfgPath, c.cfg); err != nil {
		c.Logf(LevelWarn, "保存配置文件失败：%v（本次设置仅在本次运行期间有效）", err)
	}
}

// startLocked 在持有 c.mu 的前提下打开数据库并启动 HTTP 服务。
func (c *Controller) startLocked() error {
	path, err := ResolveDBPath(c.cfg.DBPath)
	if err != nil {
		c.lastErr = err.Error()
		c.Logf(LevelError, "无法启动服务：%v", err)
		return err
	}
	db, err := database.Open(path)
	if err != nil {
		msg := "无法打开数据库：" + err.Error()
		c.lastErr = msg
		c.Logf(LevelError, "%s", msg)
		return errors.New(msg)
	}
	db.SetMaxOpenConns(c.cfg.DBMaxConns)

	srv := server.New(db, server.Options{
		Assets: c.assets, Logger: c.logger, Debug: c.debug, MaxConcurrent: c.cfg.MaxConcurrent,
	})

	addr := net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = db.Close()
		friendly := friendlyListenError(c.cfg.Host, c.cfg.Port, err)
		c.lastErr = friendly
		c.Logf(LevelError, "无法启动服务：%s", friendly)
		return errors.New(friendly)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	httpSrv := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	c.db = db
	c.srv = srv
	c.httpSrv = httpSrv
	c.running = true
	c.startedAt = time.Now()
	c.actualPort = port
	c.activeDBPath = path
	c.lastErr = ""

	hs := httpSrv
	go func() {
		err := hs.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			c.Logf(LevelError, "HTTP 服务异常退出：%v", err)
			c.mu.Lock()
			if c.httpSrv == hs {
				c.running = false
				c.lastErr = "服务异常退出：" + err.Error()
			}
			c.mu.Unlock()
		}
	}()

	st := db.Stats()
	c.Logf(LevelOK, "服务已启动：%s（数据库 %s，%d 卷 %d 节经文，%d 个译本，%.1f MB）",
		c.localURL(port), path, st.Books, st.CuvsVerses, st.Translations, float64(fileSize(path))/1048576)
	c.Logf(LevelInfo, "运行参数：最大并发 %d · 数据库连接池 %d · 监听 %s", c.cfg.MaxConcurrent, c.cfg.DBMaxConns, addr)
	if c.cfg.Host == HostLAN {
		ips := lanIPv4s()
		if len(ips) == 0 {
			c.Logf(LevelWarn, "未检测到可用的局域网 IPv4 地址，请检查网络连接")
		} else {
			urls := make([]string, 0, len(ips))
			for _, ip := range ips {
				urls = append(urls, fmt.Sprintf("http://%s:%d/", ip, port))
			}
			c.Logf(LevelInfo, "局域网访问已开启：%s", strings.Join(urls, "  "))
			c.Logf(LevelWarn, "提示：局域网内任何设备都可访问并写入笔记/收藏；若无法访问，请在 Windows 防火墙中允许本程序通过专用网络")
		}
	}
	return nil
}

// stopLocked 在持有 c.mu 的前提下停止 HTTP 服务并关闭数据库。
func (c *Controller) stopLocked(logMsg string) {
	hs, db := c.httpSrv, c.db
	was := c.running || hs != nil || db != nil
	c.running = false
	c.httpSrv = nil
	c.srv = nil
	c.db = nil
	c.actualPort = 0
	if hs != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		_ = hs.Shutdown(ctx)
		cancel()
	}
	if db != nil {
		_ = db.Close()
	}
	if was && logMsg != "" {
		c.Logf(LevelInfo, "%s", logMsg)
	}
}

// Backup 通过 VACUUM INTO 生成一致性快照，备份文件位于数据库同级的 backups 目录。
func (c *Controller) Backup() (database.BackupResult, error) {
	c.backupMu.Lock()
	defer c.backupMu.Unlock()

	c.mu.Lock()
	db := c.db
	c.mu.Unlock()
	if db == nil {
		return database.BackupResult{}, errors.New("服务未运行，无法备份数据库")
	}
	c.Logf(LevelInfo, "正在生成数据库一致性备份（VACUUM INTO）…")
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	res, err := db.Backup(ctx)
	if err != nil {
		c.Logf(LevelError, "备份失败：%v", err)
		return res, err
	}
	c.Logf(LevelOK, "备份完成：%s（%.1f MB，用时 %.2f 秒）", res.Path, float64(res.Size)/1048576, res.ElapsedMS/1000)
	return res, nil
}

// Status 返回服务运行状态快照（不做任何阻塞式数据库查询，适合高频轮询）。
func (c *Controller) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	st := Status{
		Running: c.running, LastError: c.lastErr, Config: c.cfg, Host: c.cfg.Host,
		DBPath: c.activeDBPath, Port: c.cfg.Port, MaxConcurrent: c.cfg.MaxConcurrent,
		DBMaxConns: c.cfg.DBMaxConns,
	}
	if c.db != nil {
		st.DBStats = c.db.Stats()
		st.DBAppVersion = c.db.App().Version
		if st.DBPath == "" {
			st.DBPath = c.db.Path
		}
		if info, err := os.Stat(c.db.Path); err == nil {
			st.DBSize = info.Size()
		}
		st.DBConnsOpen = c.db.SQL().Stats().OpenConnections
	}
	if c.running && c.actualPort > 0 {
		st.Port = c.actualPort
		st.LocalURL = c.localURL(c.actualPort)
		st.StartedAt = c.startedAt
		st.UptimeSeconds = int64(time.Since(c.startedAt).Seconds())
		if c.cfg.Host == HostLAN {
			for _, ip := range lanIPv4s() {
				st.LANURLs = append(st.LANURLs, fmt.Sprintf("http://%s:%d/", ip, c.actualPort))
			}
		}
	}
	if c.srv != nil {
		ls := c.srv.LimiterStats()
		st.MaxConcurrent = ls.Limit
		st.Active = ls.Active
		st.Waiting = ls.Waiting
		st.TotalRequests = ls.Total
		st.RefusedRequests = ls.Refused
	}
	return st
}

func (c *Controller) localURL(port int) string {
	return fmt.Sprintf("http://%s:%d/", HostLocal, port)
}

// ---------- 辅助函数 ----------

func parseIPv4(s string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return nil
	}
	if v4 := ip.To4(); v4 != nil {
		return v4
	}
	return nil
}

// lanIPv4s 返回本机可用于局域网访问的 IPv4 地址（排除回环与 169.254 链路本地地址）。
func lanIPv4s() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, a := range addrs {
		var ip net.IP
		switch v := a.(type) {
		case *net.IPNet:
			ip = v.IP
		case *net.IPAddr:
			ip = v.IP
		}
		v4 := ip.To4()
		if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() || v4.IsUnspecified() {
			continue
		}
		s := v4.String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func fileSize(path string) int64 {
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}

// friendlyListenError 将系统网络错误翻译为可操作的中文提示。
func friendlyListenError(host string, port int, err error) string {
	target := net.JoinHostPort(host, strconv.Itoa(port))
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, syscall.EADDRINUSE) || strings.Contains(msg, "address already in use") || strings.Contains(msg, "only one usage of each socket address"):
		return fmt.Sprintf("端口 %d 已被占用，请更换端口或先关闭占用该端口的程序", port)
	case errors.Is(err, syscall.EACCES) || strings.Contains(msg, "permission denied") || strings.Contains(msg, "access permissions"):
		return fmt.Sprintf("无法监听 %s：端口 %d 被系统保留或权限不足，请改用其他端口（如 17890）", target, port)
	default:
		return fmt.Sprintf("无法监听 %s：%v", target, err)
	}
}

// ResolveDBPath 解析数据库路径：指定路径必须存在；未指定时依次查找程序目录、当前目录下的 bible.db，
// 最后回退到环境变量 SHENGYAN_DB。
func ResolveDBPath(configured string) (string, error) {
	if s := strings.TrimSpace(configured); s != "" {
		abs, err := filepath.Abs(s)
		if err != nil {
			return "", err
		}
		info, err := os.Stat(abs)
		if err != nil {
			return "", fmt.Errorf("指定的数据库文件不存在：%s", abs)
		}
		if info.IsDir() {
			return "", fmt.Errorf("指定的路径是文件夹而不是数据库文件：%s", abs)
		}
		return abs, nil
	}
	if s := strings.TrimSpace(os.Getenv("SHENGYAN_DB")); s != "" {
		abs, err := filepath.Abs(s)
		if err != nil {
			return "", err
		}
		if info, err := os.Stat(abs); err != nil || info.IsDir() {
			return "", fmt.Errorf("环境变量 SHENGYAN_DB 指向的数据库不存在：%s", abs)
		}
		return abs, nil
	}
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "bible.db"))
	}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "bible.db"))
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	if len(candidates) > 0 {
		return "", fmt.Errorf("未找到 bible.db，请点击「选择数据库…」手动指定。已查找：%s", strings.Join(candidates, "；"))
	}
	return "", errors.New("未找到 bible.db，请手动选择数据库文件")
}
