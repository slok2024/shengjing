package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var orSplitRe = regexp.MustCompile(`(?i)\s+OR\s+`)

// ParseQuery 解析搜索表达式：空格=AND，双引号=短语，-词=排除，OR=任一。
func ParseQuery(raw string) (ParsedQuery, error) {
	pq := ParsedQuery{Raw: strings.TrimSpace(raw)}
	s := strings.TrimSpace(raw)
	if s == "" {
		return pq, fmt.Errorf("%w: 请输入搜索关键词", ErrBadRequest)
	}
	// 统一中文引号与全角符号
	s = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "‟", `"`, "　", " ").Replace(s)
	for _, groupStr := range orSplitRe.Split(s, -1) {
		g := SearchGroup{Must: []string{}, Not: []string{}}
		seenMust, seenNot := map[string]bool{}, map[string]bool{}
		var buf strings.Builder
		inQuote := false
		flush := func() {
			tok := strings.TrimSpace(buf.String())
			buf.Reset()
			if tok == "" {
				return
			}
			neg := false
			if strings.HasPrefix(tok, "-") && utf8.RuneCountInString(tok) > 1 {
				neg = true
				tok = strings.TrimSpace(strings.TrimPrefix(tok, "-"))
				if tok == "" {
					return
				}
			}
			key := strings.ToLower(tok)
			if neg {
				if !seenNot[key] {
					seenNot[key] = true
					g.Not = append(g.Not, tok)
				}
			} else if !seenMust[key] {
				seenMust[key] = true
				g.Must = append(g.Must, tok)
			}
		}
		for _, r := range groupStr {
			switch {
			case r == '"':
				if inQuote {
					inQuote = false
					flush()
				} else {
					// 引号前的未加引号片段先结束
					if strings.TrimSpace(buf.String()) != "" {
						flush()
					}
					inQuote = true
				}
			case unicode.IsSpace(r) && !inQuote:
				flush()
			default:
				buf.WriteRune(r)
			}
		}
		flush()
		if len(g.Must) > 0 {
			pq.Groups = append(pq.Groups, g)
		}
	}
	if len(pq.Groups) == 0 {
		return pq, fmt.Errorf("%w: 搜索表达式为空", ErrBadRequest)
	}
	return pq, nil
}

func ftsQuote(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

func scopeFilterSQL(bookID int, testament string) (string, []any) {
	if bookID > 0 {
		return " AND v.book_id = ?", []any{bookID}
	}
	switch strings.ToLower(testament) {
	case "ot":
		return " AND v.book_id <= 39", nil
	case "nt":
		return " AND v.book_id >= 40", nil
	default:
		return "", nil
	}
}

type groupSQL struct {
	join      string
	where     string
	args      []any
	scoreExpr string
	usedFTS   bool
}

func buildGroupSQL(tid int, g SearchGroup, bookID int, testament string, allowFTS bool) groupSQL {
	gs := groupSQL{scoreExpr: "1.0"}
	var longMust []string
	if allowFTS {
		for _, t := range g.Must {
			if utf8.RuneCountInString(t) >= 3 {
				longMust = append(longMust, t)
			}
		}
	}
	var sb strings.Builder
	args := []any{tid}
	sb.WriteString("v.translation_id = ?")
	if clause, sargs := scopeFilterSQL(bookID, testament); clause != "" {
		sb.WriteString(clause)
		args = append(args, sargs...)
	}
	if len(longMust) > 0 {
		gs.join = " JOIN verses_fts ON verses_fts.rowid = v.id"
		parts := make([]string, 0, len(longMust))
		for _, t := range longMust {
			parts = append(parts, ftsQuote(t))
		}
		sb.WriteString(" AND verses_fts MATCH ?")
		args = append(args, strings.Join(parts, " "))
		gs.scoreExpr = "bm25(verses_fts)"
		gs.usedFTS = true
	}
	for _, t := range g.Must {
		if gs.usedFTS && utf8.RuneCountInString(t) >= 3 {
			continue // 已交给 FTS5 MATCH 处理
		}
		sb.WriteString(" AND v.text LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(t)+"%")
	}
	for _, t := range g.Not {
		sb.WriteString(" AND v.text NOT LIKE ? ESCAPE '\\'")
		args = append(args, "%"+likeEscape(t)+"%")
	}
	gs.where = sb.String()
	gs.args = args
	return gs
}

type idScore struct {
	score float64
	hits  int
}

func (d *DB) searchOneTranslation(ctx context.Context, pq ParsedQuery, tid int, searchable bool, bookID int, testament string) (map[int64]idScore, error) {
	merged := map[int64]idScore{}
	for _, g := range pq.Groups {
		run := func(allowFTS bool) error {
			gs := buildGroupSQL(tid, g, bookID, testament, allowFTS)
			q := "SELECT v.id, " + gs.scoreExpr + " AS score FROM verses v" + gs.join + " WHERE " + gs.where
			rows, err := d.sql.QueryContext(ctx, q, gs.args...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id int64
				var score float64
				if err := rows.Scan(&id, &score); err != nil {
					return err
				}
				cur, ok := merged[id]
				if !ok {
					merged[id] = idScore{score: score, hits: 1}
				} else {
					if score < cur.score {
						cur.score = score
					}
					cur.hits++
					merged[id] = cur
				}
			}
			return rows.Err()
		}
		if err := run(searchable); err != nil {
			// FTS 查询语法等异常时退回纯 LIKE，保证搜索可用
			if gs := buildGroupSQL(tid, g, bookID, testament, searchable); gs.usedFTS {
				if err2 := run(false); err2 != nil {
					return nil, err2
				}
			} else {
				return nil, err
			}
		}
	}
	return merged, nil
}

type searchCandidate struct {
	id     int64
	tid    int
	score  float64
	bookID int
	ch     int
	v      int
	text   string
}

// Search 在全文中检索；version 可为单个译本代码或 "all"（5 个中英译本）。
func (d *DB) Search(ctx context.Context, rawQuery, version, testament string, bookID, limit, offset int, sortMode string) (SearchResponse, error) {
	start := time.Now()
	pq, err := ParseQuery(rawQuery)
	if err != nil {
		return SearchResponse{}, err
	}
	if version == "" {
		version = "cuvs"
	}
	version = strings.ToLower(strings.TrimSpace(version))
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	if offset > 5000 {
		offset = 5000
	}
	testament = strings.ToLower(strings.TrimSpace(testament))
	if testament != "ot" && testament != "nt" {
		testament = "all"
	}
	if bookID < 0 || bookID > 66 {
		bookID = 0
	}
	sortMode = strings.ToLower(strings.TrimSpace(sortMode))
	if sortMode != "canonical" {
		sortMode = "relevance"
	}

	var tids []int
	if version == "all" {
		for _, t := range d.Translations() {
			if t.Searchable {
				tids = append(tids, t.ID)
			}
		}
	} else {
		t, ok := d.translationByCode(version)
		if !ok {
			return SearchResponse{}, fmt.Errorf("%w: 未知译本 %q", ErrBadRequest, version)
		}
		tids = []int{t.ID}
	}

	var cands []searchCandidate
	for _, tid := range tids {
		t, _ := d.translationByID(tid)
		merged, err := d.searchOneTranslation(ctx, pq, tid, t.Searchable, bookID, testament)
		if err != nil {
			return SearchResponse{}, err
		}
		if len(merged) == 0 {
			continue
		}
		ids := make([]int64, 0, len(merged))
		for id := range merged {
			ids = append(ids, id)
		}
		// 批量取回经文内容，避免逐条查询
		const chunk = 400
		for i := 0; i < len(ids); i += chunk {
			j := i + chunk
			if j > len(ids) {
				j = len(ids)
			}
			part := ids[i:j]
			ph := strings.TrimRight(strings.Repeat("?,", len(part)), ",")
			args := make([]any, len(part))
			for k, id := range part {
				args[k] = id
			}
			rows, err := d.sql.QueryContext(ctx, "SELECT id, book_id, chapter, verse, text FROM verses WHERE id IN ("+ph+")", args...)
			if err != nil {
				return SearchResponse{}, err
			}
			for rows.Next() {
				var c searchCandidate
				c.tid = tid
				if err := rows.Scan(&c.id, &c.bookID, &c.ch, &c.v, &c.text); err != nil {
					rows.Close()
					return SearchResponse{}, err
				}
				c.score = merged[c.id].score
				cands = append(cands, c)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return SearchResponse{}, err
			}
			rows.Close()
		}
	}

	// 排序：相关度（BM25 升序，同分按正典次序），或纯正典次序
	sort.SliceStable(cands, func(i, j int) bool {
		a, b := cands[i], cands[j]
		if sortMode == "relevance" && a.score != b.score {
			return a.score < b.score
		}
		if a.tid != b.tid {
			return a.tid < b.tid
		}
		if a.bookID != b.bookID {
			return a.bookID < b.bookID
		}
		if a.ch != b.ch {
			return a.ch < b.ch
		}
		return a.v < b.v
	})

	total := len(cands)
	resp := SearchResponse{
		Query: strings.TrimSpace(rawQuery), Version: version, Total: total, Limit: limit, Offset: offset,
		Parsed: pq, Results: []SearchHit{},
	}
	if len(version) > 0 && version != "all" {
		if ref, err := d.ResolveReference(rawQuery); err == nil {
			resp.Reference = &ref
		}
	}

	if offset < total {
		end := offset + limit
		if end > total {
			end = total
		}
		for _, c := range cands[offset:end] {
			book, ok := d.bookByID(c.bookID)
			if !ok {
				continue
			}
			t, _ := d.translationByID(c.tid)
			resp.Results = append(resp.Results, SearchHit{
				BookID: book.ID, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
				Chapter: c.ch, Verse: c.v,
				Ref:         formatRefLabel(book, c.ch, c.v, c.ch, c.v, false),
				ShortRef:    formatRefLabel(book, c.ch, c.v, c.ch, c.v, true),
				Text:        c.text,
				VersionCode: t.Code, VersionShort: t.Short, Score: c.score,
			})
		}
	} else if total > 0 && offset >= total {
		resp.Offset = offset
	}
	resp.TookMS = float64(time.Since(start).Microseconds()) / 1000.0
	// 记录搜索历史（失败不影响搜索）
	if len([]rune(resp.Query)) <= 100 {
		_, _ = d.sql.ExecContext(ctx, `INSERT INTO search_history(query, scope, results, took_ms, created_at) VALUES (?,?,?,?,?)`,
			resp.Query, version, total, resp.TookMS, time.Now().Format(time.RFC3339))
		_, _ = d.sql.ExecContext(ctx, `DELETE FROM search_history WHERE id NOT IN (SELECT id FROM search_history ORDER BY id DESC LIMIT 100)`)
	}
	return resp, nil
}

func (d *DB) translationByID(id int) (Translation, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, t := range d.translations {
		if t.ID == id {
			return t, true
		}
	}
	return Translation{}, false
}

// SearchHistory 返回最近搜索记录。
func (d *DB) SearchHistory(ctx context.Context, limit int) ([]SearchHistoryItem, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT query, scope, results, took_ms, created_at FROM search_history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchHistoryItem{}
	for rows.Next() {
		var h SearchHistoryItem
		if err := rows.Scan(&h.Query, &h.Scope, &h.Results, &h.TookMS, &h.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ClearSearchHistory 清空搜索历史。
func (d *DB) ClearSearchHistory(ctx context.Context) error {
	_, err := d.sql.ExecContext(ctx, `DELETE FROM search_history`)
	return err
}

// 确保 sql 包在本文件被使用（sql.ErrNoRows 在后续扩展中可能用到）
var _ = sql.ErrNoRows
var _ = errors.Is
