// Package database 提供《圣言》SQLite 数据库的访问层。
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// DB 封装 SQLite 连接池与只读元数据缓存。
type DB struct {
	sql  *sql.DB
	Path string

	mu           sync.RWMutex
	translations []Translation
	books        []Book
	sources      []Source
	stats        Stats
	app          AppInfo
	startedAt    time.Time
	counts       map[string]int

	integrityMu   sync.RWMutex
	integrity     string
	integrityTime time.Time

	// 后台完整性检查的取消与完成信号：Close 时先取消并等待其释放连接，确保数据库文件句柄立即释放。
	bgCancel context.CancelFunc
	bgDone   chan struct{}
}

// Open 打开数据库并校验结构。DSN 中的 PRAGMA 会应用到连接池中的每个连接。
func Open(path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(abs); err != nil {
		return nil, fmt.Errorf("找不到数据库文件 %s：%w", abs, err)
	}
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	if runtime.GOOS == "windows" && !strings.HasPrefix(u.Path, "/") {
		u.Path = "/" + u.Path
	}
	q := u.Query()
	q.Set("_busy_timeout", "5000")
	q.Set("_journal_mode", "DELETE")
	q.Set("_synchronous", "NORMAL")
	q.Set("_cache_size", "-20000")
	q.Set("_mmap_size", "268435456")
	q.Set("_foreign_keys", "on")
	q.Set("_temp_store", "memory")
	q.Set("_txlock", "immediate")
	u.RawQuery = q.Encode()

	conn, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	conn.SetMaxOpenConns(8)
	conn.SetMaxIdleConns(8)
	conn.SetConnMaxLifetime(0)
	conn.SetConnMaxIdleTime(5 * time.Minute)

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := conn.PingContext(ctx); err != nil {
		conn.Close()
		return nil, fmt.Errorf("连接数据库失败：%w", err)
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	d := &DB{sql: conn, Path: abs, startedAt: time.Now(), bgCancel: bgCancel, bgDone: make(chan struct{})}
	if err := d.validate(ctx); err != nil {
		bgCancel()
		close(d.bgDone)
		conn.Close()
		return nil, err
	}
	if err := d.loadCache(ctx); err != nil {
		bgCancel()
		close(d.bgDone)
		conn.Close()
		return nil, err
	}
	// 后台预热数据库完整性检查，避免首次打开“关于”页时等待
	go d.refreshIntegrity(bgCtx)
	return d, nil
}

// refreshIntegrity 执行 PRAGMA quick_check 并缓存结果；父上下文被取消（数据库关闭）时放弃检查。
func (d *DB) refreshIntegrity(parent context.Context) {
	defer close(d.bgDone)
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	var result string
	if err := d.sql.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&result); err != nil {
		if parent.Err() != nil {
			return // 数据库正在关闭，不记录被中断的检查结果
		}
		result = "error: " + err.Error()
	}
	d.integrityMu.Lock()
	d.integrity = result
	d.integrityTime = time.Now()
	d.integrityMu.Unlock()
}

// integrityResult 返回缓存的完整性检查结果（超过 10 分钟则重新检查）。
func (d *DB) integrityResult(ctx context.Context) string {
	d.integrityMu.RLock()
	res, at := d.integrity, d.integrityTime
	d.integrityMu.RUnlock()
	if res != "" && time.Since(at) < 10*time.Minute {
		return res
	}
	if err := d.sql.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&res); err != nil {
		res = "error: " + err.Error()
	}
	d.integrityMu.Lock()
	d.integrity, d.integrityTime = res, time.Now()
	d.integrityMu.Unlock()
	return res
}

func (d *DB) validate(ctx context.Context) error {
	var version string
	err := d.sql.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='schema_version'").Scan(&version)
	if err != nil {
		return fmt.Errorf("数据库结构不正确或文件损坏（缺少 meta 表）：%w", err)
	}
	if version != "1" {
		return fmt.Errorf("不支持的数据库结构版本 %q（需要 1）", version)
	}
	// 确认 FTS5 全文索引可用；若编译时缺少 sqlite_fts5 标签，这里给出明确提示
	var ftsRow int
	if err := d.sql.QueryRowContext(ctx, "SELECT rowid FROM verses_fts LIMIT 1").Scan(&ftsRow); err != nil {
		return fmt.Errorf("全文索引不可用，请使用 -tags sqlite_fts5 重新构建程序：%w", err)
	}
	return nil
}

// Close 取消后台检查、等待其释放连接后关闭连接池，确保 Windows 下数据库文件句柄立即释放。
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	if d.bgCancel != nil {
		d.bgCancel()
	}
	if d.bgDone != nil {
		select {
		case <-d.bgDone:
		case <-time.After(3 * time.Second):
		}
	}
	return d.sql.Close()
}

// SQL 暴露底层连接，供测试与系统维护使用。
func (d *DB) SQL() *sql.DB { return d.sql }

// SetMaxOpenConns 调整连接池上限（1–64），用于控制台按机器配置调节并发读取能力。
func (d *DB) SetMaxOpenConns(n int) {
	if d == nil || d.sql == nil {
		return
	}
	if n < 1 {
		n = 1
	}
	if n > 64 {
		n = 64
	}
	d.sql.SetMaxOpenConns(n)
	d.sql.SetMaxIdleConns(n)
}

// MaxOpenConns 返回当前连接池上限。
func (d *DB) MaxOpenConns() int { return d.sql.Stats().MaxOpenConnections }

// StartedAt 返回进程内数据库对象的创建时间。
func (d *DB) StartedAt() time.Time { return d.startedAt }

// ErrNotFound 表示请求的资源不存在。
var ErrNotFound = errors.New("not found")

// ErrBadRequest 表示请求参数不合法。
var ErrBadRequest = errors.New("bad request")

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// likeEscape 转义 LIKE 模式中的通配符（配合 ESCAPE '\' 使用）。
func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (d *DB) loadCache(ctx context.Context) error {
	// translations
	rows, err := d.sql.QueryContext(ctx, `
		SELECT t.id, t.code, t.name, t.short_name, t.language, t.lang, COALESCE(t.year,0), t.license, t.license_note,
		       t.source, t.source_url, COALESCE(t.attribution,''), t.sort_order,
		       (SELECT COUNT(*) FROM verses v WHERE v.translation_id = t.id) AS verse_count,
		       (SELECT COUNT(DISTINCT book_id) FROM verses v WHERE v.translation_id = t.id) AS book_count
		FROM translations t ORDER BY t.sort_order, t.id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var trans []Translation
	for rows.Next() {
		var t Translation
		var bookCount int
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.Short, &t.Language, &t.Lang, &t.Year, &t.License, &t.LicenseNote,
			&t.Source, &t.SourceURL, &t.Attribution, &t.Sort, &t.VerseCount, &bookCount); err != nil {
			return err
		}
		t.IsDefault = t.Code == "cuvs"
		switch {
		case bookCount >= 66:
			t.Scope = "all"
		case bookCount <= 27:
			t.Scope = "nt"
		default:
			t.Scope = "ot"
		}
		t.HasOT = t.Scope == "all" || t.Scope == "ot"
		t.HasNT = t.Scope == "all" || t.Scope == "nt"
		t.Searchable = t.ID <= 5
		trans = append(trans, t)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	// books
	brows, err := d.sql.QueryContext(ctx, `
		SELECT id, code, name_zh, name_short, name_en, author, date_text, testament, category, category_order,
		       theme, summary, key_verse_ref, key_verse_text, chapter_count, verse_count
		FROM books ORDER BY id`)
	if err != nil {
		return err
	}
	defer brows.Close()
	var books []Book
	for brows.Next() {
		var b Book
		if err := brows.Scan(&b.ID, &b.Code, &b.Name, &b.Short, &b.En, &b.Author, &b.Date, &b.Testament, &b.Category,
			&b.CategoryOrder, &b.Theme, &b.Summary, &b.KeyVerseRef, &b.KeyVerseText, &b.Chapters, &b.Verses); err != nil {
			return err
		}
		books = append(books, b)
	}
	if err := brows.Err(); err != nil {
		return err
	}

	// sources
	srows, err := d.sql.QueryContext(ctx, `SELECT id, name, url, license, usage, note FROM data_sources ORDER BY id`)
	if err != nil {
		return err
	}
	defer srows.Close()
	var sources []Source
	for srows.Next() {
		var s Source
		if err := srows.Scan(&s.ID, &s.Name, &s.URL, &s.License, &s.Usage, &s.Note); err != nil {
			return err
		}
		sources = append(sources, s)
	}
	if err := srows.Err(); err != nil {
		return err
	}

	// meta/counts/stats
	var app AppInfo
	metaRows, err := d.sql.QueryContext(ctx, `SELECT key, value FROM meta`)
	if err != nil {
		return err
	}
	defer metaRows.Close()
	raw := map[string]string{}
	for metaRows.Next() {
		var k, v string
		if err := metaRows.Scan(&k, &v); err != nil {
			return err
		}
		raw[k] = v
	}
	app.Name = raw["app_name"]
	app.Version = raw["app_version"]
	app.DataVersion = raw["data_version"]
	app.BuiltAt = raw["built_at"]
	_, _ = fmt.Sscanf(raw["schema_version"], "%d", &app.SchemaVersion)

	var stats Stats
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM books`).Scan(&stats.Books)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(DISTINCT book_id || ':' || chapter) FROM verses WHERE translation_id=1`).Scan(&stats.Chapters)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM verses WHERE translation_id=1`).Scan(&stats.CuvsVerses)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM translations`).Scan(&stats.Translations)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM cross_refs`).Scan(&stats.CrossRefs)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM encyclopedia`).Scan(&stats.Encyclopedia)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM topics`).Scan(&stats.Topics)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM reading_plans`).Scan(&stats.Plans)
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM daily_verses`).Scan(&stats.DailyVerses)
	var allVerses int
	_ = d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM verses`).Scan(&allVerses)
	stats.AllVerses = allVerses

	d.mu.Lock()
	d.translations, d.books, d.sources, d.stats, d.app = trans, books, sources, stats, app
	d.mu.Unlock()
	return nil
}

// Translations 返回译本列表的副本。
func (d *DB) Translations() []Translation {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Translation, len(d.translations))
	copy(out, d.translations)
	return out
}

// Books 返回书卷列表的副本。
func (d *DB) Books() []Book {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Book, len(d.books))
	copy(out, d.books)
	return out
}

// Sources 返回数据来源列表。
func (d *DB) Sources() []Source {
	d.mu.RLock()
	defer d.mu.RUnlock()
	out := make([]Source, len(d.sources))
	copy(out, d.sources)
	return out
}

// Stats 返回数据库内容统计。
func (d *DB) Stats() Stats {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.stats
}

// App 返回应用元信息。
func (d *DB) App() AppInfo {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.app
}

func (d *DB) translationByCode(code string) (Translation, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, t := range d.translations {
		if t.Code == code {
			return t, true
		}
	}
	return Translation{}, false
}

func (d *DB) bookByID(id int) (Book, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if id < 1 || id > len(d.books) {
		return Book{}, false
	}
	return d.books[id-1], true
}

// BookInfo 返回不含长文本的轻量书卷信息（用于其他返回值）。
func (d *DB) lightBook(b Book) BookLight {
	return BookLight{ID: b.ID, Code: b.Code, Name: b.Name, Short: b.Short, En: b.En, Testament: b.Testament, Category: b.Category, Chapters: b.Chapters, Verses: b.Verses}
}
