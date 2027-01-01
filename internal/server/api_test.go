package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"shengyan/internal/database"
)

type testClient struct {
	t    *testing.T
	base string
	hc   *http.Client
}

func (c *testClient) do(method, path string, body any, headers map[string]string) (int, http.Header, []byte) {
	c.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("marshal body: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.base+path, rdr)
	if err != nil {
		c.t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		c.t.Fatalf("read body: %v", err)
	}
	return resp.StatusCode, resp.Header, data
}

func (c *testClient) mustJSON(method, path string, body any, out any) {
	c.t.Helper()
	status, _, data := c.do(method, path, body, nil)
	if status != http.StatusOK {
		c.t.Fatalf("%s %s => HTTP %d: %s", method, path, status, string(data))
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			c.t.Fatalf("%s %s decode: %v\n%s", method, path, err, string(data))
		}
	}
}

// setupTestServer 把真实 bible.db 复制到临时目录后启动服务，避免测试污染用户数据。
func setupTestServer(t *testing.T) (*testClient, *database.DB) {
	t.Helper()
	src := filepath.Join("..", "..", "bible.db")
	if _, err := os.Stat(src); err != nil {
		t.Skipf("bible.db 不存在，跳过集成测试：%v", err)
	}
	webDir := filepath.Join("..", "..", "web")
	if _, err := os.Stat(filepath.Join(webDir, "index.html")); err != nil {
		t.Skipf("web 目录不存在，跳过集成测试：%v", err)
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
	// 清空可能存在的用户数据，保证断言稳定
	db, err := database.Open(dst)
	if err != nil {
		t.Fatalf("open temp db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, table := range []string{"bookmarks", "highlights", "notes", "user_plans", "plan_progress", "reading_progress", "reading_activity", "search_history"} {
		if _, err := db.SQL().Exec("DELETE FROM " + table); err != nil {
			t.Fatalf("clean %s: %v", table, err)
		}
	}
	assets := os.DirFS(webDir)
	srv := New(db, Options{Assets: assets})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &testClient{t: t, base: ts.URL, hc: &http.Client{Timeout: 30 * time.Second}}, db
}

func TestStaticAndSecurityHeaders(t *testing.T) {
	c, _ := setupTestServer(t)
	status, hdr, body := c.do(http.MethodGet, "/", nil, nil)
	if status != 200 || !strings.Contains(string(body), "圣言") || !strings.Contains(string(body), `id="appBoot"`) {
		t.Fatalf("index.html 异常: status=%d len=%d", status, len(body))
	}
	if csp := hdr.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "object-src 'none'") {
		t.Fatalf("CSP 响应头缺失或不完整: %q", csp)
	}
	etag := hdr.Get("ETag")
	if etag == "" {
		t.Fatal("静态资源缺少 ETag")
	}
	status, _, js := c.do(http.MethodGet, "/js/app.js", nil, nil)
	if status != 200 || !strings.Contains(string(js), "core.js") {
		t.Fatalf("app.js 异常: status=%d body=%q", status, string(js[:min(len(js), 80)]))
	}
	// 条件请求 304
	status, _, _ = c.do(http.MethodGet, "/css/app.css", nil, map[string]string{"If-None-Match": etag})
	if status != http.StatusNotModified {
		// 用 css 自身的 ETag 验证协商缓存
		_, h2, _ := c.do(http.MethodGet, "/css/app.css", nil, nil)
		status, _, _ = c.do(http.MethodGet, "/css/app.css", nil, map[string]string{"If-None-Match": h2.Get("ETag")})
	}
	if status != http.StatusNotModified {
		t.Fatalf("静态资源条件请求应返回 304，实际 %d", status)
	}
	// 未知接口返回 JSON 404
	status, hdr, body = c.do(http.MethodGet, "/api/v1/nope", nil, nil)
	if status != 404 || !strings.Contains(hdr.Get("Content-Type"), "application/json") || !strings.Contains(string(body), "接口不存在") {
		t.Fatalf("未知 API 应返回 JSON 404，实际 %d %s", status, string(body))
	}
	// 跨站写请求被拒绝
	status, _, _ = c.do(http.MethodPost, "/api/v1/bookmarks", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "active": true}, map[string]string{"Origin": "https://evil.example"})
	if status != http.StatusForbidden {
		t.Fatalf("跨站 Origin 应被拒绝（403），实际 %d", status)
	}
}

func TestBootstrapAndPassage(t *testing.T) {
	c, _ := setupTestServer(t)
	var boot database.Bootstrap
	c.mustJSON("GET", "/api/v1/bootstrap", nil, &boot)
	s := boot.Stats
	if s.Books != 66 || s.Chapters != 1189 || s.CuvsVerses != 31021 || s.Translations != 7 || s.CrossRefs != 344799 || s.Encyclopedia != 76 || s.Topics != 15 || s.Plans != 7 {
		t.Fatalf("统计不符合预期: %+v", s)
	}
	if len(boot.Books) != 66 || boot.Books[42].Name != "约翰福音" || boot.Books[42].KeyVerseText == "" {
		t.Fatalf("书卷元数据异常")
	}
	if len(boot.Translations) != 7 || !boot.Translations[0].IsDefault || boot.Translations[0].Code != "cuvs" {
		t.Fatalf("译本列表异常: %+v", boot.Translations)
	}
	if boot.Daily.Text == "" || boot.Daily.Ref == "" || len(boot.Sources) < 7 {
		t.Fatalf("每日金句或数据来源缺失")
	}

	start := time.Now()
	var p database.Passage
	c.mustJSON("GET", "/api/v1/passage?book=43&chapter=3&versions=cuvs,cuvt,kjv,web", nil, &p)
	elapsed := time.Since(start)
	t.Logf("4 译本章节查询耗时: %v", elapsed)
	if elapsed > 2*time.Second {
		t.Fatalf("章节查询过慢: %v", elapsed)
	}
	if p.Book.Name != "约翰福音" || p.Chapter != 3 || p.ChapterCount != 21 || len(p.Versions) != 4 {
		t.Fatalf("章节基础信息异常: %+v", p.Book)
	}
	for _, v := range p.Versions {
		if !v.Available || len(v.Verses) != 36 {
			t.Fatalf("译本 %s 的约翰福音 3 章应有 36 节，实际 %d", v.Code, len(v.Verses))
		}
	}
	cuvs16 := p.Versions[0].Verses[15].Text
	if !strings.Contains(cuvs16, "神爱世人") || !strings.Contains(cuvs16, "不至灭亡") || !strings.Contains(cuvs16, "反得永生") {
		t.Fatalf("和合本约翰福音 3:16 文本不正确: %q", cuvs16)
	}
	if !strings.Contains(p.Versions[1].Verses[15].Text, "神愛世人") {
		t.Fatalf("繁体和合本 3:16 不正确: %q", p.Versions[1].Verses[15].Text)
	}
	if !strings.Contains(p.Versions[2].Verses[15].Text, "For God so loved the world") {
		t.Fatalf("KJV 3:16 不正确: %q", p.Versions[2].Verses[15].Text)
	}
	if p.Prev == nil || p.Prev.Chapter != 2 || p.Next == nil || p.Next.Chapter != 4 {
		t.Fatalf("上一章/下一章导航异常")
	}
	// 书卷边界：创世记 1 章上一章为空，启示录 22 章下一章为空
	var g1 database.Passage
	c.mustJSON("GET", "/api/v1/passage?book=1&chapter=1&versions=cuvs,tr", nil, &g1)
	if g1.Prev != nil || g1.Next == nil || g1.Next.Chapter != 2 {
		t.Fatalf("创世记边界导航异常")
	}
	if g1.Versions[1].Available {
		t.Fatalf("TR 不应包含旧约")
	}
	var rev database.Passage
	c.mustJSON("GET", "/api/v1/passage?book=66&chapter=22&versions=cuvs", nil, &rev)
	if rev.Next != nil || rev.Prev == nil || rev.Prev.Chapter != 21 {
		t.Fatalf("启示录边界导航异常")
	}
	// 错误处理
	if status, _, _ := c.do("GET", "/api/v1/passage?book=99&chapter=1&versions=cuvs", nil, nil); status != 400 {
		t.Fatalf("非法书卷应返回 400，实际 %d", status)
	}
	if status, _, _ := c.do("GET", "/api/v1/passage?book=1&chapter=1&versions=tr", nil, nil); status != 404 {
		t.Fatalf("旧约请求 TR 应返回 404，实际 %d", status)
	}
	if status, _, _ := c.do("GET", "/api/v1/books/999", nil, nil); status != 404 {
		t.Fatalf("不存在的书卷应返回 404，实际 %d", status)
	}
}

func TestSearch(t *testing.T) {
	c, _ := setupTestServer(t)
	type tc struct {
		name      string
		query     string
		wantMin   int
		wantExact int
		check     func(t *testing.T, r database.SearchResponse)
	}
	cases := []tc{
		{"短语神爱世人", "q=" + "%E7%A5%9E%E7%88%B1%E4%B8%96%E4%BA%BA" + "&version=cuvs", 1, 1, func(t *testing.T, r database.SearchResponse) {
			if len(r.Results) == 0 || r.Results[0].Ref != "约翰福音 3:16" || !strings.Contains(r.Results[0].Text, "神爱世人") {
				t.Fatalf("神爱世人 首条结果异常: %+v", r.Results)
			}
		}},
		{"单字爱 LIKE", "q=" + "%E7%88%B1" + "&version=cuvs", 800, 826, nil},
		{"两字词恩典", "q=" + "%E6%81%A9%E5%85%B8" + "&version=cuvs", 50, 55, nil},
		{"OR 语法", "q=" + "%E5%B9%B3%E5%AE%89+OR+%E7%9B%BC%E6%9C%9B" + "&version=cuvs", 400, 415, func(t *testing.T, r database.SearchResponse) {
			if len(r.Parsed.Groups) != 2 {
				t.Fatalf("OR 应解析为 2 组: %+v", r.Parsed)
			}
		}},
		{"排除语法", "q=" + "%E7%A5%9E+-%E8%80%B6%E7%A8%A3" + "&version=cuvs&limit=50", 1000, 0, func(t *testing.T, r database.SearchResponse) {
			for _, h := range r.Results {
				if strings.Contains(h.Text, "耶稣") {
					t.Fatalf("排除词未生效: %+v", h)
				}
			}
		}},
		{"英文短语 KJV", "q=" + "%22in+the+beginning%22" + "&version=kjv", 10, 0, func(t *testing.T, r database.SearchResponse) {
			foundGen := false
			for _, h := range r.Results {
				if h.BookCode == "Gen" && h.Chapter == 1 && h.Verse == 1 {
					foundGen = true
				}
			}
			if !foundGen {
				t.Fatalf("KJV 短语检索未包含创世记 1:1")
			}
		}},
		{"英文词 WEB", "q=faith&version=web", 50, 0, nil},
		{"多译本 all", "q=beginning&version=all&limit=40", 10, 0, func(t *testing.T, r database.SearchResponse) {
			vers := map[string]bool{}
			for _, h := range r.Results {
				vers[h.VersionCode] = true
			}
			if len(vers) < 2 {
				t.Fatalf("all 应跨译本返回结果，实际译本集合=%v", vers)
			}
		}},
		{"直接引用", "q=" + "%E7%BA%A63%3A16" + "&version=cuvs", 0, 0, func(t *testing.T, r database.SearchResponse) {
			if r.Reference == nil || r.Reference.BookID != 43 || r.Reference.Chapter != 3 || r.Reference.Verse != 16 {
				t.Fatalf("直接引用解析异常: %+v", r.Reference)
			}
		}},
	}
	for _, cc := range cases {
		t.Run(cc.name, func(t *testing.T) {
			start := time.Now()
			var r database.SearchResponse
			c.mustJSON("GET", "/api/v1/search?"+cc.query, nil, &r)
			elapsed := time.Since(start)
			t.Logf("%s: total=%d 返回=%d 耗时(HTTP)=%v 服务端=%0.2fms", cc.name, r.Total, len(r.Results), elapsed, r.TookMS)
			if r.Total < cc.wantMin {
				t.Fatalf("total=%d < %d", r.Total, cc.wantMin)
			}
			if cc.wantExact > 0 && r.Total != cc.wantExact {
				t.Fatalf("total=%d 期望 %d", r.Total, cc.wantExact)
			}
			if elapsed > 3*time.Second {
				t.Fatalf("搜索耗时过长: %v", elapsed)
			}
			if cc.check != nil {
				cc.check(t, r)
			}
		})
	}
	// 分页
	var r1, r2 database.SearchResponse
	c.mustJSON("GET", "/api/v1/search?q="+"%E7%A5%9E"+"&version=cuvs&limit=10&offset=0", nil, &r1)
	c.mustJSON("GET", "/api/v1/search?q="+"%E7%A5%9E"+"&version=cuvs&limit=10&offset=10", nil, &r2)
	if len(r1.Results) != 10 || len(r2.Results) != 10 || r1.Results[0].Ref == r2.Results[0].Ref {
		t.Fatalf("分页结果异常: page1[0]=%s page2[0]=%s", r1.Results[0].Ref, r2.Results[0].Ref)
	}
	// 非法参数
	if status, _, _ := c.do("GET", "/api/v1/search?q=", nil, nil); status != 400 {
		t.Fatalf("空查询应返回 400，实际 %d", status)
	}
	if status, _, _ := c.do("GET", "/api/v1/search?q=love&version=niv", nil, nil); status != 400 {
		t.Fatalf("未知译本应返回 400，实际 %d", status)
	}
	// 搜索历史
	var hist struct {
		Items []database.SearchHistoryItem `json:"items"`
	}
	c.mustJSON("GET", "/api/v1/search/history?limit=5", nil, &hist)
	if len(hist.Items) == 0 {
		t.Fatalf("搜索后应记录历史")
	}
	c.mustJSON("DELETE", "/api/v1/search/history", nil, nil)
	c.mustJSON("GET", "/api/v1/search/history", nil, &hist)
	if len(hist.Items) != 0 {
		t.Fatalf("搜索历史清除失败")
	}
}

func TestResolveAndCrossRefs(t *testing.T) {
	c, _ := setupTestServer(t)
	for q, want := range map[string]string{
		"约3:16":              "约翰福音 3:16",
		"约翰福音 3:16-18":       "约翰福音 3:16-18",
		"诗篇23":               "诗篇 23",
		"John 3:16":          "约翰福音 3:16",
		"1 corinthians 13:4": "哥林多前书 13:4",
		"诗 23:1":             "诗篇 23:1",
		"创1:1":               "创世记 1:1",
	} {
		var r database.ResolvedRef
		c.mustJSON("GET", "/api/v1/resolve?q="+url.QueryEscape(q), nil, &r)
		if r.Label != want {
			t.Fatalf("resolve(%q) = %q，期望 %q", q, r.Label, want)
		}
	}
	if status, _, _ := c.do("GET", "/api/v1/resolve?q=no+such+book+1:1", nil, nil); status != 404 {
		t.Fatalf("无法识别的引用应返回 404，实际 %d", status)
	}

	var x database.CrossRefs
	c.mustJSON("GET", "/api/v1/crossrefs?book=43&chapter=3&verse=16&limit=5", nil, &x)
	if x.Total != 23 || len(x.Items) != 5 {
		t.Fatalf("约翰福音 3:16 交叉引用数量异常: total=%d items=%d", x.Total, len(x.Items))
	}
	for i, it := range x.Items {
		if it.Text == "" || it.Label == "" {
			t.Fatalf("交叉引用缺少文本/标签: %+v", it)
		}
		if i > 0 && x.Items[i-1].Votes < it.Votes {
			t.Fatalf("交叉引用未按票数降序")
		}
	}
	// 展开全部
	c.mustJSON("GET", "/api/v1/crossrefs?book=1&chapter=1&verse=1&limit=60", nil, &x)
	if x.Total != 62 || len(x.Items) != 60 {
		t.Fatalf("创世记 1:1 交叉引用异常: total=%d len=%d", x.Total, len(x.Items))
	}
}

func TestEncyclopediaTopicsAndRandom(t *testing.T) {
	c, _ := setupTestServer(t)
	var list database.EncyclopediaList
	c.mustJSON("GET", "/api/v1/encyclopedia", nil, &list)
	if len(list.Entries) != 76 || len(list.Categories) != 4 {
		t.Fatalf("百科列表异常: entries=%d cats=%d", len(list.Entries), len(list.Categories))
	}
	var detail database.EncyclopediaDetail
	c.mustJSON("GET", "/api/v1/encyclopedia/abraham", nil, &detail)
	if detail.Name != "亚伯拉罕" || len(detail.Scriptures) != 5 || len(detail.Related) != 4 {
		t.Fatalf("百科详情异常: %+v", detail)
	}
	for _, s := range detail.Scriptures {
		if s.Text == "" || s.BookID == 0 {
			t.Fatalf("百科经节解析失败: %+v", s)
		}
	}
	if status, _, _ := c.do("GET", "/api/v1/encyclopedia/not-exist", nil, nil); status != 404 {
		t.Fatalf("未知词条应返回 404，实际 %d", status)
	}

	var topics struct {
		Topics []database.TopicSummary `json:"topics"`
	}
	c.mustJSON("GET", "/api/v1/topics", nil, &topics)
	if len(topics.Topics) != 15 {
		t.Fatalf("主题数=%d，期望 15", len(topics.Topics))
	}
	total := 0
	for _, tp := range topics.Topics {
		total += tp.Count
		if tp.Preview.Text == "" || tp.Count != 10 {
			t.Fatalf("主题预览异常: %+v", tp)
		}
	}
	if total != 150 {
		t.Fatalf("主题经文总数=%d，期望 150", total)
	}
	var peace database.TopicDetail
	c.mustJSON("GET", "/api/v1/topics/peace", nil, &peace)
	if peace.Name != "平安" || len(peace.Verses) != 10 || peace.Verses[0].Label != "约翰福音 14:27" {
		t.Fatalf("主题详情异常: %+v", peace)
	}

	for _, version := range []string{"cuvs", "kjv", "tr", "wlc"} {
		var rv database.RandomVerse
		c.mustJSON("GET", "/api/v1/random?version="+version, nil, &rv)
		if rv.Text == "" || rv.Label == "" || rv.BookID == 0 {
			t.Fatalf("随机经文(%s)异常: %+v", version, rv)
		}
	}
}

func TestReadingPlansLifecycle(t *testing.T) {
	c, _ := setupTestServer(t)
	var list struct {
		Plans []database.PlanSummary `json:"plans"`
	}
	c.mustJSON("GET", "/api/v1/plans", nil, &list)
	if len(list.Plans) != 7 {
		t.Fatalf("计划数=%d，期望 7", len(list.Plans))
	}
	days := 0
	for _, p := range list.Plans {
		days += p.Days
		if p.Started {
			t.Fatalf("初始计划不应为已开始: %+v", p)
		}
	}
	if days != 570 {
		t.Fatalf("计划总天数=%d，期望 570", days)
	}
	var detail database.PlanDetail
	c.mustJSON("GET", "/api/v1/plans/genesis-7", nil, &detail)
	if detail.Days != 7 || len(detail.Schedule) != 7 || detail.Schedule[2].Title != "洪水与彩虹之约" || len(detail.Schedule[2].Readings) != 2 {
		t.Fatalf("创世记七日计划内容异常: %+v", detail.Schedule[2])
	}
	// 未开始不能打卡
	if status, _, _ := c.do("POST", "/api/v1/plans/genesis-7/progress", map[string]any{"day": 1, "done": true}, nil); status != 400 {
		t.Fatalf("未开始打卡应返回 400，实际 %d", status)
	}
	// 开始
	c.mustJSON("POST", "/api/v1/plans/genesis-7/start", map[string]any{}, &detail)
	if !detail.Started || detail.TodayDay != 1 || detail.CompletedDays != 0 || detail.TodayDone || detail.Schedule[0].IsToday != true {
		t.Fatalf("开始计划后的状态异常: %+v", detail.PlanSummary)
	}
	// 打卡第 1 天
	c.mustJSON("POST", "/api/v1/plans/genesis-7/progress", map[string]any{"day": 1, "done": true}, &detail)
	if detail.CompletedDays != 1 || !detail.TodayDone || !detail.Schedule[0].Done || detail.Finished {
		t.Fatalf("打卡第 1 天异常: %+v", detail.PlanSummary)
	}
	// 取消第 1 天
	c.mustJSON("POST", "/api/v1/plans/genesis-7/progress", map[string]any{"day": 1, "done": false}, &detail)
	if detail.CompletedDays != 0 || detail.TodayDone {
		t.Fatalf("取消打卡异常: %+v", detail.PlanSummary)
	}
	// 打满全部 7 天
	for d := 1; d <= 7; d++ {
		c.mustJSON("POST", "/api/v1/plans/genesis-7/progress", map[string]any{"day": d, "done": true}, &detail)
	}
	if detail.CompletedDays != 7 || !detail.Finished || detail.Percent != 100 {
		t.Fatalf("完成计划后的状态异常: %+v", detail.PlanSummary)
	}
	// 重新开始
	c.mustJSON("POST", "/api/v1/plans/genesis-7/start", map[string]any{"restart": true}, &detail)
	if !detail.Started || detail.CompletedDays != 0 || detail.Finished || detail.Percent != 0 {
		t.Fatalf("重新开始计划异常: %+v", detail.PlanSummary)
	}
	// 退出计划
	c.mustJSON("DELETE", "/api/v1/plans/genesis-7", nil, nil)
	c.mustJSON("GET", "/api/v1/plans/genesis-7", nil, &detail)
	if detail.Started || detail.CompletedDays != 0 {
		t.Fatalf("退出计划后仍有残留: %+v", detail.PlanSummary)
	}
	// 非法天数
	if status, _, _ := c.do("POST", "/api/v1/plans/nope/start", map[string]any{}, nil); status != 404 {
		t.Fatalf("不存在的计划应返回 404，实际 %d", status)
	}
}

func TestAnnotationsReadingAndExport(t *testing.T) {
	c, _ := setupTestServer(t)
	// 阅读进度
	var sum database.UserSummary
	c.mustJSON("POST", "/api/v1/reading/progress", map[string]any{"book_id": 43, "chapter": 3, "translation": "cuvs"}, &sum)
	if sum.ChaptersRead != 1 || sum.LastRead == nil || sum.LastRead.Label != "约翰福音 3" || sum.Streak < 1 || !sum.TodayRead || sum.Percent <= 0 {
		t.Fatalf("阅读进度记录异常: %+v", sum)
	}
	// 书签 / 高亮 / 笔记
	c.mustJSON("POST", "/api/v1/bookmarks", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "translation": "cuvs", "active": true}, nil)
	c.mustJSON("POST", "/api/v1/highlights", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "translation": "cuvs", "color": "rose"}, nil)

	var noteResp struct {
		Note *database.NoteItem `json:"note"`
	}
	c.mustJSON("POST", "/api/v1/notes", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "translation": "cuvs", "content": "神爱世人，这是福音的核心。"}, &noteResp)
	if noteResp.Note == nil || noteResp.Note.ID == 0 {
		t.Fatalf("笔记保存失败")
	}
	var ann database.ChapterAnnotations
	c.mustJSON("GET", "/api/v1/annotations?book=43&chapter=3", nil, &ann)
	if len(ann.Bookmarks) != 1 || ann.Highlights["16"] != "rose" || ann.Notes["16"].Content == "" {
		t.Fatalf("章节标注读取异常: %+v", ann)
	}
	// 非法高亮色
	if status, _, _ := c.do("POST", "/api/v1/highlights", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "color": "rainbow"}, nil); status != 400 {
		t.Fatalf("非法颜色应返回 400，实际 %d", status)
	}
	// 书房
	var lib database.Library
	c.mustJSON("GET", "/api/v1/library", nil, &lib)
	if len(lib.Bookmarks) != 1 || len(lib.Highlights) != 1 || len(lib.Notes) != 1 {
		t.Fatalf("书房数量异常: b=%d h=%d n=%d", len(lib.Bookmarks), len(lib.Highlights), len(lib.Notes))
	}
	if lib.Notes[0].Label != "约翰福音 3:16" || !strings.Contains(lib.Notes[0].Text, "神爱世人") || lib.Notes[0].Content == "" {
		t.Fatalf("书房笔记内容异常: %+v", lib.Notes[0])
	}
	if lib.Highlights[0].Color != "rose" || !strings.Contains(lib.Highlights[0].Text, "神爱世人") {
		t.Fatalf("书房高亮内容异常: %+v", lib.Highlights[0])
	}
	// 导出 Markdown
	status, hdr, md := c.do("GET", "/api/v1/export/markdown", nil, nil)
	if status != 200 || !strings.HasPrefix(hdr.Get("Content-Type"), "text/markdown") || !strings.Contains(hdr.Get("Content-Disposition"), "attachment") {
		t.Fatalf("导出响应头异常: status=%d ct=%q cd=%q", status, hdr.Get("Content-Type"), hdr.Get("Content-Disposition"))
	}
	mdStr := string(md)
	for _, want := range []string{"# 圣言 · 我的读经笔记", "## 一、笔记", "约翰福音 3:16", "神爱世人，这是福音的核心。", "## 二、高亮经文", "## 三、书签"} {
		if !strings.Contains(mdStr, want) {
			t.Fatalf("导出的 Markdown 缺少 %q:\n%s", want, mdStr)
		}
	}
	// 摘要
	var u database.UserSummary
	c.mustJSON("GET", "/api/v1/user/summary", nil, &u)
	if u.Bookmarks != 1 || u.Highlights != 1 || u.Notes != 1 || u.ChaptersRead != 1 {
		t.Fatalf("用户摘要异常: %+v", u)
	}
	// 取消书签/高亮、删除笔记（空内容）
	c.mustJSON("POST", "/api/v1/bookmarks", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "active": false}, nil)
	c.mustJSON("POST", "/api/v1/highlights", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "color": ""}, nil)
	c.mustJSON("POST", "/api/v1/notes", map[string]any{"book_id": 43, "chapter": 3, "verse": 16, "content": "   "}, &noteResp)
	c.mustJSON("GET", "/api/v1/library", nil, &lib)
	if len(lib.Bookmarks) != 0 || len(lib.Highlights) != 0 || len(lib.Notes) != 0 || noteResp.Note != nil {
		t.Fatalf("清除标注失败: b=%d h=%d n=%d", len(lib.Bookmarks), len(lib.Highlights), len(lib.Notes))
	}
}

func TestSystemInfoAndBackup(t *testing.T) {
	c, _ := setupTestServer(t)
	var info database.SystemInfo
	c.mustJSON("GET", "/api/v1/system/info", nil, &info)
	if info.Integrity != "ok" || info.DBSize < 50<<20 || info.Stats.Books != 66 || info.DBPath == "" || info.GoVersion == "" {
		t.Fatalf("系统信息异常: %+v", info)
	}
	if info.DBJournalMode != "delete" {
		t.Fatalf("日志模式=%q，期望 delete（不产生长期 WAL 文件）", info.DBJournalMode)
	}
	var res database.BackupResult
	start := time.Now()
	c.mustJSON("POST", "/api/v1/system/backup", map[string]any{}, &res)
	t.Logf("备份耗时: %v，文件 %.1f MB", time.Since(start), float64(res.Size)/1024/1024)
	if res.Size < 50<<20 {
		t.Fatalf("备份文件过小: %d", res.Size)
	}
	if _, err := os.Stat(res.Path); err != nil {
		t.Fatalf("备份文件不存在: %v", err)
	}
	if !strings.Contains(filepath.Base(res.Path), "bible-backup-") {
		t.Fatalf("备份文件名异常: %s", res.Path)
	}
	// 备份应可作为独立 SQLite 打开且通过完整性检查
	backupDB, err := database.Open(res.Path)
	if err != nil {
		t.Fatalf("打开备份失败: %v", err)
	}
	_ = backupDB.Close()
	c.mustJSON("GET", "/api/v1/system/info", nil, &info)
	if len(info.Backups) == 0 || info.Backups[0].Name != filepath.Base(res.Path) {
		t.Fatalf("最近备份列表异常: %+v", info.Backups)
	}
	var ok map[string]any
	c.mustJSON("POST", "/api/v1/system/optimize", map[string]any{}, &ok)
	if ok["ok"] != true {
		t.Fatalf("optimize 返回异常: %+v", ok)
	}
}
