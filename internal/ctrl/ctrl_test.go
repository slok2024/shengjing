package ctrl

import (
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func discardLogger() *log.Logger { return log.New(io.Discard, "", 0) }

// copyTestDB 把真实 bible.db 复制到临时目录，测试只操作副本。
func copyTestDB(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "bible.db")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("bible.db 不存在，跳过控制器集成测试：%v", err)
	}
	dst := filepath.Join(t.TempDir(), "bible.db")
	in, err := os.Open(src)
	if err != nil {
		t.Fatalf("open source db: %v", err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatalf("create temp db: %v", err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatalf("copy db: %v", err)
	}
	if err := out.Close(); err != nil {
		t.Fatalf("close temp db: %v", err)
	}
	return dst
}

func webAssets() string { return filepath.Join("..", "..", "web") }

func TestConfigNormalizeAndValidate(t *testing.T) {
	def := DefaultConfig()
	if err := def.Validate(); err != nil {
		t.Fatalf("默认配置应合法: %v", err)
	}
	if got := def.Normalize(); got != def {
		t.Fatalf("默认配置规整后不应变化: %+v", got)
	}

	cases := []struct {
		name string
		in   Config
		want Config
	}{
		{"host-lan", Config{Host: "lan", Port: 17890, MaxConcurrent: 8, DBMaxConns: 4}, Config{Host: HostLAN, Port: 17890, MaxConcurrent: 8, DBMaxConns: 4}},
		{"host-localhost", Config{Host: "localhost", Port: 1, MaxConcurrent: 8, DBMaxConns: 4}, Config{Host: HostLocal, Port: 1, MaxConcurrent: 8, DBMaxConns: 4}},
		{"host-empty", Config{Host: "  ", Port: 0, MaxConcurrent: 0, DBMaxConns: 0}, Config{Host: HostLocal, Port: 0, MaxConcurrent: DefaultMaxConcurrent, DBMaxConns: DefaultDBMaxConns}},
		{"port-out", Config{Host: HostLocal, Port: 99999, MaxConcurrent: 8, DBMaxConns: 4}, Config{Host: HostLocal, Port: DefaultPort, MaxConcurrent: 8, DBMaxConns: 4}},
		{"clamp-high", Config{Host: HostLocal, Port: 80, MaxConcurrent: 9999, DBMaxConns: 999}, Config{Host: HostLocal, Port: 80, MaxConcurrent: MaxMaxConcurrent, DBMaxConns: MaxDBMaxConns}},
		{"clamp-low", Config{Host: HostLocal, Port: 80, MaxConcurrent: -5, DBMaxConns: -1}, Config{Host: HostLocal, Port: 80, MaxConcurrent: 1, DBMaxConns: 1}},
	}
	for _, tc := range cases {
		tc.in.DBPath = "  /tmp/x.db  "
		got := tc.in.Normalize()
		tc.want.DBPath = "/tmp/x.db"
		if got != tc.want {
			t.Errorf("%s: Normalize() = %+v，期望 %+v", tc.name, got, tc.want)
		}
	}

	invalid := []Config{
		{Host: "bad host", Port: 17890, MaxConcurrent: 8, DBMaxConns: 4},
		{Host: HostLocal, Port: -1, MaxConcurrent: 8, DBMaxConns: 4},
		{Host: HostLocal, Port: 70000, MaxConcurrent: 8, DBMaxConns: 4},
		{Host: HostLocal, Port: 17890, MaxConcurrent: 0, DBMaxConns: 4},
		{Host: HostLocal, Port: 17890, MaxConcurrent: MaxMaxConcurrent + 1, DBMaxConns: 4},
		{Host: HostLocal, Port: 17890, MaxConcurrent: 8, DBMaxConns: 0},
		{Host: HostLocal, Port: 17890, MaxConcurrent: 8, DBMaxConns: MaxDBMaxConns + 1},
	}
	for _, c := range invalid {
		if err := c.Validate(); err == nil {
			t.Errorf("非法配置应被拒绝: %+v", c)
		}
	}
}

func TestPrepareConfig(t *testing.T) {
	cfg, err := prepareConfig(Config{DBPath: "  ", Host: "localhost", Port: 18080, MaxConcurrent: 16, DBMaxConns: 4})
	if err != nil {
		t.Fatalf("prepareConfig: %v", err)
	}
	if cfg.Host != HostLocal || cfg.DBPath != "" || cfg.Port != 18080 {
		t.Fatalf("prepareConfig 结果异常: %+v", cfg)
	}
	cfg, err = prepareConfig(Config{Host: "局域网", Port: 18080, MaxConcurrent: 16, DBMaxConns: 4})
	if err != nil || cfg.Host != HostLAN {
		t.Fatalf("“局域网”应映射为 0.0.0.0: %+v err=%v", cfg, err)
	}
	cfg, err = prepareConfig(Config{Host: "192.168.1.20", Port: 18080, MaxConcurrent: 16, DBMaxConns: 4})
	if err != nil || cfg.Host != "192.168.1.20" {
		t.Fatalf("具体网卡 IP 应被接受: %+v err=%v", cfg, err)
	}
	if _, err := prepareConfig(Config{Host: "not-an-ip", Port: 18080, MaxConcurrent: 16, DBMaxConns: 4}); err == nil {
		t.Fatal("非法监听地址应报错")
	}
}

func TestLoadSaveConfig(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "conf", "config.json")

	cfg, err := LoadConfig(path)
	if err != nil || cfg != DefaultConfig() {
		t.Fatalf("文件不存在时应返回默认配置: %+v err=%v", cfg, err)
	}
	custom := Config{DBPath: `F:\data\bible.db`, Host: HostLAN, Port: 18080, AutoOpenBrowser: false, MaxConcurrent: 32, DBMaxConns: 6}
	if err := SaveConfig(path, custom); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	got, err := LoadConfig(path)
	if err != nil || got != custom {
		t.Fatalf("读取配置不一致: %+v err=%v", got, err)
	}

	// 部分字段：其余沿用默认值
	partial := filepath.Join(dir, "partial.json")
	if err := os.WriteFile(partial, []byte(`{"host":"0.0.0.0","port":18081,"auto_open_browser":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err = LoadConfig(partial)
	if err != nil {
		t.Fatalf("部分配置读取失败: %v", err)
	}
	want := DefaultConfig()
	want.Host, want.Port, want.AutoOpenBrowser = HostLAN, 18081, false
	if got != want {
		t.Fatalf("部分配置结果异常: %+v，期望 %+v", got, want)
	}

	// 损坏的 JSON 与非法字段：回退默认配置并返回错误
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadConfig(bad); err == nil || got != DefaultConfig() {
		t.Fatalf("损坏配置应回退默认并报错: %+v err=%v", got, err)
	}
	if err := os.WriteFile(bad, []byte(`{"host":"bad","port":70000}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadConfig(bad); err == nil || got != DefaultConfig() {
		t.Fatalf("非法配置应回退默认并报错: %+v err=%v", got, err)
	}
}

func httpGetOK(t *testing.T, url string) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"database":"ok"`) {
		t.Fatalf("GET %s 响应异常: %d %s", url, resp.StatusCode, string(body))
	}
}

func TestControllerLifecycle(t *testing.T) {
	dbFile := copyTestDB(t)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := DefaultConfig()
	cfg.DBPath = dbFile
	cfg.Port = 0 // 自动选择空闲端口
	cfg.AutoOpenBrowser = false
	cfg.MaxConcurrent = 0
	c := New(cfg, cfgPath, os.DirFS(webAssets()), discardLogger(), false)
	defer c.Stop()

	if err := c.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	st := c.Status()
	if !st.Running || st.LocalURL == "" || !strings.HasPrefix(st.LocalURL, "http://127.0.0.1:") {
		t.Fatalf("启动后状态异常: %+v", st)
	}
	if st.MaxConcurrent != DefaultMaxConcurrent || st.DBMaxConns != DefaultDBMaxConns {
		t.Fatalf("默认并发参数异常: %+v", st)
	}
	if st.DBPath != dbFile || st.DBStats.CuvsVerses != 31021 || st.DBStats.Books != 66 || st.DBSize == 0 {
		t.Fatalf("数据库状态异常: path=%s verses=%d books=%d size=%d", st.DBPath, st.DBStats.CuvsVerses, st.DBStats.Books, st.DBSize)
	}
	if len(st.LANURLs) != 0 {
		t.Fatalf("仅本机模式不应暴露局域网地址: %v", st.LANURLs)
	}
	httpGetOK(t, st.LocalURL+"api/v1/health")
	startedAt := st.StartedAt

	// 只改并发数与连接池：热生效，不重启（StartedAt 不变）
	next := c.Config()
	next.MaxConcurrent = 12
	next.DBMaxConns = 4
	if err := c.Apply(next); err != nil {
		t.Fatalf("热更新并发失败: %v", err)
	}
	st = c.Status()
	if !st.Running || !st.StartedAt.Equal(startedAt) {
		t.Fatalf("仅并发/连接池变化不应重启服务: running=%v started=%v", st.Running, st.StartedAt)
	}
	if st.MaxConcurrent != 12 || st.DBMaxConns != 4 {
		t.Fatalf("热更新后参数未生效: %+v", st)
	}
	httpGetOK(t, st.LocalURL+"api/v1/health")
	if saved, err := LoadConfig(cfgPath); err != nil || saved.MaxConcurrent != 12 || saved.DBMaxConns != 4 {
		t.Fatalf("热更新应写入配置文件: %+v err=%v", saved, err)
	}

	// 统计：调用一次随机经文接口后累计请求数增加
	before := c.Status().TotalRequests
	resp, err := http.Get(st.LocalURL + "api/v1/random")
	if err != nil {
		t.Fatalf("random: %v", err)
	}
	resp.Body.Close()
	if after := c.Status().TotalRequests; after != before+1 {
		t.Fatalf("累计请求数应 +1: before=%d after=%d", before, after)
	}

	// 切换到局域网监听（0.0.0.0）：需要重启
	next = c.Config()
	next.Host = HostLAN
	if err := c.Apply(next); err != nil {
		t.Fatalf("切换局域网失败: %v", err)
	}
	st = c.Status()
	if !st.Running || st.Host != HostLAN || !st.StartedAt.After(startedAt) {
		t.Fatalf("切换局域网后状态异常: %+v", st)
	}
	httpGetOK(t, st.LocalURL+"api/v1/health")
	if saved, _ := LoadConfig(cfgPath); saved.Host != HostLAN {
		t.Fatalf("局域网设置未持久化: %+v", saved)
	}

	// 应用无效数据库：报错并自动恢复原配置继续运行
	goodDB := c.Config().DBPath
	badCfg := c.Config()
	badCfg.DBPath = filepath.Join(t.TempDir(), "missing.db")
	if err := c.Apply(badCfg); err == nil {
		t.Fatal("不存在的数据库应导致 Apply 失败")
	}
	st = c.Status()
	if !st.Running || c.Config().DBPath != goodDB {
		t.Fatalf("Apply 失败后应恢复原配置并保持运行: %+v", c.Status())
	}
	// 端口为 0（自动选择）时，恢复原设置后可能使用新的空闲端口，因此读取最新地址
	httpGetOK(t, c.Status().LocalURL+"api/v1/health")
	// 不兼容的文件同样被拒绝
	notDB := filepath.Join(t.TempDir(), "notdb.bin")
	if err := os.WriteFile(notDB, []byte("this is not sqlite"), 0o644); err != nil {
		t.Fatal(err)
	}
	badCfg = c.Config()
	badCfg.DBPath = notDB
	if err := c.Apply(badCfg); err == nil {
		t.Fatal("非 SQLite 文件应导致 Apply 失败")
	}
	if !c.Running() || c.Config().DBPath != goodDB {
		t.Fatalf("非法数据库后服务应保持运行: %+v", c.Status())
	}

	// 重新载入数据库
	if err := c.Reopen(); err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	st = c.Status()
	if !st.Running || st.DBPath != goodDB {
		t.Fatalf("Reopen 后状态异常: %+v", st)
	}
	httpGetOK(t, st.LocalURL+"api/v1/health")

	// 备份
	res, err := c.Backup()
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if info, err := os.Stat(res.Path); err != nil || info.Size() == 0 || res.Size != info.Size() {
		t.Fatalf("备份文件异常: %+v err=%v", res, err)
	}
	if filepath.Dir(filepath.Dir(res.Path)) != filepath.Dir(goodDB) {
		t.Fatalf("备份应位于数据库同级 backups 目录: %s", res.Path)
	}

	// 日志：序号递增、增量读取、包含关键事件
	logs := c.LogsSince(0)
	if len(logs) < 6 {
		t.Fatalf("日志条数过少: %d", len(logs))
	}
	var joined strings.Builder
	for i, e := range logs {
		if i > 0 && e.Seq <= logs[i-1].Seq {
			t.Fatalf("日志序号未递增: %+v", logs[i-1:i+1])
		}
		joined.WriteString(e.Text + "\n")
	}
	text := joined.String()
	for _, want := range []string{"服务已启动", "最大并发请求数已调整为 12", "监听 0.0.0.0", "备份完成", "重新载入"} {
		if !strings.Contains(text, want) {
			t.Errorf("日志缺少 %q", want)
		}
	}
	if rest := c.LogsSince(logs[len(logs)-1].Seq); len(rest) != 0 {
		t.Fatalf("增量读取应返回空: %d", len(rest))
	}

	// 停止后端口关闭、状态归零；再次启动恢复
	lastURL := c.Status().LocalURL
	c.Stop()
	st = c.Status()
	if st.Running || st.LocalURL != "" || st.Port != 0 {
		t.Fatalf("停止后状态异常: %+v", st)
	}
	client := &http.Client{Timeout: 400 * time.Millisecond}
	if resp, err := client.Get(lastURL + "api/v1/health"); err == nil {
		resp.Body.Close()
		t.Fatal("停止后端口仍可访问")
	}
	if err := c.Start(); err != nil {
		t.Fatalf("再次 Start: %v", err)
	}
	defer c.Stop()
	httpGetOK(t, c.Status().LocalURL+"api/v1/health")
}

func TestControllerStartFailureAndRecovery(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cfg := DefaultConfig()
	cfg.DBPath = filepath.Join(t.TempDir(), "nope.db")
	cfg.Port = 0
	c := New(cfg, cfgPath, os.DirFS(webAssets()), discardLogger(), false)
	defer c.Stop()

	err := c.Start()
	if err == nil {
		t.Fatal("数据库不存在时 Start 应失败")
	}
	st := c.Status()
	if st.Running || st.LastError == "" || st.LocalURL != "" {
		t.Fatalf("启动失败后状态异常: %+v", st)
	}
	if !strings.Contains(st.LastError, "不存在") && !strings.Contains(st.LastError, "未找到") {
		t.Fatalf("错误信息应指明数据库缺失: %q", st.LastError)
	}

	// 通过 Apply 指定有效数据库后应能启动
	good := copyTestDB(t)
	fixed := c.Config()
	fixed.DBPath = good
	if err := c.Apply(fixed); err != nil {
		t.Fatalf("修正数据库后 Apply 失败: %v", err)
	}
	st = c.Status()
	if !st.Running || st.LastError != "" {
		t.Fatalf("恢复后状态异常: %+v", st)
	}
	httpGetOK(t, st.LocalURL+"api/v1/health")
}

func TestControllerPortConflict(t *testing.T) {
	dbFile := copyTestDB(t)
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	first := DefaultConfig()
	first.DBPath, first.Port, first.AutoOpenBrowser = dbFile, 0, false
	a := New(first, cfgPath, os.DirFS(webAssets()), discardLogger(), false)
	if err := a.Start(); err != nil {
		t.Fatalf("first Start: %v", err)
	}
	defer a.Stop()
	port := a.Status().Port

	second := DefaultConfig()
	second.DBPath, second.Port, second.AutoOpenBrowser = dbFile, port, false
	b := New(second, filepath.Join(t.TempDir(), "b.json"), os.DirFS(webAssets()), discardLogger(), false)
	err := b.Start()
	if err == nil {
		b.Stop()
		t.Fatalf("端口 %d 已被占用，第二个实例不应启动成功", port)
	}
	if !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("错误信息应提示端口被占用: %v", err)
	}
	// 第一个实例不受影响
	httpGetOK(t, a.Status().LocalURL+"api/v1/health")
	// 第二个实例换用自动端口后可以启动
	b.cfg.Port = 0
	if err := b.Start(); err != nil {
		t.Fatalf("换端口后 Start: %v", err)
	}
	defer b.Stop()
	httpGetOK(t, b.Status().LocalURL+"api/v1/health")
}
