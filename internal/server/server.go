// Package server 提供本地 HTTP API 与嵌入式前端资源服务。
package server

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"shengyan/internal/database"
)

// Options 是创建 Server 的选项。
type Options struct {
	Assets fs.FS
	Logger *log.Logger
	Debug  bool
	// MaxConcurrent 是允许同时处理的 API 请求数上限；<=0 时使用 DefaultMaxConcurrent。
	MaxConcurrent int
}

// 并发已满时请求的最长排队等待时间，超时返回 503。
const queueWaitTimeout = 20 * time.Second

// Server 聚合数据库、静态资源与路由。
type Server struct {
	db        *database.DB
	assets    fs.FS
	logger    *log.Logger
	debug     bool
	mux       *http.ServeMux
	handler   http.Handler
	startedAt time.Time

	backupMu sync.Mutex
	limiter  *Limiter

	assetMu    sync.RWMutex
	assetCache map[string]cachedAsset
}

type cachedAsset struct {
	data        []byte
	etag        string
	contentType string
}

// New 创建服务器并注册路由。
func New(db *database.DB, opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = log.Default()
	}
	s := &Server{
		db: db, assets: opts.Assets, logger: logger, debug: opts.Debug,
		mux: http.NewServeMux(), startedAt: time.Now(), assetCache: map[string]cachedAsset{},
		limiter: NewLimiter(opts.MaxConcurrent),
	}
	s.routes()
	s.handler = s.middleware(s.mux)
	return s
}

// Handler 返回带中间件的 http.Handler。
func (s *Server) Handler() http.Handler { return s.handler }

// DB 返回底层数据库对象。
func (s *Server) DB() *database.DB { return s.db }

// SetMaxConcurrent 在运行时调整最大并发请求数。
func (s *Server) SetMaxConcurrent(n int) { s.limiter.SetLimit(n) }

// LimiterStats 返回并发限制器的实时统计。
func (s *Server) LimiterStats() LimiterSnapshot {
	return s.limiter.Snapshot()
}

func (s *Server) routes() {
	m := s.mux

	// 前端静态资源
	m.HandleFunc("GET /", s.handleStatic)

	// 健康检查与启动聚合
	m.HandleFunc("GET /api/v1/health", s.handleHealth)
	m.HandleFunc("GET /api/v1/bootstrap", s.handleBootstrap)
	m.HandleFunc("GET /api/v1/daily", s.handleDaily)
	m.HandleFunc("GET /api/v1/daily/{id}", s.handleDailyByID)
	m.HandleFunc("GET /api/v1/random", s.handleRandom)
	m.HandleFunc("GET /api/v1/resolve", s.handleResolve)

	// 书卷与读经
	m.HandleFunc("GET /api/v1/books/{id}", s.handleBook)
	m.HandleFunc("GET /api/v1/passage", s.handlePassage)
	m.HandleFunc("GET /api/v1/crossrefs", s.handleCrossRefs)

	// 搜索
	m.HandleFunc("GET /api/v1/search", s.handleSearch)
	m.HandleFunc("GET /api/v1/search/history", s.handleSearchHistory)
	m.HandleFunc("DELETE /api/v1/search/history", s.handleClearSearchHistory)

	// 百科、主题
	m.HandleFunc("GET /api/v1/encyclopedia", s.handleEncyclopediaList)
	m.HandleFunc("GET /api/v1/encyclopedia/{slug}", s.handleEncyclopediaDetail)
	m.HandleFunc("GET /api/v1/topics", s.handleTopics)
	m.HandleFunc("GET /api/v1/topics/{slug}", s.handleTopicDetail)

	// 读经计划
	m.HandleFunc("GET /api/v1/plans", s.handlePlans)
	m.HandleFunc("GET /api/v1/plans/{id}", s.handlePlan)
	m.HandleFunc("POST /api/v1/plans/{id}/start", s.handlePlanStart)
	m.HandleFunc("POST /api/v1/plans/{id}/progress", s.handlePlanProgress)
	m.HandleFunc("DELETE /api/v1/plans/{id}", s.handlePlanAbandon)

	// 用户数据
	m.HandleFunc("POST /api/v1/reading/progress", s.handleReadingProgress)
	m.HandleFunc("GET /api/v1/user/summary", s.handleUserSummary)
	m.HandleFunc("GET /api/v1/annotations", s.handleAnnotations)
	m.HandleFunc("POST /api/v1/bookmarks", s.handleBookmark)
	m.HandleFunc("POST /api/v1/highlights", s.handleHighlight)
	m.HandleFunc("POST /api/v1/notes", s.handleNote)
	m.HandleFunc("GET /api/v1/library", s.handleLibrary)
	m.HandleFunc("GET /api/v1/export/markdown", s.handleExportMarkdown)

	// 系统
	m.HandleFunc("GET /api/v1/system/info", s.handleSystemInfo)
	m.HandleFunc("POST /api/v1/system/backup", s.handleBackup)
	m.HandleFunc("POST /api/v1/system/optimize", s.handleOptimize)

	// 未匹配的 API 路径在 handleStatic 中统一返回 JSON 404
}

// middleware 添加安全响应头、来源校验与 panic 恢复。
func (s *Server) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Printf("[panic] %s %s: %v", r.Method, r.URL.Path, rec)
				writeError(w, http.StatusInternalServerError, "服务器内部错误")
			}
			if s.debug {
				s.logger.Printf("%s %s -> %s (%s)", r.Method, r.URL.RequestURI(), "-", time.Since(start).Round(time.Microsecond))
			}
		}()

		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		} else {
			h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; media-src 'self' blob:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'")
		}

		// 对写操作做同源校验，防止其他网页跨站调用本地接口
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions && strings.HasPrefix(r.URL.Path, "/api/") {
			if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
				if u, err := url.Parse(origin); err != nil || !strings.EqualFold(u.Host, r.Host) {
					writeError(w, http.StatusForbidden, "拒绝跨站请求")
					return
				}
			}
		}
		// 并发保护：限制同时处理的 API 请求数（健康检查不占用名额，供控制台监控使用）
		if s.limiter != nil && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/v1/health" {
			ctx, cancel := context.WithTimeout(r.Context(), queueWaitTimeout)
			err := s.limiter.Acquire(ctx)
			cancel()
			if err != nil {
				if errors.Is(err, context.DeadlineExceeded) && r.Context().Err() == nil {
					w.Header().Set("Retry-After", "2")
					writeError(w, http.StatusServiceUnavailable, "当前访问繁忙，请稍后重试")
				}
				return
			}
			defer s.limiter.Release()
		}
		next.ServeHTTP(w, r)
	})
}

// ---------- JSON 响应辅助 ----------

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

// publicMessage 去掉内部错误前缀，向前端返回干净的中文提示。
func publicMessage(err error) string {
	msg := err.Error()
	switch msg {
	case "not found":
		return "未找到相关内容"
	case "bad request":
		return "请求参数不正确"
	}
	for _, prefix := range []string{"bad request: ", "not found: "} {
		msg = strings.TrimPrefix(msg, prefix)
	}
	return msg
}

// writeDBError 将数据库层错误映射为 HTTP 状态码。
func (s *Server) writeDBError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, database.ErrBadRequest):
		writeError(w, http.StatusBadRequest, publicMessage(err))
	case errors.Is(err, database.ErrNotFound):
		writeError(w, http.StatusNotFound, publicMessage(err))
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		// 客户端主动断开或超时，无需再写响应
	default:
		s.logger.Printf("[error] %v", err)
		writeError(w, http.StatusInternalServerError, "服务器内部错误，请稍后重试")
	}
}

// decodeJSON 读取并解析 JSON 请求体（限制 1MB）。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("请求数据格式不正确：%w", err)
	}
	return nil
}

func queryInt(r *http.Request, name string, def int) int {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func queryFloat(r *http.Request, name string, def float64) float64 {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

// ---------- 静态资源 ----------

func detectContentType(name string, data []byte) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(ext); ct != "" {
		return ct
	}
	return http.DetectContentType(data)
}

func (s *Server) loadAsset(name string) (cachedAsset, bool, error) {
	// 每次从 fs.FS 读取：内嵌资源在内存中，磁盘开发模式则能立即看到改动；浏览器侧依靠 ETag 协商缓存。
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		return cachedAsset{}, false, err
	}
	sum := sha1.Sum(data)
	return cachedAsset{data: data, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, contentType: detectContentType(name, data)}, true, nil
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "接口不存在")
		return
	}
	upath := path.Clean("/" + r.URL.Path)
	name := strings.TrimPrefix(upath, "/")
	if name == "" || strings.HasSuffix(upath, "/") {
		name = "index.html"
	}
	// 拒绝目录穿越
	if strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	ca, ok, err := s.loadAsset(name)
	if err != nil {
		// 单页应用回退：非资源请求交给 index.html
		if !strings.Contains(path.Base(name), ".") {
			ca, ok, err = s.loadAsset("index.html")
		}
	}
	if err != nil || !ok {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ca.contentType)
	h.Set("ETag", ca.etag)
	h.Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == ca.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(ca.data)
}
