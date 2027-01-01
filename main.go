// 圣言 · 中文圣经研读
// 单文件 Go 后端：内嵌 Web 前端 + SQLite 研读数据库 + 原生服务控制台。
//
// 运行方式：
//   - 直接双击运行：打开「服务控制台」窗口，自动启动本地服务并用默认浏览器打开研读界面；
//   - 控制台模式：shengyan.exe -no-gui -port 17890 -addr 0.0.0.0（适合服务器或脚本）。
package main

import (
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"shengyan/internal/ctrl"
	"shengyan/internal/gui"
)

//go:embed all:web
var embeddedWeb embed.FS

// buildVersion 可在构建时通过 -ldflags "-X main.buildVersion=..." 覆盖。
var buildVersion = "1.1.0"

func main() {
	var (
		dbPath      = flag.String("db", "", "数据库文件路径（覆盖配置文件；默认自动查找程序目录或当前目录的 bible.db）")
		addr        = flag.String("addr", "", "监听地址（覆盖配置文件）：127.0.0.1 仅本机，0.0.0.0 允许局域网访问")
		port        = flag.Int("port", -1, "监听端口（覆盖配置文件；0 表示自动选择空闲端口）")
		concurrency = flag.Int("concurrency", 0, "最大并发请求数（覆盖配置文件，1-512）")
		webDir      = flag.String("web", "", "开发模式：从磁盘目录提供前端资源（默认使用内嵌资源）")
		noGUI       = flag.Bool("no-gui", false, "控制台模式：不创建服务控制台窗口，仅启动 HTTP 服务并输出到终端")
		noBrowser   = flag.Bool("no-browser", false, "本次运行不自动打开浏览器（不修改保存的配置）")
		debug       = flag.Bool("debug", false, "调试模式：输出请求日志到终端")
		version     = flag.Bool("version", false, "显示版本号后退出")
	)
	flag.Parse()
	if *version {
		fmt.Printf("圣言 · 中文圣经研读 v%s\n", buildVersion)
		return
	}

	logger, closeLog := setupLogging(*debug, *noGUI)
	defer closeLog()

	// 1. 读取配置（%APPDATA%\ShengyanBible\config.json），命令行参数优先
	cfgPath := ctrl.ConfigPath()
	cfg, cfgErr := ctrl.LoadConfig(cfgPath)
	applyFlagOverrides(&cfg, *dbPath, *addr, *port, *concurrency)
	cfg = cfg.Normalize()

	// 2. 准备前端资源（内嵌或磁盘目录）
	assets, err := loadAssets(*webDir)
	if err != nil {
		logger.Printf("前端资源加载失败: %v", err)
		fatalUI(*noGUI, "前端资源加载失败", err.Error())
		return
	}

	// 3. 创建控制器（后台服务）
	c := ctrl.New(cfg, cfgPath, assets, logger, *debug)
	if *noBrowser {
		c.SetSuppressBrowser(true) // 仅本次运行生效，不写入配置
	}
	c.Logf(ctrl.LevelInfo, "圣言 v%s 正在启动（配置文件：%s）", buildVersion, cfgPath)
	if cfgErr != nil {
		c.Logf(ctrl.LevelWarn, "%v", cfgErr)
	}

	// 4. 启动服务（失败时不退出：控制台会显示原因，可修改数据库或端口后重试）
	startErr := c.Start()

	// 5. 控制台模式：不创建窗口、不打开浏览器
	if *noGUI {
		if startErr != nil {
			fmt.Fprintf(os.Stderr, "启动失败：%v\n", startErr)
			os.Exit(1)
		}
		st := c.Status()
		fmt.Printf("圣言 · 中文圣经研读 v%s\n", buildVersion)
		fmt.Printf("  本机访问:   %s\n", st.LocalURL)
		for _, u := range st.LANURLs {
			fmt.Printf("  局域网访问: %s\n", u)
		}
		fmt.Printf("  数据库:     %s\n", st.DBPath)
		fmt.Printf("  数据库连接池: %d，最大并发请求: %d\n", st.Config.DBMaxConns, st.MaxConcurrent)
		fmt.Printf("  按 Ctrl+C 停止服务\n")
		waitForSignals(logger)
		c.Stop()
		return
	}

	// 6. 桌面模式：服务就绪且开启「自动打开浏览器」时，立即用默认浏览器打开研读界面
	if startErr == nil && c.ShouldAutoOpenBrowser() {
		if url := c.Status().LocalURL; url != "" {
			if err := gui.OpenInBrowser(url); err != nil {
				c.Logf(ctrl.LevelWarn, "自动打开浏览器失败：%v（可点击「打开研读界面」重试）", err)
			} else {
				c.Logf(ctrl.LevelInfo, "已在默认浏览器中打开研读界面：%s", url)
			}
		}
	}

	// 7. 显示服务控制台，直到窗口关闭
	if err := gui.RunPanel(gui.PanelOptions{Controller: c, Title: "圣言 · 服务控制台", IconID: 1}); err != nil {
		logger.Printf("服务控制台不可用: %v", err)
		if startErr == nil {
			st := c.Status()
			fmt.Printf("研读界面：%s\n", st.LocalURL)
			for _, u := range st.LANURLs {
				fmt.Printf("局域网访问：%s\n", u)
			}
			fmt.Printf("按 Ctrl+C 停止服务\n")
		}
		waitForSignals(logger)
	}

	// 8. 退出前优雅关闭服务并释放数据库
	c.Stop()
	logger.Printf("圣言已退出")
}

func applyFlagOverrides(cfg *ctrl.Config, dbPath, addr string, port, concurrency int) {
	if strings.TrimSpace(dbPath) != "" {
		cfg.DBPath = dbPath
	}
	if strings.TrimSpace(addr) != "" {
		cfg.Host = addr
	}
	if port >= 0 {
		cfg.Port = port
	}
	if concurrency > 0 {
		cfg.MaxConcurrent = concurrency
	}
}

func waitForSignals(logger *log.Logger) {
	sig := make(chan os.Signal, 2)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	s := <-sig
	logger.Printf("收到信号 %v，准备退出", s)
}

func fatalUI(noGUI bool, title, msg string) {
	if noGUI {
		fmt.Fprintf(os.Stderr, "[错误] %s：%s\n", title, msg)
		os.Exit(1)
	}
	gui.ShowError(title, msg)
}

// setupLogging 在桌面模式下把日志写入系统缓存目录，在控制台或调试模式下输出到 stderr。
func setupLogging(debug, noGUI bool) (*log.Logger, func()) {
	if noGUI || debug {
		return log.New(os.Stderr, "", log.LstdFlags), func() {}
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		return log.New(io.Discard, "", 0), func() {}
	}
	dir := filepath.Join(cacheDir, "ShengyanBible")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return log.New(io.Discard, "", 0), func() {}
	}
	logPath := filepath.Join(dir, "app.log")
	if info, err := os.Stat(logPath); err == nil && info.Size() > 2<<20 { // 超过 2MB 轮转一次
		_ = os.Remove(logPath + ".old")
		_ = os.Rename(logPath, logPath+".old")
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return log.New(io.Discard, "", 0), func() {}
	}
	return log.New(f, "", log.LstdFlags), func() { _ = f.Close() }
}

// loadAssets 返回以 web 目录为根的文件系统（内嵌资源或开发目录）。
func loadAssets(webDir string) (fs.FS, error) {
	if strings.TrimSpace(webDir) != "" {
		abs, err := filepath.Abs(webDir)
		if err != nil {
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(abs, "index.html")); err != nil {
			return nil, fmt.Errorf("开发目录 %s 中缺少 index.html", abs)
		}
		return os.DirFS(abs), nil
	}
	sub, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		return nil, fmt.Errorf("内嵌前端资源不可用：%w", err)
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil, fmt.Errorf("内嵌前端资源缺少 index.html：%w", err)
	}
	return sub, nil
}
