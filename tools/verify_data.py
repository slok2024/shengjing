#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""《圣言》数据库独立校验脚本：python tools/verify_data.py [bible.db]"""
from __future__ import annotations

import json
import sqlite3
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
DB = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else ROOT / "bible.db"
fails: list[str] = []
checks = 0


def check(cond: bool, label: str, detail: str = "") -> None:
    global checks
    checks += 1
    if cond:
        print(f"  PASS  {label}" + (f" — {detail}" if detail else ""))
    else:
        print(f"  FAIL  {label}" + (f" — {detail}" if detail else ""))
        fails.append(label)


def main() -> None:
    if not DB.exists():
        raise SystemExit(f"找不到数据库: {DB}")
    con = sqlite3.connect(f"file:{DB.as_posix()}?mode=ro", uri=True)
    one = lambda sql, *a: con.execute(sql, a).fetchone()[0]

    print(f"校验数据库: {DB}  ({DB.stat().st_size / 1048576:.1f} MB)\n")
    print("[1] 结构完整性与索引")
    check(one("PRAGMA integrity_check") == "ok", "PRAGMA integrity_check = ok")
    check(len(con.execute("PRAGMA foreign_key_check").fetchall()) == 0, "外键检查无违例")
    check(one("SELECT value FROM meta WHERE key='schema_version'") == "1", "schema_version = 1")
    idx = {r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='index'")}
    for name in ("idx_verses_ref", "idx_xref_lookup", "idx_encyclopedia_cat", "idx_reading_progress_last"):
        check(name in idx, f"索引存在: {name}")
    fts = {r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE name LIKE 'verses_fts%'")}
    check("verses_fts" in fts, "FTS5 虚表 verses_fts 存在")
    check(one("SELECT COUNT(*) FROM sqlite_master WHERE name='idx_verses_chapter'") == 0, "无冗余索引（idx_verses_ref 已覆盖章节查询）")

    print("\n[2] 书卷与译本规模")
    check(one("SELECT COUNT(*) FROM books") == 66, "书卷 66 卷")
    check(one("SELECT COUNT(DISTINCT book_id || ':' || chapter) FROM verses WHERE translation_id=1") == 1189, "和合本 1,189 章")
    expected = {1: 31021, 2: 31021, 3: 31102, 4: 31098, 5: 31086, 6: 7957, 7: 23318}
    for tid, want in expected.items():
        got = one("SELECT COUNT(*) FROM verses WHERE translation_id=?", tid)
        name = one("SELECT short_name FROM translations WHERE id=?", tid)
        check(got == want, f"{name} 节数 = {want}", f"实际 {got}")
    check(one("SELECT COUNT(*) FROM translations") == 7, "译本 7 个")
    check(one("SELECT COUNT(DISTINCT book_id) FROM verses WHERE translation_id=6") == 27, "TR 仅含新约 27 卷")
    check(one("SELECT COUNT(DISTINCT book_id) FROM verses WHERE translation_id=7") == 39, "WLC 仅含旧约 39 卷")
    check(one("SELECT COUNT(*) FROM verses WHERE trim(text)=''") == 0, "无空经文")

    print("\n[3] 文本抽检（准确性）")
    def text(tid, b, c, v):
        r = con.execute("SELECT text FROM verses WHERE translation_id=? AND book_id=? AND chapter=? AND verse=?", (tid, b, c, v)).fetchone()
        return r[0] if r else ""
    check(text(1, 1, 1, 1) == "起初，　神创造天地。", "和合本 创世记 1:1", text(1, 1, 1, 1))
    check("神爱世人" in text(1, 43, 3, 16) and "不至灭亡" in text(1, 43, 3, 16) and "反得永生" in text(1, 43, 3, 16), "和合本 约翰福音 3:16（神爱世人 / 不至灭亡 / 反得永生）", text(1, 43, 3, 16)[:40])
    check(text(1, 19, 23, 1) == "耶和华是我的牧者，我必不至缺乏。", "和合本 诗篇 23:1")
    check(text(1, 46, 13, 4).startswith("爱是恒久忍耐，又有恩慈"), "和合本 哥林多前书 13:4")
    check("阿们" in text(1, 66, 22, 21), "和合本 启示录 22:21")
    check("神愛世人" in text(2, 43, 3, 16) and "不至滅亡" in text(2, 43, 3, 16), "繁体和合本 约翰福音 3:16", text(2, 43, 3, 16)[:32])
    check(text(3, 1, 1, 1) == "In the beginning God created the heaven and the earth.", "KJV Genesis 1:1")
    check("For God so loved the world" in text(4, 43, 3, 16), "WEB John 3:16")
    check(text(5, 1, 1, 1) == "In the beginning God created the heavens and the earth.", "ASV Genesis 1:1")
    check(text(6, 40, 1, 1).startswith("βιβλος"), "TR Matthew 1:1（希腊文）")
    check("בְּרֵאשִׁית" in text(7, 1, 1, 1), "WLC Genesis 1:1（希伯来文含元音）")
    # 简繁逐节一致
    diff = one("""SELECT COUNT(*) FROM verses a JOIN verses b ON a.book_id=b.book_id AND a.chapter=b.chapter AND a.verse=b.verse
                  WHERE a.translation_id=1 AND b.translation_id=2""")
    check(diff == 31021, "简体/繁体逐节对齐 31,021 节")
    # 重复行
    dup = one("SELECT COUNT(*) FROM (SELECT translation_id, book_id, chapter, verse FROM verses GROUP BY 1,2,3,4 HAVING COUNT(*)>1)")
    check(dup == 0, "无重复 (译本, 卷, 章, 节) 记录")

    print("\n[4] 全文索引（FTS5 trigram）")
    r = con.execute("""SELECT v.book_id, v.chapter, v.verse FROM verses_fts JOIN verses v ON v.id=verses_fts.rowid
                       WHERE verses_fts MATCH ? AND v.translation_id=1""", ('"神爱世人"',)).fetchall()
    check(r == [(43, 3, 16)], "FTS5 短语检索「神爱世人」→ 约翰福音 3:16", str(r))
    r = con.execute("""SELECT v.book_id, v.chapter, v.verse FROM verses_fts JOIN verses v ON v.id=verses_fts.rowid
                       WHERE verses_fts MATCH ? AND v.translation_id=3""", ('"For God so loved"',)).fetchall()
    check((1, 1, 1) not in r and (43, 3, 16) in r, "FTS5 英文短语检索 → 包含 John 3:16", str(r[:3]))
    check(one("SELECT COUNT(*) FROM verses_fts_idx") > 0, "FTS5 索引段非空")

    print("\n[5] 交叉引用")
    check(one("SELECT COUNT(*) FROM cross_refs") == 344799, "交叉引用 344,799 条")
    check(one("SELECT COUNT(*) FROM cross_refs WHERE votes<0") > 0 and one("SELECT MAX(votes) FROM cross_refs") == 1268, "票数范围正常（最高 1268）")
    check(one("SELECT COUNT(*) FROM cross_refs WHERE from_book NOT BETWEEN 1 AND 66 OR from_chapter<1 OR from_verse<1 OR to_book NOT BETWEEN 1 AND 66 OR to_chapter<1 OR to_verse<1") == 0, "引用坐标均合法")
    check(one("SELECT COUNT(*) FROM cross_refs WHERE from_book=43 AND from_chapter=3 AND from_verse=16") == 23, "约翰福音 3:16 有 23 条交叉引用")
    check(one("SELECT COUNT(*) FROM cross_refs WHERE from_book=1 AND from_chapter=1 AND from_verse=1") == 62, "创世记 1:1 有 62 条交叉引用")

    print("\n[6] 辅助内容")
    check(one("SELECT COUNT(*) FROM encyclopedia") == 76, "百科词条 76")
    check(one("SELECT COUNT(*) FROM topics") == 15, "主题 15")
    check(one("SELECT COUNT(*) FROM topic_verses") == 150, "主题经文 150")
    check(one("SELECT COUNT(*) FROM daily_verses") == 31, "每日金句 31")
    check(one("SELECT COUNT(*) FROM reading_plans") == 7, "读经计划 7")
    check(one("SELECT COUNT(*) FROM plan_days") == 570, "计划天数合计 570")
    # 计划连续性
    bad = 0
    for pid, days in con.execute("SELECT id, days FROM reading_plans"):
        got = [r[0] for r in con.execute("SELECT day FROM plan_days WHERE plan_id=? ORDER BY day", (pid,))]
        if got != list(range(1, days + 1)):
            bad += 1
    check(bad == 0, "每个计划的每日安排连续完整")
    # 计划章节范围合法性
    inv = 0
    for (raw,) in con.execute("SELECT readings FROM plan_days"):
        for b, s, e in json.loads(raw):
            ch = one("SELECT chapter_count FROM books WHERE id=?", b)
            if not (1 <= b <= 66 and 1 <= s <= e <= ch):
                inv += 1
    check(inv == 0, "计划阅读章节均在书卷章数范围内")
    # 关键经节存在
    miss = 0
    for ref in con.execute("SELECT key_verse_ref FROM books"):
        b, c, v = ref[0].split(".")
        bid = one("SELECT id FROM books WHERE code=?", b)
        if one("SELECT COUNT(*) FROM verses WHERE translation_id=1 AND book_id=? AND chapter=? AND verse=?", bid, int(c), int(v)) == 0:
            miss += 1
    check(miss == 0, "66 卷关键经节均存在于和合本")

    print(f"\n===== 校验完成：{checks - len(fails)}/{checks} 项通过 =====")
    con.close()
    if fails:
        print("未通过项目：" + "；".join(fails))
        raise SystemExit(1)


if __name__ == "__main__":
    main()
