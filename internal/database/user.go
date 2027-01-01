package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

var highlightColors = map[string]bool{"gold": true, "rose": true, "sage": true, "sky": true, "violet": true}

// RecordReading 记录一次章节阅读：更新章节进度与每日活跃。
func (d *DB) RecordReading(ctx context.Context, req ReadingProgressRequest) (UserSummary, error) {
	book, ok := d.bookByID(req.BookID)
	if !ok || req.Chapter < 1 || req.Chapter > book.Chapters {
		return UserSummary{}, fmt.Errorf("%w: 无效的书卷或章节", ErrBadRequest)
	}
	code := strings.ToLower(strings.TrimSpace(req.Translation))
	if _, ok := d.translationByCode(code); !ok {
		code = "cuvs"
	}
	now := time.Now()
	ts := now.Format(time.RFC3339)
	today := todayDate(now)
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return UserSummary{}, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `
		INSERT INTO reading_progress(book_id, chapter, translation_code, first_read_at, last_read_at, read_count)
		VALUES (?,?,?,?,?,1)
		ON CONFLICT(book_id, chapter) DO UPDATE SET
			translation_code=excluded.translation_code,
			last_read_at=excluded.last_read_at,
			read_count=reading_progress.read_count + 1`, req.BookID, req.Chapter, code, ts, ts)
	if err != nil {
		return UserSummary{}, err
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO reading_activity(day, chapters, last_at) VALUES (?,1,?)
		ON CONFLICT(day) DO UPDATE SET chapters=reading_activity.chapters + 1, last_at=excluded.last_at`, today, ts)
	if err != nil {
		return UserSummary{}, err
	}
	if err := tx.Commit(); err != nil {
		return UserSummary{}, err
	}
	return d.UserSummary(ctx, now)
}

func roundPct(f float64) float64 {
	if f >= 0 {
		return float64(int(f*10+0.5)) / 10
	}
	return 0
}

func (d *DB) computeStreak(ctx context.Context, today string) (int, int, bool, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT day FROM reading_activity ORDER BY day DESC`)
	if err != nil {
		return 0, 0, false, err
	}
	defer rows.Close()
	days := map[string]bool{}
	for rows.Next() {
		var day string
		if err := rows.Scan(&day); err != nil {
			return 0, 0, false, err
		}
		days[day] = true
	}
	if err := rows.Err(); err != nil {
		return 0, 0, false, err
	}
	t, ok := parseYMD(today)
	if !ok {
		return 0, len(days), false, nil
	}
	todayRead := days[today]
	cur := t
	streak := 0
	if !todayRead {
		cur = t.AddDate(0, 0, -1)
	}
	for days[cur.Format("2006-01-02")] {
		streak++
		cur = cur.AddDate(0, 0, -1)
	}
	return streak, len(days), todayRead, nil
}

// UserSummary 汇总阅读进度、连续天数与收藏数量。
func (d *DB) UserSummary(ctx context.Context, now time.Time) (UserSummary, error) {
	var u UserSummary
	today := todayDate(now)
	u.ChaptersTotal = 1189
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM reading_progress`).Scan(&u.ChaptersRead); err != nil {
		return u, err
	}
	u.Percent = roundPct(float64(u.ChaptersRead) / float64(u.ChaptersTotal) * 100)
	var err error
	u.Streak, u.DaysActive, u.TodayRead, err = d.computeStreak(ctx, today)
	if err != nil {
		return u, err
	}
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM reading_progress WHERE substr(last_read_at,1,10)=?`, today).Scan(&u.TodayChapters)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM bookmarks`).Scan(&u.Bookmarks)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM highlights`).Scan(&u.Highlights)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM notes`).Scan(&u.Notes)
	_ = d.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM user_plans up JOIN reading_plans rp ON rp.id = up.plan_id
		WHERE (SELECT COUNT(*) FROM plan_progress pp WHERE pp.plan_id = up.plan_id) < rp.days`).Scan(&u.ActivePlans)

	var lr LastRead
	err = d.sql.QueryRowContext(ctx, `
		SELECT book_id, chapter, translation_code, last_read_at FROM reading_progress
		ORDER BY last_read_at DESC LIMIT 1`).Scan(&lr.BookID, &lr.Chapter, &lr.Translation, &lr.UpdatedAt)
	if err == nil {
		if b, ok := d.bookByID(lr.BookID); ok {
			lr.BookName, lr.BookShort = b.Name, b.Short
			lr.Label = fmt.Sprintf("%s %d", b.Name, lr.Chapter)
		}
		u.LastRead = &lr
	} else if !errors.Is(err, sql.ErrNoRows) {
		return u, err
	}
	return u, nil
}

// ---------- 章节标注 ----------

// ChapterAnnotations 返回一章内的书签、高亮与笔记。
func (d *DB) ChapterAnnotations(ctx context.Context, bookID, chapter int) (ChapterAnnotations, error) {
	book, ok := d.bookByID(bookID)
	if !ok || chapter < 1 || chapter > book.Chapters {
		return ChapterAnnotations{}, ErrBadRequest
	}
	out := ChapterAnnotations{Bookmarks: []int{}, Highlights: map[string]string{}, Notes: map[string]NoteItem{}}
	rows, err := d.sql.QueryContext(ctx, `SELECT verse FROM bookmarks WHERE book_id=? AND chapter=? ORDER BY verse`, bookID, chapter)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err == nil {
			out.Bookmarks = append(out.Bookmarks, v)
		}
	}
	rows.Close()
	rows, err = d.sql.QueryContext(ctx, `SELECT verse, color FROM highlights WHERE book_id=? AND chapter=? ORDER BY verse`, bookID, chapter)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v int
		var color string
		if err := rows.Scan(&v, &color); err == nil {
			out.Highlights[fmt.Sprintf("%d", v)] = color
		}
	}
	rows.Close()
	rows, err = d.sql.QueryContext(ctx, `SELECT id, verse, content, updated_at FROM notes WHERE book_id=? AND chapter=? ORDER BY verse`, bookID, chapter)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var it NoteItem
		var v int
		if err := rows.Scan(&it.ID, &v, &it.Content, &it.UpdatedAt); err == nil {
			out.Notes[fmt.Sprintf("%d", v)] = it
		}
	}
	return out, rows.Err()
}

func (d *DB) validateAnnotation(req AnnotationRequest) (int, error) {
	book, ok := d.bookByID(req.BookID)
	if !ok || req.Chapter < 1 || req.Chapter > book.Chapters || req.Verse < 1 || req.Verse > 200 {
		return 0, fmt.Errorf("%w: 无效的经节引用", ErrBadRequest)
	}
	code := strings.ToLower(strings.TrimSpace(req.Translation))
	if code == "" {
		code = "cuvs"
	}
	t, ok := d.translationByCode(code)
	if !ok {
		return 0, fmt.Errorf("%w: 未知译本", ErrBadRequest)
	}
	return t.ID, nil
}

// SetBookmark 添加或移除书签，返回当前状态。
func (d *DB) SetBookmark(ctx context.Context, req AnnotationRequest) (bool, error) {
	if _, err := d.validateAnnotation(req); err != nil {
		return false, err
	}
	code := strings.ToLower(strings.TrimSpace(req.Translation))
	if code == "" {
		code = "cuvs"
	}
	if req.Active {
		_, err := d.sql.ExecContext(ctx, `
			INSERT INTO bookmarks(book_id, chapter, verse, translation_code, created_at) VALUES (?,?,?,?,?)
			ON CONFLICT(book_id, chapter, verse) DO UPDATE SET translation_code=excluded.translation_code`,
			req.BookID, req.Chapter, req.Verse, code, time.Now().Format(time.RFC3339))
		return err == nil, err
	}
	_, err := d.sql.ExecContext(ctx, `DELETE FROM bookmarks WHERE book_id=? AND chapter=? AND verse=?`, req.BookID, req.Chapter, req.Verse)
	return false, err
}

// SetHighlight 设置或清除高亮颜色。
func (d *DB) SetHighlight(ctx context.Context, req AnnotationRequest) (string, error) {
	if _, err := d.validateAnnotation(req); err != nil {
		return "", err
	}
	color := strings.ToLower(strings.TrimSpace(req.Color))
	if color == "" {
		_, err := d.sql.ExecContext(ctx, `DELETE FROM highlights WHERE book_id=? AND chapter=? AND verse=?`, req.BookID, req.Chapter, req.Verse)
		return "", err
	}
	if !highlightColors[color] {
		return "", fmt.Errorf("%w: 无效的高亮颜色", ErrBadRequest)
	}
	code := strings.ToLower(strings.TrimSpace(req.Translation))
	if code == "" {
		code = "cuvs"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO highlights(book_id, chapter, verse, color, translation_code, updated_at) VALUES (?,?,?,?,?,?)
		ON CONFLICT(book_id, chapter, verse) DO UPDATE SET
			color=excluded.color, translation_code=excluded.translation_code, updated_at=excluded.updated_at`,
		req.BookID, req.Chapter, req.Verse, color, code, time.Now().Format(time.RFC3339))
	return color, err
}

// SetNote 新增、更新或删除（空内容）一条笔记。
func (d *DB) SetNote(ctx context.Context, req AnnotationRequest) (*NoteItem, error) {
	if _, err := d.validateAnnotation(req); err != nil {
		return nil, err
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		_, err := d.sql.ExecContext(ctx, `DELETE FROM notes WHERE book_id=? AND chapter=? AND verse=?`, req.BookID, req.Chapter, req.Verse)
		return nil, err
	}
	if utf8.RuneCountInString(content) > 5000 {
		return nil, fmt.Errorf("%w: 笔记过长（最多 5000 字）", ErrBadRequest)
	}
	code := strings.ToLower(strings.TrimSpace(req.Translation))
	if code == "" {
		code = "cuvs"
	}
	now := time.Now().Format(time.RFC3339)
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO notes(book_id, chapter, verse, translation_code, content, created_at, updated_at) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(book_id, chapter, verse) DO UPDATE SET
			content=excluded.content, translation_code=excluded.translation_code, updated_at=excluded.updated_at`,
		req.BookID, req.Chapter, req.Verse, code, content, now, now)
	if err != nil {
		return nil, err
	}
	var it NoteItem
	err = d.sql.QueryRowContext(ctx, `SELECT id, content, updated_at FROM notes WHERE book_id=? AND chapter=? AND verse=?`,
		req.BookID, req.Chapter, req.Verse).Scan(&it.ID, &it.Content, &it.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &it, nil
}

// ---------- 收藏/高亮/笔记列表 ----------

func (d *DB) makeLibraryItem(ctx context.Context, bookID, chapter, verse int, code, createdAt, updatedAt string) LibraryItem {
	b, _ := d.bookByID(bookID)
	tid, ok := d.translationID(code)
	if !ok {
		tid = 1
	}
	it := LibraryItem{
		BookID: bookID, BookCode: b.Code, BookName: b.Name, BookShort: b.Short,
		Chapter: chapter, Verse: verse, Translation: code,
		Ref:        fmt.Sprintf("%s.%d.%d", b.Code, chapter, verse),
		Label:      formatRefLabel(b, chapter, verse, chapter, verse, false),
		ShortLabel: formatRefLabel(b, chapter, verse, chapter, verse, true),
		Text:       d.verseText(ctx, tid, bookID, chapter, verse),
		CreatedAt:  createdAt, UpdatedAt: updatedAt,
	}
	return it
}

// Library 返回全部书签、高亮与笔记。
func (d *DB) Library(ctx context.Context) (Library, error) {
	out := Library{Bookmarks: []LibraryItem{}, Highlights: []LibraryItem{}, Notes: []LibraryItem{}}

	rows, err := d.sql.QueryContext(ctx, `
		SELECT book_id, chapter, verse, translation_code, created_at FROM bookmarks
		ORDER BY created_at DESC, book_id, chapter, verse`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var b, c, v int
		var code, created string
		if err := rows.Scan(&b, &c, &v, &code, &created); err == nil {
			out.Bookmarks = append(out.Bookmarks, d.makeLibraryItem(ctx, b, c, v, code, created, ""))
		}
	}
	rows.Close()

	rows, err = d.sql.QueryContext(ctx, `
		SELECT book_id, chapter, verse, translation_code, color, updated_at FROM highlights
		ORDER BY updated_at DESC, book_id, chapter, verse`)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var b, c, v int
		var code, color, updated string
		if err := rows.Scan(&b, &c, &v, &code, &color, &updated); err == nil {
			it := d.makeLibraryItem(ctx, b, c, v, code, "", updated)
			it.Color = color
			out.Highlights = append(out.Highlights, it)
		}
	}
	rows.Close()

	rows, err = d.sql.QueryContext(ctx, `
		SELECT id, book_id, chapter, verse, translation_code, content, created_at, updated_at FROM notes
		ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var it LibraryItem
		var id int64
		var code, content, created, updated string
		if err := rows.Scan(&id, &it.BookID, &it.Chapter, &it.Verse, &code, &content, &created, &updated); err == nil {
			it = d.makeLibraryItem(ctx, it.BookID, it.Chapter, it.Verse, code, created, updated)
			it.ID, it.Content = id, content
			out.Notes = append(out.Notes, it)
		}
	}
	return out, rows.Err()
}

// ExportMarkdown 把用户的笔记、书签与高亮导出为 Markdown 文本。
func (d *DB) ExportMarkdown(ctx context.Context) (string, error) {
	lib, err := d.Library(ctx)
	if err != nil {
		return "", err
	}
	now := time.Now()
	var sb strings.Builder
	sb.WriteString("# 圣言 · 我的读经笔记\n\n")
	sb.WriteString(fmt.Sprintf("> 导出时间：%s\n\n", now.Format("2006年1月2日 15:04")))
	sb.WriteString(fmt.Sprintf("共 %d 条笔记 · %d 个书签 · %d 处高亮\n\n", len(lib.Notes), len(lib.Bookmarks), len(lib.Highlights)))

	sb.WriteString("## 一、笔记\n\n")
	if len(lib.Notes) == 0 {
		sb.WriteString("_暂无笔记_\n\n")
	}
	for _, n := range lib.Notes {
		sb.WriteString(fmt.Sprintf("### %s\n\n", n.Label))
		if n.Text != "" {
			sb.WriteString(fmt.Sprintf("> %s\n\n", n.Text))
		}
		sb.WriteString(n.Content + "\n\n")
		sb.WriteString(fmt.Sprintf("<sub>更新于 %s</sub>\n\n---\n\n", formatExportTime(n.UpdatedAt)))
	}

	sb.WriteString("## 二、高亮经文\n\n")
	if len(lib.Highlights) == 0 {
		sb.WriteString("_暂无高亮_\n\n")
	}
	for _, h := range lib.Highlights {
		sb.WriteString(fmt.Sprintf("- **%s**（%s）  \n  %s\n", h.Label, colorNameZH(h.Color), h.Text))
	}
	sb.WriteString("\n")

	sb.WriteString("## 三、书签\n\n")
	if len(lib.Bookmarks) == 0 {
		sb.WriteString("_暂无书签_\n\n")
	}
	for _, b := range lib.Bookmarks {
		sb.WriteString(fmt.Sprintf("- **%s**  \n  %s\n", b.Label, b.Text))
	}
	sb.WriteString("\n---\n\n")
	sb.WriteString("_由「圣言 · 中文圣经研读」导出。经文主要采用和合本（神版）。_\n")
	return sb.String(), nil
}

func colorNameZH(c string) string {
	switch c {
	case "gold":
		return "金黄"
	case "rose":
		return "玫瑰"
	case "sage":
		return "鼠尾草绿"
	case "sky":
		return "天蓝"
	case "violet":
		return "紫罗兰"
	default:
		return "高亮"
	}
}

func formatExportTime(ts string) string {
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		return t.Local().Format("2006-01-02 15:04")
	}
	return ts
}
