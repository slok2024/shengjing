package database

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// extraBookAliases 补充常用英文缩写、全称与中文别称。
var extraBookAliases = map[int][]string{
	1: {"genesis", "gen", "创世记", "创世纪"}, 2: {"exodus", "exod", "exo", "出埃及记"}, 3: {"leviticus", "lev", "利未记"},
	4: {"numbers", "num", "民数记"}, 5: {"deuteronomy", "deut", "deu", "申命记"},
	6: {"joshua", "josh", "jos", "约书亚记"}, 7: {"judges", "judg", "jdg", "士师记"}, 8: {"ruth", "rut", "路得记"},
	9: {"1 samuel", "1samuel", "1 sam", "1sam", "1sa", "撒母耳记上"}, 10: {"2 samuel", "2samuel", "2 sam", "2sam", "2sa", "撒母耳记下"},
	11: {"1 kings", "1kings", "1 kgs", "1kgs", "1ki", "列王纪上"}, 12: {"2 kings", "2kings", "2 kgs", "2kgs", "2ki", "列王纪下"},
	13: {"1 chronicles", "1chronicles", "1 chr", "1chr", "1ch", "历代志上"}, 14: {"2 chronicles", "2chronicles", "2 chr", "2chr", "2ch", "历代志下"},
	15: {"ezra", "ezr", "以斯拉记"}, 16: {"nehemiah", "neh", "尼希米记"}, 17: {"esther", "esth", "est", "以斯帖记"},
	18: {"job", "约伯记"}, 19: {"psalms", "psalm", "psa", "ps", "诗篇", "诗"}, 20: {"proverbs", "prov", "pro", "箴言"},
	21: {"ecclesiastes", "eccl", "ecc", "传道书"}, 22: {"song of solomon", "song of songs", "song", "sng", "雅歌"},
	23: {"isaiah", "isa", "以赛亚书"}, 24: {"jeremiah", "jer", "耶利米书"}, 25: {"lamentations", "lam", "耶利米哀歌"},
	26: {"ezekiel", "ezek", "eze", "以西结书"}, 27: {"daniel", "dan", "但以理书"}, 28: {"hosea", "hos", "何西阿书"},
	29: {"joel", "joe", "约珥书"}, 30: {"amos", "amo", "阿摩司书"}, 31: {"obadiah", "obad", "oba", "俄巴底亚书"},
	32: {"jonah", "jon", "约拿书"}, 33: {"micah", "mic", "弥迦书"}, 34: {"nahum", "nah", "那鸿书"},
	35: {"habakkuk", "hab", "哈巴谷书"}, 36: {"zephaniah", "zeph", "zep", "西番雅书"}, 37: {"haggai", "hag", "哈该书"},
	38: {"zechariah", "zech", "zec", "撒迦利亚书"}, 39: {"malachi", "mal", "玛拉基书"},
	40: {"matthew", "matt", "mat", "马太福音"}, 41: {"mark", "mrk", "mar", "马可福音"}, 42: {"luke", "luk", "路加福音"},
	43: {"john", "joh", "约翰福音", "约翰"}, 44: {"acts", "act", "使徒行传"}, 45: {"romans", "rom", "罗马书"},
	46: {"1 corinthians", "1corinthians", "1 cor", "1cor", "1co", "哥林多前书"}, 47: {"2 corinthians", "2corinthians", "2 cor", "2cor", "2co", "哥林多后书"},
	48: {"galatians", "gal", "加拉太书"}, 49: {"ephesians", "eph", "以弗所书"}, 50: {"philippians", "phil", "php", "腓立比书"},
	51: {"colossians", "col", "歌罗西书"}, 52: {"1 thessalonians", "1thessalonians", "1 thess", "1thess", "1th", "帖撒罗尼迦前书"},
	53: {"2 thessalonians", "2thessalonians", "2 thess", "2thess", "2th", "帖撒罗尼迦后书"},
	54: {"1 timothy", "1timothy", "1 tim", "1tim", "1ti", "提摩太前书"}, 55: {"2 timothy", "2timothy", "2 tim", "2tim", "2ti", "提摩太后书"},
	56: {"titus", "tit", "提多书"}, 57: {"philemon", "phlm", "phm", "腓利门书"}, 58: {"hebrews", "heb", "希伯来书"},
	59: {"james", "jas", "雅各书"}, 60: {"1 peter", "1peter", "1 pet", "1pet", "1pe", "彼得前书"}, 61: {"2 peter", "2peter", "2 pet", "2pet", "2pe", "彼得后书"},
	62: {"1 john", "1john", "1 jn", "1jn", "约翰一书", "约翰壹书"}, 63: {"2 john", "2john", "2 jn", "2jn", "约翰二书", "约翰贰书"},
	64: {"3 john", "3john", "3 jn", "3jn", "约翰三书", "约翰参书"}, 65: {"jude", "jud", "犹大书"}, 66: {"revelation", "rev", "启", "启示录"},
}

// 保证相同的别名不会误配到多卷（如 "jud" 仅归犹大书）。
func (d *DB) aliasTable() []struct {
	alias  string
	bookID int
} {
	type pair struct {
		alias  string
		bookID int
	}
	seen := map[string]int{}
	all := d.Books()
	for _, b := range all {
		for _, a := range []string{b.Name, b.Short, b.En, b.Code} {
			key := strings.ToLower(strings.TrimSpace(a))
			if key != "" {
				if _, ok := seen[key]; !ok {
					seen[key] = b.ID
				}
			}
		}
	}
	for id, extras := range extraBookAliases {
		for _, a := range extras {
			key := strings.ToLower(strings.TrimSpace(a))
			if key == "" {
				continue
			}
			// 已存在的短别名优先保留（例如 "jud" 不覆盖为士师记）
			if _, ok := seen[key]; !ok {
				seen[key] = id
			}
		}
	}
	// 明确修正常见英文缩写
	override := map[string]int{"jud": 65, "judg": 7, "jdg": 7, "ps": 19, "psa": 19, "php": 50, "phm": 57, "phlm": 57}
	for k, v := range override {
		seen[k] = v
	}
	out := make([]struct {
		alias  string
		bookID int
	}, 0, len(seen))
	for a, id := range seen {
		out = append(out, struct {
			alias  string
			bookID int
		}{a, id})
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i].alias) != len(out[j].alias) {
			return len(out[i].alias) > len(out[j].alias)
		}
		return out[i].alias < out[j].alias
	})
	return out
}

var refTailRe = regexp.MustCompile(`^(\d+)(?:\s*:\s*(\d+)(?:\s*[-–—~至]\s*(\d+))?)?$`)

// normalizeRefInput 统一全角数字、冒号，并把“第 3 章 16 节”转为“3:16”。
func normalizeRefInput(q string) string {
	q = strings.TrimSpace(q)
	repl := strings.NewReplacer(
		"：", ":", "﹕", ":", "　", " ", "－", "-", "—", "-", "–", "-", "~", "-", "至", "-",
		"０", "0", "１", "1", "２", "2", "３", "3", "４", "4", "５", "5", "６", "6", "７", "7", "８", "8", "９", "9",
		"章", ":", "第", "", "节", "",
	)
	q = repl.Replace(q)
	// 折叠空白
	q = strings.Join(strings.Fields(q), " ")
	// 去掉书卷名与数字之间的空格不影响按数字切分；保留原样即可
	return q
}

// ResolveReference 将“约3:16”“约翰福音 3:16-18”“John 3”等解析为结构化引用。
func (d *DB) ResolveReference(q string) (ResolvedRef, error) {
	raw := strings.TrimSpace(q)
	if raw == "" {
		return ResolvedRef{}, fmt.Errorf("%w: 引用为空", ErrBadRequest)
	}
	norm := normalizeRefInput(raw)
	lower := strings.ToLower(norm)

	type match struct {
		bookID int
		rest   string
		alias  string
	}
	var matches []match
	for _, a := range d.aliasTable() {
		if !strings.HasPrefix(lower, a.alias) {
			continue
		}
		rest := strings.TrimSpace(norm[len(a.alias):])
		// 别名后必须是结尾、数字或数字开头；避免 "john" 匹配 "johnx"
		// 英文别名若紧跟字母则跳过
		if len(lower) > len(a.alias) {
			next := lower[len(a.alias)]
			if (next >= 'a' && next <= 'z') || next == '_' {
				continue
			}
		}
		matches = append(matches, match{bookID: a.bookID, rest: rest, alias: a.alias})
	}
	if len(matches) == 0 {
		return ResolvedRef{}, fmt.Errorf("%w: 无法识别书卷", ErrNotFound)
	}
	// 别名按长度降序，取第一个；但若较长别名的 rest 无法解析，则尝试下一个
	for _, m := range matches {
		book, ok := d.bookByID(m.bookID)
		if !ok {
			continue
		}
		if m.rest == "" {
			return ResolvedRef{
				Query: raw, Kind: "book", BookID: book.ID, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
				Label: fmt.Sprintf("%s %s", book.Name, book.En), Ref: book.Code,
			}, nil
		}
		sub := refTailRe.FindStringSubmatch(m.rest)
		if sub == nil {
			continue
		}
		ch, _ := strconv.Atoi(sub[1])
		if ch < 1 || ch > book.Chapters {
			return ResolvedRef{}, fmt.Errorf("%w: %s 没有第 %d 章", ErrNotFound, book.Name, ch)
		}
		verse, endVerse := 0, 0
		if sub[2] != "" {
			verse, _ = strconv.Atoi(sub[2])
			if verse < 1 {
				verse = 0
			}
		}
		if sub[3] != "" {
			endVerse, _ = strconv.Atoi(sub[3])
		}
		if verse > 0 {
			// 和合本采用合并节时可能没有该节号；若不存在则退回章级
			if d.verseExists(1, book.ID, ch, verse) {
				if endVerse < verse {
					endVerse = verse
				}
				// 末节若不存在则收缩到范围内最后一节
				for endVerse > verse && !d.verseExists(1, book.ID, ch, endVerse) {
					endVerse--
				}
			} else {
				verse, endVerse = 0, 0
			}
		}
		kind := "chapter"
		ref := fmt.Sprintf("%s.%d", book.Code, ch)
		if verse > 0 {
			kind = "verse"
			ref = fmt.Sprintf("%s.%d.%d", book.Code, ch, verse)
		}
		return ResolvedRef{
			Query: raw, Kind: kind, BookID: book.ID, BookCode: book.Code, BookName: book.Name, BookShort: book.Short,
			Chapter: ch, Verse: verse, EndVerse: endVerse, Ref: ref,
			Label: formatRefLabel(book, ch, verse, ch, endVerse, false),
		}, nil
	}
	return ResolvedRef{}, fmt.Errorf("%w: 无法解析章节", ErrNotFound)
}

func (d *DB) verseExists(tid, book, chapter, verse int) bool {
	var n int
	_ = d.sql.QueryRow(`SELECT COUNT(*) FROM verses WHERE translation_id=? AND book_id=? AND chapter=? AND verse=?`, tid, book, chapter, verse).Scan(&n)
	return n > 0
}

// splitSimpleRef 解析 "Gen.12.1-3" / "1Cor.13.4-8" 形式的内部引用。
func splitSimpleRef(raw string) (code string, chapter, verse, endVerse int, err error) {
	parts := strings.SplitN(strings.TrimSpace(raw), ".", 3)
	if len(parts) < 3 {
		return "", 0, 0, 0, fmt.Errorf("%w: 无法解析引用 %q", ErrBadRequest, raw)
	}
	code = parts[0]
	chapter, err = strconv.Atoi(parts[1])
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("%w: 无法解析引用 %q", ErrBadRequest, raw)
	}
	v := parts[2]
	end := ""
	if i := strings.IndexAny(v, "-–"); i >= 0 {
		end = v[i+1:]
		v = v[:i]
	}
	verse, err = strconv.Atoi(v)
	if err != nil {
		return "", 0, 0, 0, fmt.Errorf("%w: 无法解析引用 %q", ErrBadRequest, raw)
	}
	endVerse = verse
	if end != "" {
		if n, e := strconv.Atoi(end); e == nil {
			endVerse = n
		}
	}
	return code, chapter, verse, endVerse, nil
}
