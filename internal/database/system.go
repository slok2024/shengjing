package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// BackupsDir 返回备份目录（数据库文件同级的 backups/）。
func (d *DB) BackupsDir() string {
	return filepath.Join(filepath.Dir(d.Path), "backups")
}

// ListBackups 列出已有备份（按修改时间倒序）。
func (d *DB) ListBackups() []BackupItem {
	dir := d.BackupsDir()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []BackupItem{}
	}
	items := []BackupItem{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".db") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, BackupItem{Name: e.Name(), Size: info.Size(), CreatedAt: info.ModTime().Format(time.RFC3339)})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt != items[j].CreatedAt {
			return items[i].CreatedAt > items[j].CreatedAt
		}
		return items[i].Name > items[j].Name
	})
	if len(items) > 12 {
		items = items[:12]
	}
	return items
}

// Backup 使用 VACUUM INTO 生成一致性快照备份。
func (d *DB) Backup(ctx context.Context) (BackupResult, error) {
	start := time.Now()
	dir := d.BackupsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return BackupResult{}, fmt.Errorf("创建备份目录失败：%w", err)
	}
	stamp := time.Now().Format("20060102-150405")
	name := fmt.Sprintf("bible-backup-%s.db", stamp)
	path := filepath.Join(dir, name)
	for i := 2; ; i++ {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			break
		}
		name = fmt.Sprintf("bible-backup-%s-%d.db", stamp, i)
		path = filepath.Join(dir, name)
	}
	// VACUUM INTO 不接受绑定参数，路径需安全转义
	escaped := strings.ReplaceAll(path, "'", "''")
	if _, err := d.sql.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return BackupResult{}, fmt.Errorf("备份失败：%w", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return BackupResult{}, err
	}
	return BackupResult{
		Path: path, Name: name, Size: info.Size(), CreatedAt: time.Now().Format(time.RFC3339),
		ElapsedMS: float64(time.Since(start).Microseconds()) / 1000.0,
	}, nil
}

// SystemInfo 汇总系统、数据库与内容信息，供“关于与数据”页面展示。
func (d *DB) SystemInfo(ctx context.Context) (SystemInfo, error) {
	var si SystemInfo
	si.App = d.App()
	si.Stats = d.Stats()
	si.GoVersion = runtime.Version()
	si.OS = runtime.GOOS
	si.Arch = runtime.GOARCH
	si.NumCPU = runtime.NumCPU()
	si.DBPath = d.Path
	if info, err := os.Stat(d.Path); err == nil {
		si.DBSize = info.Size()
	}
	_ = d.sql.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&si.DBPages)
	_ = d.sql.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&si.DBPageSize)
	_ = d.sql.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&si.DBJournalMode)
	si.Integrity = d.integrityResult(ctx)
	si.UptimeSeconds = int64(time.Since(d.startedAt).Seconds())
	si.Translations = d.Translations()
	si.Sources = d.Sources()
	si.Backups = d.ListBackups()
	si.DataCounts = map[string]int{
		"books": si.Stats.Books, "chapters": si.Stats.Chapters, "cuvs_verses": si.Stats.CuvsVerses,
		"translations": si.Stats.Translations, "all_verses": si.Stats.AllVerses, "cross_refs": si.Stats.CrossRefs,
		"encyclopedia": si.Stats.Encyclopedia, "topics": si.Stats.Topics, "plans": si.Stats.Plans,
		"daily_verses": si.Stats.DailyVerses,
	}
	return si, nil
}

// Optimize 执行 PRAGMA optimize，供维护入口调用。
func (d *DB) Optimize(ctx context.Context) error {
	_, err := d.sql.ExecContext(ctx, `PRAGMA optimize`)
	return err
}

// 保留 sql 引用，避免某些构建标签组合下未使用导入
var _ = sql.ErrNoRows
