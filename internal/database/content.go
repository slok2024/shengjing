package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ---------- 通用格式化 ----------

func formatRefLabel(b Book, chapter, verse, endChapter, endVerse int, short bool) string {
	name := b.Name
	if short {
		name = b.Short
	}
	if verse <= 0 {
		return fmt.Sprintf("%s %d", name, chapter)
	}
	if endChapter == 0 {
		endChapter = chapter
	}
	if endVerse == 0 || (endChapter == chapter && endVerse < verse) {
		endVerse = verse
	}
	if endChapter == chapter {
		if endVerse <= verse {
			return fmt.Sprintf("%s %d:%d", name, chapter, verse)
		}
		return fmt.Sprintf("%s %d:%d-%d", name, chapter, verse, endVerse)
	}
	return fmt.Sprintf("%s %d:%d-%d:%d", name, chapter, verse, endChapter, endVerse)
}

func (d *DB) translationID(code string) (int, bool) {
	if code == "" {
		code = "cuvs"
	}
	t, ok := d.translationByCode(code)
	return t.ID, ok
}

// verseText 取一节经文，找不到时回退到和合本简体。
func (d *DB) verseText(ctx context.Context, tid, book, chapter, verse int) string {
	var text string
	err := d.sql.QueryRowContext(ctx,
		`SELECT text FROM verses WHERE translation_id=? AND book_id=? AND chapter=? AND verse=?`,
		tid, book, chapter, verse).Scan(&text)
	if err == nil {
		return text
	}
	if tid != 1 {
		if err = d.sql.QueryRowContext(ctx,
			`SELECT text FROM verses WHERE translation_id=1 AND book_id=? AND chapter=? AND verse=?`,
			book, chapter, verse).Scan(&text); err == nil {
			return text
		}
	}
	// 最后回退到任意译本（处理和合本合并节导致该节号缺失的情况）
	if err = d.sql.QueryRowContext(ctx,
		`SELECT text FROM verses WHERE book_id=? AND chapter=? AND verse=? LIMIT 1`,
		book, chapter, verse).Scan(&text); err == nil {
		return text
	}
	return ""
}

// verseTextRange 取从 verse 开始、到同一章 endVerse 为止存在的最初一节文本。
func (d *DB) verseTextRange(ctx context.Context, tid, book, chapter, verse, endVerse int) string {
	if endVerse < verse {
		endVerse = verse
	}
	var text string
	err := d.sql.QueryRowContext(ctx, `
		SELECT text FROM verses
		WHERE translation_id=? AND book_id=? AND chapter=? AND verse>=? AND verse<=?
		ORDER BY verse LIMIT 1`, tid, book, chapter, verse, endVerse).Scan(&text)
	if err != nil && tid != 1 {
		err = d.sql.QueryRowContext(ctx, `
			SELECT text FROM verses
			WHERE translation_id=1 AND book_id=? AND chapter=? AND verse>=? AND verse<=?
			ORDER BY verse LIMIT 1`, book, chapter, verse, endVerse).Scan(&text)
	}
	if err != nil {
		return ""
	}
	return text
}

// verseTextJoined 取一段连续经节并拼接（用于每日金句的范围经文）。
func (d *DB) verseTextJoined(ctx context.Context, tid, book, chapter, startVerse, endVerse int) string {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT text FROM verses WHERE translation_id=? AND book_id=? AND chapter=? AND verse>=? AND verse<=?
		ORDER BY verse`, tid, book, chapter, startVerse, endVerse)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err == nil {
			sb.WriteString(t)
		}
	}
	return sb.String()
}

func bookLabel(b Book) string {
	return fmt.Sprintf("%s %s", b.Name, b.En)
}

// ---------- Bootstrap / 每日金句 ----------

// DailyVerse 返回当天的金句（按一年中的第几天轮换）。
func (d *DB) DailyVerse(ctx context.Context, now time.Time) (DailyVerse, error) {
	var total int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM daily_verses`).Scan(&total); err != nil {
		return DailyVerse{}, err
	}
	if total == 0 {
		return DailyVerse{}, ErrNotFound
	}
	idx := (now.YearDay() - 1) % total
	var dv DailyVerse
	var id int
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, ref, book_id, chapter, verse_start, verse_end, note
		FROM daily_verses ORDER BY id LIMIT 1 OFFSET ?`, idx).
		Scan(&id, &dv.Ref, &dv.BookID, &dv.Chapter, &dv.Verse, &dv.EndVerse, &dv.Note)
	if err != nil {
		return DailyVerse{}, err
	}
	book, ok := d.bookByID(dv.BookID)
	if !ok {
		return DailyVerse{}, ErrNotFound
	}
	dv.BookCode, dv.BookName, dv.BookShort = book.Code, book.Name, book.Short
	dv.Date = now.Format("2006-01-02")
	dv.DateLabel = fmt.Sprintf("%d年%d月%d日 · %s", now.Year(), int(now.Month()), now.Day(), weekdayZH(now.Weekday()))
	dv.Text = d.verseTextJoined(ctx, 1, dv.BookID, dv.Chapter, dv.Verse, dv.EndVerse)
	dv.Ref = formatRefLabel(book, dv.Chapter, dv.Verse, dv.Chapter, dv.EndVerse, false)
	return dv, nil
}

func weekdayZH(w time.Weekday) string {
	return [...]string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}[int(w)]
}

// DailyVerseByID 按编号返回金句，用于“换一句”等场景。
func (d *DB) DailyVerseByID(ctx context.Context, id int) (DailyVerse, error) {
	var dv DailyVerse
	var bid int
	err := d.sql.QueryRowContext(ctx, `
		SELECT ref, book_id, chapter, verse_start, verse_end, note FROM daily_verses WHERE id=?`, id).
		Scan(&dv.Ref, &bid, &dv.Chapter, &dv.Verse, &dv.EndVerse, &dv.Note)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return DailyVerse{}, ErrNotFound
		}
		return DailyVerse{}, err
	}
	book, _ := d.bookByID(bid)
	dv.BookID, dv.BookCode, dv.BookName, dv.BookShort = bid, book.Code, book.Name, book.Short
	dv.Text = d.verseTextJoined(ctx, 1, bid, dv.Chapter, dv.Verse, dv.EndVerse)
	dv.Ref = formatRefLabel(book, dv.Chapter, dv.Verse, dv.Chapter, dv.EndVerse, false)
	return dv, nil
}

// Bootstrap 返回启动所需的全部聚合数据。
func (d *DB) Bootstrap(ctx context.Context) (Bootstrap, error) {
	dv, err := d.DailyVerse(ctx, time.Now())
	if err != nil {
		return Bootstrap{}, err
	}
	user, err := d.UserSummary(ctx, time.Now())
	if err != nil {
		return Bootstrap{}, err
	}
	return Bootstrap{
		App: d.App(), Stats: d.Stats(), Translations: d.Translations(), Books: d.Books(),
		Sources: d.Sources(), Daily: dv, User: user,
	}, nil
}

// ---------- 书卷与章节 ----------

// GetBookDetail 返回书卷简介与每章节数。
func (d *DB) GetBookDetail(ctx context.Context, id int) (BookDetail, error) {
	b, ok := d.bookByID(id)
	if !ok {
		return BookDetail{}, ErrNotFound
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT chapter, COUNT(*) FROM verses WHERE translation_id=1 AND book_id=? GROUP BY chapter ORDER BY chapter`, id)
	if err != nil {
		return BookDetail{}, err
	}
	defer rows.Close()
	counts := make([]ChapterCount, 0, b.Chapters)
	for rows.Next() {
		var cc ChapterCount
		if err := rows.Scan(&cc.Chapter, &cc.Verses); err != nil {
			return BookDetail{}, err
		}
		counts = append(counts, cc)
	}
	return BookDetail{Book: b, ChapterCounts: counts}, rows.Err()
}

func (d *DB) chapterRef(bookID, chapter int) *ChapterRef {
	b, ok := d.bookByID(bookID)
	if !ok || chapter < 1 || chapter > b.Chapters {
		return nil
	}
	return &ChapterRef{BookID: bookID, Chapter: chapter, Label: fmt.Sprintf("%s %d", b.Name, chapter)}
}

func (d *DB) prevChapter(bookID, chapter int) *ChapterRef {
	if chapter > 1 {
		return d.chapterRef(bookID, chapter-1)
	}
	if bookID > 1 {
		if pb, ok := d.bookByID(bookID - 1); ok {
			return d.chapterRef(bookID-1, pb.Chapters)
		}
	}
	return nil
}

func (d *DB) nextChapter(bookID, chapter int) *ChapterRef {
	b, ok := d.bookByID(bookID)
	if !ok {
		return nil
	}
	if chapter < b.Chapters {
		return d.chapterRef(bookID, chapter+1)
	}
	if bookID < len(d.Books()) {
		return d.chapterRef(bookID+1, 1)
	}
	return nil
}

// GetPassage 返回一章的多译本经文。versions 最多 4 个；第一个为对照基准。
func (d *DB) GetPassage(ctx context.Context, bookID, chapter int, versions []string) (Passage, error) {
	book, ok := d.bookByID(bookID)
	if !ok {
		return Passage{}, ErrNotFound
	}
	if chapter < 1 || chapter > book.Chapters {
		return Passage{}, fmt.Errorf("%w: 章号超出范围", ErrNotFound)
	}
	if len(versions) == 0 {
		versions = []string{"cuvs"}
	}
	seen := map[string]bool{}
	cleaned := make([]string, 0, 4)
	for _, v := range versions {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" || seen[v] {
			continue
		}
		if _, ok := d.translationByCode(v); !ok {
			continue
		}
		seen[v] = true
		cleaned = append(cleaned, v)
		if len(cleaned) == 4 {
			break
		}
	}
	if len(cleaned) == 0 {
		return Passage{}, fmt.Errorf("%w: 未知译本", ErrBadRequest)
	}

	// 查询涉及的译本经文（利用 (translation_id, book_id, chapter, verse) 唯一索引）
	tids := make([]any, 0, len(cleaned)+2)
	for _, code := range cleaned {
		tid, _ := d.translationID(code)
		tids = append(tids, tid)
	}
	ph := strings.TrimRight(strings.Repeat("?,", len(tids)), ",")
	args := append(tids, bookID, chapter)
	rows, err := d.sql.QueryContext(ctx, fmt.Sprintf(`
		SELECT translation_id, verse, text FROM verses
		WHERE translation_id IN (%s) AND book_id=? AND chapter=? ORDER BY translation_id, verse`, ph), args...)
	if err != nil {
		return Passage{}, err
	}
	defer rows.Close()
	byTID := map[int][]PassageVerse{}
	for rows.Next() {
		var tid, verse int
		var text string
		if err := rows.Scan(&tid, &verse, &text); err != nil {
			return Passage{}, err
		}
		byTID[tid] = append(byTID[tid], PassageVerse{Verse: verse, Text: text})
	}
	if err := rows.Err(); err != nil {
		return Passage{}, err
	}

	out := Passage{
		Book: d.lightBook(book), Chapter: chapter, ChapterCount: book.Chapters,
		Prev: d.prevChapter(bookID, chapter), Next: d.nextChapter(bookID, chapter),
		Versions: make([]PassageVersion, 0, len(cleaned)),
	}
	available := 0
	for _, code := range cleaned {
		t, _ := d.translationByCode(code)
		verseList := byTID[t.ID]
		if verseList == nil {
			verseList = []PassageVerse{}
		}
		dir := "ltr"
		if t.Lang == "he" {
			dir = "rtl"
		}
		if len(verseList) > 0 {
			available++
		}
		out.Versions = append(out.Versions, PassageVersion{
			Code: t.Code, Name: t.Name, Short: t.Short, Lang: t.Lang, Dir: dir,
			Available: len(verseList) > 0, Verses: verseList,
		})
	}
	if available == 0 {
		return Passage{}, fmt.Errorf("%w: 所选译本不包含这一卷", ErrNotFound)
	}
	return out, nil
}

// ---------- 交叉引用 ----------

// GetCrossRefs 返回某节经文的交叉引用（按票数降序）。
func (d *DB) GetCrossRefs(ctx context.Context, bookID, chapter, verse int, version string, limit int) (CrossRefs, error) {
	book, ok := d.bookByID(bookID)
	if !ok || chapter < 1 || chapter > book.Chapters || verse < 1 {
		return CrossRefs{}, ErrNotFound
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 60 {
		limit = 60
	}
	tid, ok := d.translationID(version)
	if !ok {
		tid = 1
	}
	out := CrossRefs{BookID: bookID, Chapter: chapter, Verse: verse,
		Ref: formatRefLabel(book, chapter, verse, chapter, verse, false), Items: []CrossRefItem{}}
	if err := d.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM cross_refs WHERE from_book=? AND from_chapter=? AND from_verse=?`,
		bookID, chapter, verse).Scan(&out.Total); err != nil {
		return CrossRefs{}, err
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT to_book, to_chapter, to_verse, to_end_book, to_end_chapter, to_end_verse, votes
		FROM cross_refs WHERE from_book=? AND from_chapter=? AND from_verse=?
		ORDER BY votes DESC, to_book, to_chapter, to_verse LIMIT ?`, bookID, chapter, verse, limit)
	if err != nil {
		return CrossRefs{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var it CrossRefItem
		var endBook, endCh, endV int
		if err := rows.Scan(&it.BookID, &it.Chapter, &it.Verse, &endBook, &endCh, &endV, &it.Votes); err != nil {
			return CrossRefs{}, err
		}
		tb, ok := d.bookByID(it.BookID)
		if !ok {
			continue
		}
		it.BookCode, it.BookName, it.BookShort = tb.Code, tb.Name, tb.Short
		if endBook != it.BookID {
			// 跨书卷范围极罕见，仅展示起始经节
			endCh, endV = it.Chapter, it.Verse
		}
		it.EndChapter, it.EndVerse = endCh, endV
		it.Ref = fmt.Sprintf("%s.%d.%d", tb.Code, it.Chapter, it.Verse)
		it.Label = formatRefLabel(tb, it.Chapter, it.Verse, endCh, endV, false)
		endForText := endV
		if endCh != it.Chapter {
			endForText = 999
		}
		it.Text = d.verseTextRange(ctx, tid, it.BookID, it.Chapter, it.Verse, endForText)
		out.Items = append(out.Items, it)
	}
	return out, rows.Err()
}

// ---------- 百科 ----------

var encyclopediaCategoryOrder = []string{"人物", "地点", "主题", "节期与礼仪"}

func decodeStringSlice(s string) []string {
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func (d *DB) scanEncyclopedia(scan func(dest ...any) error) (EncyclopediaEntry, error) {
	var e EncyclopediaEntry
	var tags, refs string
	if err := scan(&e.ID, &e.Slug, &e.Name, &e.NameEn, &e.Category, &tags, &refs, &e.Summary); err != nil {
		return e, err
	}
	e.Tags = decodeStringSlice(tags)
	e.Refs = decodeStringSlice(refs)
	return e, nil
}

// ListEncyclopedia 返回全部百科词条与分类统计。
func (d *DB) ListEncyclopedia(ctx context.Context) (EncyclopediaList, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, slug, name, name_en, category, tags, refs, summary
		FROM encyclopedia
		ORDER BY CASE category WHEN '人物' THEN 1 WHEN '地点' THEN 2 WHEN '主题' THEN 3 WHEN '节期与礼仪' THEN 4 ELSE 9 END, sort_order`)
	if err != nil {
		return EncyclopediaList{}, err
	}
	defer rows.Close()
	out := EncyclopediaList{Categories: make([]EncyclopediaCategory, 0, 4), Entries: make([]EncyclopediaEntry, 0, 80)}
	counts := map[string]int{}
	for rows.Next() {
		e, err := d.scanEncyclopedia(rows.Scan)
		if err != nil {
			return EncyclopediaList{}, err
		}
		out.Entries = append(out.Entries, e)
		counts[e.Category]++
	}
	if err := rows.Err(); err != nil {
		return EncyclopediaList{}, err
	}
	for _, c := range encyclopediaCategoryOrder {
		if counts[c] > 0 {
			out.Categories = append(out.Categories, EncyclopediaCategory{Name: c, Count: counts[c]})
		}
	}
	return out, nil
}

// GetEncyclopediaDetail 返回词条、相关经文与相关词条。
func (d *DB) GetEncyclopediaDetail(ctx context.Context, slug string) (EncyclopediaDetail, error) {
	row := d.sql.QueryRowContext(ctx, `
		SELECT id, slug, name, name_en, category, tags, refs, summary FROM encyclopedia WHERE slug=?`, slug)
	entry, err := d.scanEncyclopedia(row.Scan)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return EncyclopediaDetail{}, ErrNotFound
		}
		return EncyclopediaDetail{}, err
	}
	detail := EncyclopediaDetail{EncyclopediaEntry: entry, Scriptures: make([]ScriptureRef, 0, len(entry.Refs)), Related: []EncyclopediaLink{}}
	for _, r := range entry.Refs {
		sr, err := d.scriptureRefFromString(ctx, r, 1)
		if err == nil {
			detail.Scriptures = append(detail.Scriptures, sr)
		}
	}

	// 相关词条：同类中标签重合最多者优先
	rows, err := d.sql.QueryContext(ctx, `
		SELECT slug, name, name_en, category, tags FROM encyclopedia WHERE slug<>?`, slug)
	if err != nil {
		return EncyclopediaDetail{}, err
	}
	defer rows.Close()
	tagSet := map[string]bool{}
	for _, t := range entry.Tags {
		tagSet[t] = true
	}
	type cand struct {
		link  EncyclopediaLink
		score int
	}
	var cands []cand
	for rows.Next() {
		var link EncyclopediaLink
		var tags string
		if err := rows.Scan(&link.Slug, &link.Name, &link.NameEn, &link.Category, &tags); err != nil {
			return EncyclopediaDetail{}, err
		}
		score := 0
		if link.Category == entry.Category {
			score += 1
		}
		for _, t := range decodeStringSlice(tags) {
			if tagSet[t] {
				score += 3
			}
		}
		cands = append(cands, cand{link, score})
	}
	if err := rows.Err(); err != nil {
		return EncyclopediaDetail{}, err
	}
	// 稳定排序：分数降序（按原顺序作为次序）
	for i := 1; i < len(cands); i++ {
		for j := i; j > 0 && cands[j].score > cands[j-1].score; j-- {
			cands[j], cands[j-1] = cands[j-1], cands[j]
		}
	}
	for _, c := range cands {
		detail.Related = append(detail.Related, c.link)
		if len(detail.Related) == 4 {
			break
		}
	}
	return detail, nil
}

// ---------- 主题经文 ----------

// ListTopics 返回所有主题及预览经节。
func (d *DB) ListTopics(ctx context.Context) ([]TopicSummary, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT id, slug, name, name_en, description, tone FROM topics ORDER BY sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type topicRow struct {
		id                         int
		slug, name, en, desc, tone string
	}
	var list []topicRow
	for rows.Next() {
		var t topicRow
		if err := rows.Scan(&t.id, &t.slug, &t.name, &t.en, &t.desc, &t.tone); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]TopicSummary, 0, len(list))
	for _, t := range list {
		ts := TopicSummary{Slug: t.slug, Name: t.name, NameEn: t.en, Description: t.desc, Tone: t.tone}
		_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM topic_verses WHERE topic_id=?`, t.id).Scan(&ts.Count)
		var b, c, v int
		var ref string
		if err := d.sql.QueryRowContext(ctx, `
			SELECT book_id, chapter, verse, ref FROM topic_verses WHERE topic_id=? ORDER BY position LIMIT 1`, t.id).
			Scan(&b, &c, &v, &ref); err == nil {
			if sr, err := d.scriptureRefFromParts(ctx, b, c, v, v, "cuvs"); err == nil {
				sr.Ref = ref
				ts.Preview = sr
			}
		}
		out = append(out, ts)
	}
	return out, nil
}

// GetTopicDetail 返回主题下的所有经文。
func (d *DB) GetTopicDetail(ctx context.Context, slug string) (TopicDetail, error) {
	var id int
	var td TopicDetail
	err := d.sql.QueryRowContext(ctx, `SELECT id, slug, name, name_en, description, tone FROM topics WHERE slug=?`, slug).
		Scan(&id, &td.Slug, &td.Name, &td.NameEn, &td.Description, &td.Tone)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return TopicDetail{}, ErrNotFound
		}
		return TopicDetail{}, err
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT book_id, chapter, verse, ref FROM topic_verses WHERE topic_id=? ORDER BY position`, id)
	if err != nil {
		return TopicDetail{}, err
	}
	defer rows.Close()
	td.Verses = []ScriptureRef{}
	for rows.Next() {
		var b, c, v int
		var ref string
		if err := rows.Scan(&b, &c, &v, &ref); err != nil {
			return TopicDetail{}, err
		}
		sr, err := d.scriptureRefFromParts(ctx, b, c, v, v, "cuvs")
		if err != nil {
			continue
		}
		sr.Ref = ref
		td.Verses = append(td.Verses, sr)
	}
	if err := rows.Err(); err != nil {
		return TopicDetail{}, err
	}
	td.Count = len(td.Verses)
	return td, nil
}

// ---------- 经文引用解析（百科/主题） ----------

func (d *DB) scriptureRefFromParts(ctx context.Context, b, c, v, endV int, version string) (ScriptureRef, error) {
	book, ok := d.bookByID(b)
	if !ok {
		return ScriptureRef{}, ErrNotFound
	}
	tid, ok := d.translationID(version)
	if !ok {
		tid = 1
	}
	if endV < v {
		endV = v
	}
	sr := ScriptureRef{
		BookID: b, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
		Chapter: c, Verse: v, EndVerse: endV,
		Ref:   fmt.Sprintf("%s.%d.%d", book.Code, c, v),
		Label: formatRefLabel(book, c, v, c, endV, false),
		Text:  d.verseTextRange(ctx, tid, b, c, v, endV),
	}
	return sr, nil
}

// scriptureRefFromString 解析形如 "Gen.12.1-3" 或 "1Cor.13.4-8" 的引用。
func (d *DB) scriptureRefFromString(ctx context.Context, raw string, tid int) (ScriptureRef, error) {
	bcode, c, v, endV, err := splitSimpleRef(raw)
	if err != nil {
		return ScriptureRef{}, err
	}
	// 通过代码查找书卷
	var book Book
	found := false
	d.mu.RLock()
	for _, b := range d.books {
		if b.Code == bcode {
			book, found = b, true
			break
		}
	}
	d.mu.RUnlock()
	if !found {
		return ScriptureRef{}, ErrNotFound
	}
	if tid == 0 {
		tid = 1
	}
	sr := ScriptureRef{
		BookID: book.ID, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
		Chapter: c, Verse: v, EndVerse: endV,
		Ref:   raw,
		Label: formatRefLabel(book, c, v, c, endV, false),
		Text:  d.verseTextRange(ctx, tid, book.ID, c, v, endV),
	}
	return sr, nil
}

// ---------- 阅读计划 ----------

func todayDate(now time.Time) string { return now.Format("2006-01-02") }

func parseYMD(s string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", s)
	return t, err == nil
}

// daysBetween 返回 from 到 to 相差的日历天数（to - from）。
func daysBetween(from, to string) int {
	f, ok1 := parseYMD(from)
	t, ok2 := parseYMD(to)
	if !ok1 || !ok2 {
		return 0
	}
	return int(t.Sub(f).Hours() / 24)
}

type planUserState struct {
	started       bool
	startDate     string
	completedDays int
	todayDay      int
	finished      bool
	todayDone     bool
	todayTitle    string
}

func (d *DB) loadPlanState(ctx context.Context, planID string, totalDays int, now time.Time) (planUserState, error) {
	var st planUserState
	var startDate string
	err := d.sql.QueryRowContext(ctx, `SELECT start_date FROM user_plans WHERE plan_id=?`, planID).Scan(&startDate)
	if errors.Is(err, sql.ErrNoRows) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	st.started, st.startDate = true, startDate
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM plan_progress WHERE plan_id=?`, planID).Scan(&st.completedDays); err != nil {
		return st, err
	}
	elapsed := daysBetween(startDate, todayDate(now))
	if elapsed < 0 {
		elapsed = 0
	}
	day := elapsed + 1
	if day < 1 {
		day = 1
	}
	if day > totalDays {
		day = totalDays
	}
	st.todayDay = day
	st.finished = st.completedDays >= totalDays
	var doneCount int
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM plan_progress WHERE plan_id=? AND day=?`, planID, day).Scan(&doneCount)
	st.todayDone = doneCount > 0
	_ = d.sql.QueryRowContext(ctx, `SELECT title FROM plan_days WHERE plan_id=? AND day=?`, planID, day).Scan(&st.todayTitle)
	return st, nil
}

func buildPlanSummary(p PlanSummary, st planUserState) PlanSummary {
	p.Started = st.started
	p.StartDate = st.startDate
	p.CompletedDays = st.completedDays
	p.TodayDay = st.todayDay
	p.Finished = st.finished
	p.TodayDone = st.todayDone
	p.TodayTitle = st.todayTitle
	if p.Days > 0 {
		p.Percent = float64(st.completedDays) / float64(p.Days) * 100
		if p.Percent > 100 {
			p.Percent = 100
		}
	}
	p.Percent = round1(p.Percent)
	return p
}

func round1(f float64) float64 {
	if f >= 0 {
		return float64(int(f*10+0.5)) / 10
	}
	return float64(int(f*10-0.5)) / 10
}

// ListPlans 返回全部读经计划及用户进度。
func (d *DB) ListPlans(ctx context.Context) ([]PlanSummary, error) {
	now := time.Now()
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, title, subtitle, description, days, tag, tone FROM reading_plans ORDER BY sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var base []PlanSummary
	for rows.Next() {
		var p PlanSummary
		if err := rows.Scan(&p.ID, &p.Title, &p.Subtitle, &p.Description, &p.Days, &p.Tag, &p.Tone); err != nil {
			return nil, err
		}
		base = append(base, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]PlanSummary, 0, len(base))
	for _, p := range base {
		st, err := d.loadPlanState(ctx, p.ID, p.Days, now)
		if err != nil {
			return nil, err
		}
		out = append(out, buildPlanSummary(p, st))
	}
	return out, nil
}

// GetPlan 返回计划详情（含逐日安排）。
func (d *DB) GetPlan(ctx context.Context, id string) (PlanDetail, error) {
	var p PlanDetail
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, title, subtitle, description, days, tag, tone FROM reading_plans WHERE id=?`, id).
		Scan(&p.ID, &p.Title, &p.Subtitle, &p.Description, &p.Days, &p.Tag, &p.Tone)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PlanDetail{}, ErrNotFound
		}
		return PlanDetail{}, err
	}
	now := time.Now()
	st, err := d.loadPlanState(ctx, id, p.Days, now)
	if err != nil {
		return PlanDetail{}, err
	}
	p.PlanSummary = buildPlanSummary(p.PlanSummary, st)

	// 已完成天数集合
	done := map[int]bool{}
	drows, err := d.sql.QueryContext(ctx, `SELECT day FROM plan_progress WHERE plan_id=?`, id)
	if err != nil {
		return PlanDetail{}, err
	}
	for drows.Next() {
		var day int
		if err := drows.Scan(&day); err == nil {
			done[day] = true
		}
	}
	drows.Close()

	rows, err := d.sql.QueryContext(ctx, `SELECT day, title, readings FROM plan_days WHERE plan_id=? ORDER BY day`, id)
	if err != nil {
		return PlanDetail{}, err
	}
	defer rows.Close()
	p.Schedule = make([]PlanDay, 0, p.Days)
	for rows.Next() {
		var pd PlanDay
		var raw string
		if err := rows.Scan(&pd.Day, &pd.Title, &raw); err != nil {
			return PlanDetail{}, err
		}
		pd.Done = done[pd.Day]
		pd.IsToday = st.started && pd.Day == st.todayDay
		var rr [][]int
		if err := json.Unmarshal([]byte(raw), &rr); err != nil {
			return PlanDetail{}, fmt.Errorf("计划 %s 第 %d 天数据损坏：%w", id, pd.Day, err)
		}
		pd.Readings = make([]PlanReading, 0, len(rr))
		for _, r := range rr {
			if len(r) != 3 {
				continue
			}
			b, ok := d.bookByID(r[0])
			if !ok {
				continue
			}
			pd.Readings = append(pd.Readings, PlanReading{
				BookID: b.ID, BookName: b.Name, BookShort: b.Short,
				StartChapter: r[1], EndChapter: r[2], Label: fmtRangeLabel(b, r[1], r[2]),
			})
		}
		p.Schedule = append(p.Schedule, pd)
	}
	return p, rows.Err()
}

func fmtRangeLabel(b Book, a, c int) string {
	if a == c {
		return fmt.Sprintf("%s %d", b.Name, a)
	}
	return fmt.Sprintf("%s %d–%d", b.Name, a, c)
}

// StartPlan 开始（或重新开始）一个读经计划。
func (d *DB) StartPlan(ctx context.Context, id string, restart bool) (PlanDetail, error) {
	var exists int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM reading_plans WHERE id=?`, id).Scan(&exists); err != nil {
		return PlanDetail{}, err
	}
	if exists == 0 {
		return PlanDetail{}, ErrNotFound
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return PlanDetail{}, err
	}
	defer tx.Rollback()
	now := time.Now()
	today := todayDate(now)
	if restart {
		if _, err := tx.ExecContext(ctx, `DELETE FROM plan_progress WHERE plan_id=?`, id); err != nil {
			return PlanDetail{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `
		INSERT INTO user_plans(plan_id, start_date, created_at) VALUES (?,?,?)
		ON CONFLICT(plan_id) DO UPDATE SET start_date=excluded.start_date`, id, today, now.Format(time.RFC3339))
	if err != nil {
		return PlanDetail{}, err
	}
	if err := tx.Commit(); err != nil {
		return PlanDetail{}, err
	}
	return d.GetPlan(ctx, id)
}

// SetPlanProgress 标记/取消某一天为已完成。
func (d *DB) SetPlanProgress(ctx context.Context, id string, req PlanProgressRequest) (PlanDetail, error) {
	var totalDays int
	err := d.sql.QueryRowContext(ctx, `SELECT days FROM reading_plans WHERE id=?`, id).Scan(&totalDays)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return PlanDetail{}, ErrNotFound
		}
		return PlanDetail{}, err
	}
	if req.Day < 1 || req.Day > totalDays {
		return PlanDetail{}, fmt.Errorf("%w: 天数超出范围", ErrBadRequest)
	}
	var started int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_plans WHERE plan_id=?`, id).Scan(&started); err != nil {
		return PlanDetail{}, err
	}
	if started == 0 {
		return PlanDetail{}, fmt.Errorf("%w: 请先开始该计划", ErrBadRequest)
	}
	if req.Done {
		_, err = d.sql.ExecContext(ctx, `
			INSERT INTO plan_progress(plan_id, day, completed_at) VALUES (?,?,?)
			ON CONFLICT(plan_id, day) DO NOTHING`, id, req.Day, time.Now().Format(time.RFC3339))
	} else {
		_, err = d.sql.ExecContext(ctx, `DELETE FROM plan_progress WHERE plan_id=? AND day=?`, id, req.Day)
	}
	if err != nil {
		return PlanDetail{}, err
	}
	return d.GetPlan(ctx, id)
}

// AbandonPlan 退出计划并清除该计划的进度。
func (d *DB) AbandonPlan(ctx context.Context, id string) error {
	var exists int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM reading_plans WHERE id=?`, id).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return ErrNotFound
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM plan_progress WHERE plan_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_plans WHERE plan_id=?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// ---------- 随机经文 ----------

// RandomVerse 随机返回一节经文。
func (d *DB) RandomVerse(ctx context.Context, version string) (RandomVerse, error) {
	tid, ok := d.translationID(version)
	if !ok {
		tid = 1
	}
	var b, c, v int
	var text string
	err := d.sql.QueryRowContext(ctx, `
		SELECT book_id, chapter, verse, text FROM verses WHERE translation_id=? AND length(text) > 8
		ORDER BY RANDOM() LIMIT 1`, tid).Scan(&b, &c, &v, &text)
	if err != nil {
		return RandomVerse{}, err
	}
	book, _ := d.bookByID(b)
	return RandomVerse{ScriptureRef: ScriptureRef{
		BookID: b, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
		Chapter: c, Verse: v, EndVerse: v,
		Ref: fmt.Sprintf("%s.%d.%d", book.Code, c, v), Label: formatRefLabel(book, c, v, c, v, false), Text: text,
	}}, nil
}
