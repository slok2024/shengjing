package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"shengyan/internal/database"
)

// openRealDB 把真实 bible.db 复制到临时目录后打开，避免测试修改项目数据。
func openRealDB(t *testing.T) *database.DB {
	t.Helper()
	src := filepath.Join("..", "..", "bible.db")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("bible.db 不存在，跳过集成测试：%v", err)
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
	db, err := database.Open(dst)
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestLimiterBlocksAndWakes(t *testing.T) {
	l := NewLimiter(2)
	ctx := context.Background()
	if err := l.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.Acquire(ctx) }()

	// 等待第三个请求进入等待队列
	deadline := time.Now().Add(time.Second)
	for {
		snap := l.Snapshot()
		if snap.Waiting == 1 {
			if snap.Active != 2 || snap.Limit != 2 || snap.Total != 2 {
				t.Fatalf("等待状态下统计异常: %+v", snap)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("请求未进入等待队列: %+v", snap)
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-done:
		t.Fatal("并发已满时第三个 Acquire 不应立即成功")
	default:
	}

	l.Release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Release 后等待者应成功: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Release 后等待的请求未被唤醒")
	}
	if snap := l.Snapshot(); snap.Active != 2 || snap.Waiting != 0 {
		t.Fatalf("唤醒后统计异常: %+v", snap)
	}
	l.Release()
	l.Release()
	if snap := l.Snapshot(); snap.Active != 0 {
		t.Fatalf("全部释放后活动数应为 0: %+v", snap)
	}
}

func TestLimiterSetLimitWakesWaiters(t *testing.T) {
	l := NewLimiter(1)
	ctx := context.Background()
	if err := l.Acquire(ctx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- l.Acquire(ctx) }()
	time.Sleep(30 * time.Millisecond)
	l.SetLimit(2) // 调大上限应立即唤醒等待者
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("调大上限后应获得名额: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("调大上限后等待者未被唤醒")
	}
	if snap := l.Snapshot(); snap.Limit != 2 || snap.Active != 2 {
		t.Fatalf("调大上限后统计异常: %+v", snap)
	}
	// 调小上限不影响已在执行的请求，新请求需要等待
	l.SetLimit(1)
	done2 := make(chan error, 1)
	go func() { done2 <- l.Acquire(ctx) }()
	time.Sleep(40 * time.Millisecond)
	select {
	case <-done2:
		t.Fatal("调小上限后新请求不应立即成功")
	default:
	}
	ctx2, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if err := l.Acquire(ctx2); err == nil {
		t.Fatal("等待超时应返回错误")
	}
	if snap := l.Snapshot(); snap.Refused < 1 {
		t.Fatalf("等待放弃计数应增加: %+v", snap)
	}
	// 上限已调小为 1 且当前有 2 个请求在执行：需要释放到活动数低于上限，等待者才能获得名额
	l.Release()
	time.Sleep(30 * time.Millisecond)
	select {
	case <-done2:
		t.Fatal("活动数仍等于上限时等待者不应被唤醒")
	default:
	}
	l.Release()
	select {
	case err := <-done2:
		if err != nil {
			t.Fatalf("释放后应成功: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("释放后等待者未被唤醒")
	}
	l.Release()
	if snap := l.Snapshot(); snap.Active != 0 || snap.Limit != 1 {
		t.Fatalf("最终统计异常: %+v", snap)
	}
}

func TestLimiterClamp(t *testing.T) {
	if got := NewLimiter(0).Limit(); got != DefaultMaxConcurrent {
		t.Fatalf("默认上限应为 %d，得到 %d", DefaultMaxConcurrent, got)
	}
	l := NewLimiter(8)
	l.SetLimit(99999)
	if got := l.Limit(); got != MaxMaxConcurrent {
		t.Fatalf("上限应钳制为 %d，得到 %d", MaxMaxConcurrent, got)
	}
	l.SetLimit(-3)
	if got := l.Limit(); got != DefaultMaxConcurrent {
		t.Fatalf("非正数上限应回退默认值 %d，得到 %d", DefaultMaxConcurrent, got)
	}
}

func TestConcurrencyMiddleware(t *testing.T) {
	db := openRealDB(t)
	srv := New(db, Options{Assets: os.DirFS(filepath.Join("..", "..", "web")), MaxConcurrent: 1})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := &http.Client{Timeout: 2 * time.Second}

	// 占满唯一的名额
	if err := srv.limiter.Acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	// 健康检查不占用并发名额，应立即返回
	resp, err := client.Get(ts.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("健康检查被错误限流: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("健康检查状态码 = %d", resp.StatusCode)
	}
	// 普通 API 请求进入排队；客户端超时后释放
	short := &http.Client{Timeout: 120 * time.Millisecond}
	if _, err := short.Get(ts.URL + "/api/v1/random"); err == nil {
		t.Fatal("并发已满时 API 请求应立即进入排队而非直接返回")
	}
	deadline := time.Now().Add(time.Second)
	for {
		if snap := srv.LimiterStats(); snap.Refused >= 1 || snap.Waiting >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("排队统计未更新: %+v", srv.LimiterStats())
		}
		time.Sleep(5 * time.Millisecond)
	}
	srv.limiter.Release()

	// 释放后请求应恢复正常
	resp, err = client.Get(ts.URL + "/api/v1/random")
	if err != nil {
		t.Fatalf("释放名额后请求失败: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("释放名额后状态码 = %d", resp.StatusCode)
	}
	// 热调整上限
	srv.SetMaxConcurrent(24)
	if snap := srv.LimiterStats(); snap.Limit != 24 || snap.Active != 0 {
		t.Fatalf("热调整后统计异常: %+v", snap)
	}
}
