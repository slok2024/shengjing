package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"shengyan/internal/database"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbState := "ok"
	if err := s.db.SQL().PingContext(r.Context()); err != nil {
		dbState = "error"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "database": dbState, "app": "shengyan", "version": s.db.App().Version,
		"time": time.Now().Format(time.RFC3339), "uptime_seconds": int64(time.Since(s.startedAt).Seconds()),
	})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.Bootstrap(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleDaily(w http.ResponseWriter, r *http.Request) {
	dv, err := s.db.DailyVerse(r.Context(), time.Now())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dv)
}

func (s *Server) handleDailyByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 1 {
		writeError(w, http.StatusBadRequest, "无效的金句编号")
		return
	}
	dv, err := s.db.DailyVerseByID(r.Context(), id)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	dv.Date = time.Now().Format("2006-01-02")
	writeJSON(w, http.StatusOK, dv)
}

func (s *Server) handleRandom(w http.ResponseWriter, r *http.Request) {
	rv, err := s.db.RandomVerse(r.Context(), r.URL.Query().Get("version"))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rv)
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, http.StatusBadRequest, "请输入书卷与章节，例如：约 3:16")
		return
	}
	ref, err := s.db.ResolveReference(q)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ref)
}

func (s *Server) handleBook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "无效的书卷编号")
		return
	}
	data, err := s.db.GetBookDetail(r.Context(), id)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handlePassage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	book, err1 := strconv.Atoi(q.Get("book"))
	chapter, err2 := strconv.Atoi(q.Get("chapter"))
	if err1 != nil || err2 != nil || book < 1 || book > 66 || chapter < 1 {
		writeError(w, http.StatusBadRequest, "无效的书卷或章号")
		return
	}
	versions := []string{}
	if v := strings.TrimSpace(q.Get("versions")); v != "" {
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				versions = append(versions, p)
			}
		}
	} else if v := strings.TrimSpace(q.Get("version")); v != "" {
		versions = append(versions, v)
	}
	p, err := s.db.GetPassage(r.Context(), book, chapter, versions)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleCrossRefs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	book, _ := strconv.Atoi(q.Get("book"))
	chapter, _ := strconv.Atoi(q.Get("chapter"))
	verse, _ := strconv.Atoi(q.Get("verse"))
	if book < 1 || book > 66 || chapter < 1 || verse < 1 {
		writeError(w, http.StatusBadRequest, "无效的经节引用")
		return
	}
	data, err := s.db.GetCrossRefs(r.Context(), book, chapter, verse, q.Get("version"), queryInt(r, "limit", 12))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		writeError(w, http.StatusBadRequest, "请输入搜索关键词")
		return
	}
	version := q.Get("version")
	if version == "" {
		version = q.Get("trans")
	}
	resp, err := s.db.Search(r.Context(), query, version, q.Get("testament"), queryInt(r, "book", 0),
		queryInt(r, "limit", 20), queryInt(r, "offset", 0), q.Get("sort"))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSearchHistory(w http.ResponseWriter, r *http.Request) {
	items, err := s.db.SearchHistory(r.Context(), queryInt(r, "limit", 10))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleClearSearchHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.db.ClearSearchHistory(r.Context()); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 百科与主题 ----------

func (s *Server) handleEncyclopediaList(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.ListEncyclopedia(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleEncyclopediaDetail(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.GetEncyclopediaDetail(r.Context(), r.PathValue("slug"))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleTopics(w http.ResponseWriter, r *http.Request) {
	topics, err := s.db.ListTopics(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"topics": topics})
}

func (s *Server) handleTopicDetail(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.GetTopicDetail(r.Context(), r.PathValue("slug"))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

// ---------- 读经计划 ----------

func (s *Server) handlePlans(w http.ResponseWriter, r *http.Request) {
	plans, err := s.db.ListPlans(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plans": plans})
}

func (s *Server) handlePlan(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.GetPlan(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handlePlanStart(w http.ResponseWriter, r *http.Request) {
	req := database.PlanStartRequest{}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "请求数据格式不正确")
			return
		}
	}
	data, err := s.db.StartPlan(r.Context(), r.PathValue("id"), req.Restart)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handlePlanProgress(w http.ResponseWriter, r *http.Request) {
	var req database.PlanProgressRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求数据格式不正确")
		return
	}
	data, err := s.db.SetPlanProgress(r.Context(), r.PathValue("id"), req)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handlePlanAbandon(w http.ResponseWriter, r *http.Request) {
	if err := s.db.AbandonPlan(r.Context(), r.PathValue("id")); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---------- 用户数据 ----------

func (s *Server) handleReadingProgress(w http.ResponseWriter, r *http.Request) {
	var req database.ReadingProgressRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求数据格式不正确")
		return
	}
	summary, err := s.db.RecordReading(r.Context(), req)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleUserSummary(w http.ResponseWriter, r *http.Request) {
	summary, err := s.db.UserSummary(r.Context(), time.Now())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleAnnotations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	book, _ := strconv.Atoi(q.Get("book"))
	chapter, _ := strconv.Atoi(q.Get("chapter"))
	if book < 1 || book > 66 || chapter < 1 {
		writeError(w, http.StatusBadRequest, "无效的书卷或章号")
		return
	}
	data, err := s.db.ChapterAnnotations(r.Context(), book, chapter)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) decodeAnnotation(w http.ResponseWriter, r *http.Request) (database.AnnotationRequest, bool) {
	var req database.AnnotationRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "请求数据格式不正确")
		return req, false
	}
	return req, true
}

func (s *Server) handleBookmark(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decodeAnnotation(w, r)
	if !ok {
		return
	}
	active, err := s.db.SetBookmark(r.Context(), req)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"active": active})
}

func (s *Server) handleHighlight(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decodeAnnotation(w, r)
	if !ok {
		return
	}
	color, err := s.db.SetHighlight(r.Context(), req)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"color": color})
}

func (s *Server) handleNote(w http.ResponseWriter, r *http.Request) {
	req, ok := s.decodeAnnotation(w, r)
	if !ok {
		return
	}
	note, err := s.db.SetNote(r.Context(), req)
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"note": note})
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	data, err := s.db.Library(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, data)
}

func (s *Server) handleExportMarkdown(w http.ResponseWriter, r *http.Request) {
	md, err := s.db.ExportMarkdown(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	stamp := time.Now().Format("20060102")
	ascii := fmt.Sprintf("shengyan-notes-%s.md", stamp)
	utf8Name := url.PathEscape(fmt.Sprintf("圣言读经笔记-%s.md", stamp))
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	if r.URL.Query().Get("inline") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"; filename*=UTF-8''%s`, ascii, utf8Name))
		_, _ = w.Write([]byte(md))
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, utf8Name))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(md))
}

// ---------- 系统 ----------

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	info, err := s.db.SystemInfo(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	res, err := s.db.Backup(r.Context())
	if err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleOptimize(w http.ResponseWriter, r *http.Request) {
	if err := s.db.Optimize(r.Context()); err != nil {
		s.writeDBError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
