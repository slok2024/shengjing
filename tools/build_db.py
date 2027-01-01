#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""构建《圣言》中文圣经研读数据库 (bible.db)

可复现构建：
    python tools/build_db.py [输出路径]

数据来源见 data_sources/README.md 与 data_sources/raw/。
依赖：Python 3.10+（标准库 sqlite3/json）、opencc-python-reimplemented（仅用于繁化）。
"""
from __future__ import annotations

import json
import os
import re
import sqlite3
import sys
import time
from collections import Counter
from datetime import datetime, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RAW = ROOT / "data_sources" / "raw"
CUR = ROOT / "data_sources" / "curated"
DEFAULT_OUT = ROOT / "bible.db"

# opencc 可能由 pip --target 安装到独立目录
for extra in (os.environ.get("OPENCC_PATH"), r"F:/dev/python/pip_global", str(ROOT / ".pydeps")):
    if extra and os.path.isdir(extra) and extra not in sys.path:
        sys.path.insert(0, extra)

try:
    from opencc import OpenCC
except Exception as exc:  # pragma: no cover
    raise SystemExit("缺少 opencc-python-reimplemented，请先执行: pip install opencc-python-reimplemented\n" + str(exc))


def log(msg: str) -> None:
    print(f"[build] {msg}", flush=True)


# 交叉引用文件中的书卷缩写 -> 标准 OSIS 代码
XREF_BOOKS = {
    "Gen": "Gen", "Exod": "Exod", "Lev": "Lev", "Num": "Num", "Deut": "Deut",
    "Josh": "Josh", "Judg": "Judg", "Ruth": "Ruth", "1Sam": "1Sam", "2Sam": "2Sam",
    "1Kgs": "1Kgs", "2Kgs": "2Kgs", "1Chr": "1Chr", "2Chr": "2Chr", "Ezra": "Ezra",
    "Neh": "Neh", "Esth": "Esth", "Job": "Job", "Ps": "Ps", "Prov": "Prov",
    "Eccl": "Eccl", "Song": "Song", "Isa": "Isa", "Jer": "Jer", "Lam": "Lam",
    "Ezek": "Ezek", "Dan": "Dan", "Hos": "Hos", "Joel": "Joel", "Amos": "Amos",
    "Obad": "Obad", "Jonah": "Jonah", "Mic": "Mic", "Nah": "Nah", "Hab": "Hab",
    "Zeph": "Zeph", "Hag": "Hag", "Zech": "Zech", "Mal": "Mal", "Matt": "Matt",
    "Mark": "Mark", "Luke": "Luke", "John": "John", "Acts": "Acts", "Rom": "Rom",
    "1Cor": "1Cor", "2Cor": "2Cor", "Gal": "Gal", "Eph": "Eph", "Phil": "Phil",
    "Col": "Col", "1Thess": "1Thess", "2Thess": "2Thess", "1Tim": "1Tim", "2Tim": "2Tim",
    "Titus": "Titus", "Phlm": "Phlm", "Heb": "Heb", "Jas": "Jas", "1Pet": "1Pet",
    "2Pet": "2Pet", "1John": "1John", "2John": "2John", "3John": "3John", "Jude": "Jude",
    "Rev": "Rev",
}

# 译本定义（顺序即 sort_order，cuvs=1 为默认译本）
TRANSLATIONS = [
    dict(id=1, code="cuvs", name="和合本（简体·神版）", short="和合本", language="中文", lang="zh-Hans", year=1919,
         license="公有领域（部分地区有争议）", source="IoannesRui/cuvs · 简体中文和合本（神版）",
         source_url="https://github.com/IoannesRui/cuvs",
         note="正文采用神版（凡指真神之处作“神”），保留原书的分节、标点与括号内小字。和合本于 1919 年出版，在多数司法管辖区属公有领域；香港圣经公会曾就港澳地区主张权利。",
         attribution=None),
    dict(id=2, code="cuvt", name="和合本（繁体·神版）", short="和合本·繁", language="繁体中文", lang="zh-Hant", year=1919,
         license="公有领域（转化文本）", source="由简体神版经 OpenCC s2tw 繁化并逐节对照",
         source_url="https://github.com/IoannesRui/cuvs",
         note="为便于对照，繁体版由简体神版按字转换（OpenCC s2tw）生成，并非某一印刷版繁体圣经的影印录入；分节与简体版完全一致。",
         attribution=None),
    dict(id=3, code="kjv", name="King James Version", short="KJV", language="English", lang="en", year=1769,
         license="Public Domain", source="midvash/bible-data · KJV",
         source_url="https://github.com/midvash/bible-data", note="King James Version (1769 standard text), public domain.", attribution=None),
    dict(id=4, code="web", name="World English Bible", short="WEB", language="English", lang="en", year=2000,
         license="Public Domain", source="midvash/bible-data · WEB",
         source_url="https://github.com/midvash/bible-data", note="World English Bible, public domain.", attribution=None),
    dict(id=5, code="asv", name="American Standard Version", short="ASV", language="English", lang="en", year=1901,
         license="Public Domain", source="midvash/bible-data · ASV",
         source_url="https://github.com/midvash/bible-data", note="American Standard Version (1901), public domain.", attribution=None),
    dict(id=6, code="tr", name="Textus Receptus（希腊文新约）", short="TR 希腊文", language="Ἑλληνικά", lang="grc", year=1550,
         license="Public Domain", source="midvash/bible-data · Textus Receptus (Stephanus 1550)",
         source_url="https://github.com/midvash/bible-data", note="仅新约 27 卷；Stephanus 1550 公认经文，公有领域。", attribution=None),
    dict(id=7, code="wlc", name="Westminster Leningrad Codex（希伯来文旧约）", short="WLC 希伯来文", language="עברית", lang="he", year=1008,
         license="WLC License（允许自由复制、分发与修改）", source="midvash/bible-data · WLC",
         source_url="https://tanach.us/", note="仅旧约 39 卷，含元音与重音符号。Westminster Leningrad Codex，J. Alan Groves Center for Advanced Biblical Research；使用请保留出处。", attribution="Westminster Leningrad Codex, J. Alan Groves Center for Advanced Biblical Research (https://tanach.us/)"),
]

# 交叉引用书卷代码（源文件）-> 本项目 OSIS（源文件已使用标准 OSIS 缩写）
XREF_TO_OSIS = dict(XREF_BOOKS)
XREF_TO_OSIS.update({"Exo": "Exod", "Deu": "Deut", "Jos": "Josh", "Jdg": "Judg", "Psa": "Ps", "Pro": "Prov",
                     "Ecc": "Eccl", "Sng": "Song", "Eze": "Ezek", "Joe": "Joel", "Amo": "Amos", "Oba": "Obad",
                     "Jon": "Jonah", "Zep": "Zeph", "Zec": "Zech", "Mat": "Matt", "Mar": "Mark", "Luk": "Luke",
                     "Joh": "John", "Act": "Acts", "1Co": "1Cor", "2Co": "2Cor", "Php": "Phil", "1Th": "1Thess",
                     "2Th": "2Thess", "1Ti": "1Tim", "2Ti": "2Tim", "Tit": "Titus", "Phm": "Phlm", "1Pe": "1Pet",
                     "2Pe": "2Pet", "1Jo": "1John", "2Jo": "2John", "3Jo": "3John"})


def verse_id(tid: int, book: int, ch: int, v: int) -> int:
    return tid * 100_000_000 + book * 1_000_000 + ch * 1000 + v


def parse_ref(book_map: dict[str, int], ref: str) -> tuple[int, int, int, int, int, int]:
    """'Gen.12.1-3' 或 'Gen.12.1-Gen.12.3' -> (b, c, v, end_b, end_c, end_v)"""
    ref = ref.strip()
    first, _, last = ref.partition("-")
    b1, c1, v1 = first.split(".")
    b, c, v = book_map[b1], int(c1), int(v1)
    if not last:
        return b, c, v, b, c, v
    last = last.replace("–", "-")
    if "." in last:
        b2, c2, v2 = last.split(".")
        if b2.isdigit():
            b2, c2, v2 = b1, b2, c2  # 理论上的 Book.ch-v 形式
        return b, c, v, book_map[b2], int(c2), int(v2)
    # 同章范围，如 Gen.1.1-3；若末段是章节如 Gen.1.1-2.3 则按章.节处理
    p = last.split(".")
    if len(p) == 2:
        b2 = book_map[p[0]] if p[0] in book_map else b
        if p[0] in book_map:
            return b, c, v, b2, int(p[1]), 999
        return b, c, v, b, int(p[0]), int(p[1])
    return b, c, v, b, c, int(last)


def load_curated(name: str):
    with open(CUR / name, encoding="utf-8") as f:
        return json.load(f)


def create_schema(con: sqlite3.Connection) -> None:
    con.executescript(
        """
        PRAGMA page_size = 4096;
        PRAGMA auto_vacuum = NONE;
        PRAGMA journal_mode = DELETE;
        PRAGMA synchronous = OFF;
        PRAGMA temp_store = MEMORY;

        CREATE TABLE meta (
            key   TEXT PRIMARY KEY,
            value TEXT NOT NULL
        ) WITHOUT ROWID;

        CREATE TABLE translations (
            id          INTEGER PRIMARY KEY,
            code        TEXT NOT NULL UNIQUE,
            name        TEXT NOT NULL,
            short_name  TEXT NOT NULL,
            language    TEXT NOT NULL,
            lang        TEXT NOT NULL,
            year        INTEGER,
            license     TEXT NOT NULL,
            license_note TEXT NOT NULL DEFAULT '',
            source      TEXT NOT NULL DEFAULT '',
            source_url  TEXT NOT NULL DEFAULT '',
            attribution TEXT,
            sort_order  INTEGER NOT NULL DEFAULT 0
        );

        CREATE TABLE books (
            id            INTEGER PRIMARY KEY,
            code          TEXT NOT NULL UNIQUE,
            name_zh       TEXT NOT NULL,
            name_short    TEXT NOT NULL,
            name_en       TEXT NOT NULL,
            author        TEXT NOT NULL DEFAULT '',
            date_text     TEXT NOT NULL DEFAULT '',
            testament     TEXT NOT NULL CHECK (testament IN ('OT','NT')),
            category      TEXT NOT NULL,
            category_order INTEGER NOT NULL,
            theme         TEXT NOT NULL DEFAULT '',
            summary       TEXT NOT NULL DEFAULT '',
            key_verse_ref TEXT NOT NULL DEFAULT '',
            key_verse_text TEXT NOT NULL DEFAULT '',
            chapter_count INTEGER NOT NULL DEFAULT 0,
            verse_count   INTEGER NOT NULL DEFAULT 0
        );
        CREATE INDEX idx_books_testament ON books(testament, id);
        CREATE INDEX idx_books_category  ON books(category_order, id);

        CREATE TABLE verses (
            id             INTEGER PRIMARY KEY,
            translation_id INTEGER NOT NULL REFERENCES translations(id),
            book_id        INTEGER NOT NULL REFERENCES books(id),
            chapter        INTEGER NOT NULL,
            verse          INTEGER NOT NULL,
            text           TEXT NOT NULL
        );
        CREATE UNIQUE INDEX idx_verses_ref ON verses(translation_id, book_id, chapter, verse);

        -- 无内容 FTS5（trigram 分词）：仅索引 5 个中英译本，原文不做全文索引
        CREATE VIRTUAL TABLE verses_fts USING fts5(
            text,
            tokenize = 'trigram',
            content = ''
        );

        CREATE TABLE cross_refs (
            from_book       INTEGER NOT NULL,
            from_chapter    INTEGER NOT NULL,
            from_verse      INTEGER NOT NULL,
            to_book         INTEGER NOT NULL,
            to_chapter      INTEGER NOT NULL,
            to_verse        INTEGER NOT NULL,
            to_end_book     INTEGER NOT NULL,
            to_end_chapter  INTEGER NOT NULL,
            to_end_verse    INTEGER NOT NULL,
            votes           INTEGER NOT NULL DEFAULT 0,
            PRIMARY KEY (from_book, from_chapter, from_verse, to_book, to_chapter, to_verse,
                         to_end_book, to_end_chapter, to_end_verse)
        ) WITHOUT ROWID;
        CREATE INDEX idx_xref_lookup ON cross_refs(from_book, from_chapter, from_verse, votes DESC);

        CREATE TABLE encyclopedia (
            id         INTEGER PRIMARY KEY,
            slug       TEXT NOT NULL UNIQUE,
            name       TEXT NOT NULL,
            name_en    TEXT NOT NULL,
            category   TEXT NOT NULL,
            tags       TEXT NOT NULL DEFAULT '[]',
            refs       TEXT NOT NULL DEFAULT '[]',
            summary    TEXT NOT NULL,
            sort_order INTEGER NOT NULL DEFAULT 0
        );
        CREATE INDEX idx_encyclopedia_cat  ON encyclopedia(category, sort_order);
        CREATE INDEX idx_encyclopedia_slug ON encyclopedia(slug);

        CREATE TABLE topics (
            id          INTEGER PRIMARY KEY,
            slug        TEXT NOT NULL UNIQUE,
            name        TEXT NOT NULL,
            name_en     TEXT NOT NULL,
            description TEXT NOT NULL,
            tone        TEXT NOT NULL DEFAULT 'gold',
            sort_order  INTEGER NOT NULL DEFAULT 0
        );

        CREATE TABLE topic_verses (
            topic_id   INTEGER NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
            position   INTEGER NOT NULL,
            book_id    INTEGER NOT NULL,
            chapter    INTEGER NOT NULL,
            verse      INTEGER NOT NULL,
            ref        TEXT NOT NULL,
            PRIMARY KEY (topic_id, position)
        ) WITHOUT ROWID;

        CREATE TABLE daily_verses (
            id          INTEGER PRIMARY KEY,
            ref         TEXT NOT NULL,
            book_id     INTEGER NOT NULL,
            chapter     INTEGER NOT NULL,
            verse_start INTEGER NOT NULL,
            verse_end   INTEGER NOT NULL DEFAULT 0,
            note        TEXT NOT NULL DEFAULT ''
        );

        CREATE TABLE reading_plans (
            id          TEXT PRIMARY KEY,
            title       TEXT NOT NULL,
            subtitle    TEXT NOT NULL,
            description TEXT NOT NULL,
            days        INTEGER NOT NULL,
            tag         TEXT NOT NULL DEFAULT '',
            tone        TEXT NOT NULL DEFAULT 'gold',
            sort_order  INTEGER NOT NULL DEFAULT 0
        ) WITHOUT ROWID;

        CREATE TABLE plan_days (
            plan_id  TEXT NOT NULL REFERENCES reading_plans(id) ON DELETE CASCADE,
            day      INTEGER NOT NULL,
            title    TEXT NOT NULL,
            readings TEXT NOT NULL,  -- JSON: [[book_id, start_chapter, end_chapter], ...]
            PRIMARY KEY (plan_id, day)
        ) WITHOUT ROWID;

        -- ===== 用户数据 =====
        CREATE TABLE user_plans (
            plan_id    TEXT PRIMARY KEY REFERENCES reading_plans(id) ON DELETE CASCADE,
            start_date TEXT NOT NULL,   -- YYYY-MM-DD（本地日期）
            created_at TEXT NOT NULL
        ) WITHOUT ROWID;

        CREATE TABLE plan_progress (
            plan_id      TEXT NOT NULL,
            day          INTEGER NOT NULL,
            completed_at TEXT NOT NULL,
            PRIMARY KEY (plan_id, day)
        ) WITHOUT ROWID;

        CREATE TABLE bookmarks (
            book_id        INTEGER NOT NULL,
            chapter        INTEGER NOT NULL,
            verse          INTEGER NOT NULL,
            translation_code TEXT NOT NULL DEFAULT 'cuvs',
            created_at     TEXT NOT NULL,
            PRIMARY KEY (book_id, chapter, verse)
        ) WITHOUT ROWID;

        CREATE TABLE highlights (
            book_id        INTEGER NOT NULL,
            chapter        INTEGER NOT NULL,
            verse          INTEGER NOT NULL,
            color          TEXT NOT NULL,
            translation_code TEXT NOT NULL DEFAULT 'cuvs',
            updated_at     TEXT NOT NULL,
            PRIMARY KEY (book_id, chapter, verse)
        ) WITHOUT ROWID;

        CREATE TABLE notes (
            id             INTEGER PRIMARY KEY AUTOINCREMENT,
            book_id        INTEGER NOT NULL,
            chapter        INTEGER NOT NULL,
            verse          INTEGER NOT NULL,
            translation_code TEXT NOT NULL DEFAULT 'cuvs',
            content        TEXT NOT NULL,
            created_at     TEXT NOT NULL,
            updated_at     TEXT NOT NULL,
            UNIQUE (book_id, chapter, verse)
        );

        CREATE TABLE reading_progress (
            book_id          INTEGER NOT NULL,
            chapter          INTEGER NOT NULL,
            translation_code TEXT NOT NULL DEFAULT 'cuvs',
            first_read_at    TEXT NOT NULL,
            last_read_at     TEXT NOT NULL,
            read_count       INTEGER NOT NULL DEFAULT 1,
            PRIMARY KEY (book_id, chapter)
        ) WITHOUT ROWID;
        CREATE INDEX idx_reading_progress_last ON reading_progress(last_read_at DESC);

        CREATE TABLE reading_activity (
            day      TEXT PRIMARY KEY,  -- YYYY-MM-DD
            chapters INTEGER NOT NULL DEFAULT 0,
            last_at  TEXT NOT NULL
        ) WITHOUT ROWID;

        CREATE TABLE search_history (
            id         INTEGER PRIMARY KEY AUTOINCREMENT,
            query      TEXT NOT NULL,
            scope      TEXT NOT NULL DEFAULT 'cuvs',
            results    INTEGER NOT NULL DEFAULT 0,
            took_ms    REAL NOT NULL DEFAULT 0,
            created_at TEXT NOT NULL
        );
        CREATE INDEX idx_search_history_created ON search_history(created_at DESC);

        CREATE TABLE settings (
            key   TEXT PRIMARY KEY,
            value TEXT NOT NULL
        ) WITHOUT ROWID;

        CREATE TABLE data_sources (
            id       INTEGER PRIMARY KEY,
            name     TEXT NOT NULL,
            url      TEXT NOT NULL,
            license  TEXT NOT NULL,
            usage    TEXT NOT NULL,
            note     TEXT NOT NULL DEFAULT ''
        );
        """
    )


def get_source_counts(path: Path) -> Counter:
    con = sqlite3.connect(path)
    try:
        return Counter({int(b): int(n) for b, n in con.execute("SELECT book_id, COUNT(*) FROM verses GROUP BY book_id")})
    finally:
        con.close()


def read_versions_verses(path: Path):
    con = sqlite3.connect(path)
    try:
        cur = con.execute("SELECT book_id, chapter, number, text FROM verses ORDER BY book_id, chapter, number")
        for b, c, v, t in cur:
            yield int(b), int(c), int(v), (t or "").strip()
    finally:
        con.close()


def fmt_range(name: str, a: int, b: int) -> str:
    return f"{name} {a}" if a == b else f"{name} {a}–{b}"


def group_chapters(chapter_list, names: dict[int, str]) -> tuple[list[list[int]], str]:
    """把顺序 (book, chapter) 列表压缩为 [[book, start, end], ...] 并生成标题。"""
    ranges: list[list[int]] = []
    for b, c in chapter_list:
        if ranges and ranges[-1][0] == b and c == ranges[-1][2] + 1:
            ranges[-1][2] = c
        else:
            ranges.append([b, c, c])
    title = "；".join(fmt_range(names[r[0]], r[1], r[2]) for r in ranges)
    return ranges, title


def main() -> None:
    out = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else DEFAULT_OUT
    t0 = time.time()
    for req in ("ioannes_cuvs.db", "kjv.sqlite", "web.sqlite", "asv.sqlite", "tr.sqlite", "wlc.sqlite", "cross_references.txt"):
        if not (RAW / req).exists():
            raise SystemExit(f"缺少原始数据文件: {RAW / req}")

    books = load_curated("books_zh.json")
    enc = load_curated("encyclopedia_zh.json")
    topics = load_curated("topics_zh.json")
    daily = load_curated("daily_zh.json")
    assert len(books) == 66, len(books)
    book_by_code = {b["code"]: b for b in books}
    book_by_id = {b["id"]: b for b in books}
    name_by_id = {b["id"]: b["name"] for b in books}

    if out.exists():
        out.unlink()
    for ext in ("-journal", "-wal", "-shm"):
        side = Path(str(out) + ext)
        if side.exists():
            side.unlink()

    con = sqlite3.connect(out)
    con.row_factory = sqlite3.Row
    create_schema(con)

    # ---------- translations ----------
    for i, t in enumerate(TRANSLATIONS, 1):
        con.execute(
            """INSERT INTO translations(id, code, name, short_name, language, lang, year, license, license_note,
                                        source, source_url, attribution, sort_order)
               VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)""",
            (t["id"], t["code"], t["name"], t["short"], t["language"], t["lang"], t["year"], t["license"],
             t["note"], t["source"], t["source_url"], t["attribution"], i),
        )

    # ---------- CUVS (IoannesRui 神版) ----------
    log("读取和合本神版（简体）…")
    src = sqlite3.connect(RAW / "ioannes_cuvs.db")
    cuvs_rows: list[tuple[int, int, int, str]] = []
    empty_skipped = 0
    for vol, ch, vs, text in src.execute("SELECT VolumeSN, ChapterSN, VerseSN, Lection FROM Bible ORDER BY VolumeSN, ChapterSN, VerseSN"):
        text = (text or "").replace("\r", "").strip()
        if not text:
            empty_skipped += 1  # 和合本合并节留下的空占位，不进入正文
            continue
        cuvs_rows.append((int(vol), int(ch), int(vs), text))
    src.close()
    log(f"  有效经文 {len(cuvs_rows)} 节，跳过空占位 {empty_skipped} 节")
    cuvs_map = {(b, c, v): t for b, c, v, t in cuvs_rows}

    # 繁化（逐节）
    log("繁化生成和合本繁体（OpenCC s2tw）…")
    cc = OpenCC("s2tw")
    cuvt_rows = [(b, c, v, cc.convert(t)) for b, c, v, t in cuvs_rows]

    # 书籍统计
    chapter_sets: dict[int, set[int]] = {b["id"]: set() for b in books}
    for b, c, v, t in cuvs_rows:
        chapter_sets[b].add(c)
    verse_counts = Counter(b for b, c, v, t in cuvs_rows)
    for b in books:
        b["chapter_count"] = len(chapter_sets[b["id"]])
        b["verse_count"] = verse_counts[b["id"]]
        # 校验关键经节
        ref_b, ref_c, ref_v = b["key_ref"].split(".")
        if ref_b != b["code"]:
            raise SystemExit(f"书卷 {b['code']} 的关键经节书卷不匹配: {b['key_ref']}")
        b["key_verse_text"] = cuvs_map[(b["id"], int(ref_c), int(ref_v))]
        b["testament"] = "OT" if b["id"] <= 39 else "NT"
        b["category_order"] = ["律法书", "历史书", "智慧诗歌", "大先知书", "小先知书", "福音书", "教会历史", "保罗书信", "普通书信", "启示录"].index(b["category"]) + 1
    assert sum(b["chapter_count"] for b in books) == 1189
    con.executemany(
        """INSERT INTO books(id, code, name_zh, name_short, name_en, author, date_text, testament, category, category_order,
                             theme, summary, key_verse_ref, key_verse_text, chapter_count, verse_count)
           VALUES (:id,:code,:name,:short,:en,:author,:date,:testament,:category,:category_order,:theme,:summary,
                   :key_ref,:key_verse_text,:chapter_count,:verse_count)""",
        books,
    )

    # ---------- 各译本经文 ----------
    def insert_verses(tid: int, rows) -> int:
        payload = [(verse_id(tid, b, c, v), tid, b, c, v, t) for b, c, v, t in rows if t]
        con.executemany("INSERT OR IGNORE INTO verses(id, translation_id, book_id, chapter, verse, text) VALUES (?,?,?,?,?,?)", payload)
        return len(payload)

    log("写入简体与繁体和合本…")
    n = {}
    n["cuvs"] = insert_verses(1, cuvs_rows)
    n["cuvt"] = insert_verses(2, cuvt_rows)
    for tid, code, fname in [(3, "kjv", "kjv.sqlite"), (4, "web", "web.sqlite"), (5, "asv", "asv.sqlite"),
                             (6, "tr", "tr.sqlite"), (7, "wlc", "wlc.sqlite")]:
        log(f"写入 {code.upper()} …")
        rows = list(read_versions_verses(RAW / fname))
        n[code] = insert_verses(tid, rows)

    # ---------- FTS5（5 个中英译本） ----------
    log("建立 FTS5 trigram 全文索引（5 个中英译本）…")
    con.execute("INSERT INTO verses_fts(rowid, text) SELECT id, text FROM verses WHERE translation_id <= 5")
    con.execute("INSERT INTO verses_fts(verses_fts) VALUES('optimize')")

    # ---------- 交叉引用 ----------
    log("解析 OpenBible.info 交叉引用…")
    xref_rows = []
    skipped_xref = 0
    bad_xref = 0
    with open(RAW / "cross_references.txt", encoding="utf-8") as f:
        next(f)
        for line in f:
            parts = line.rstrip("\n").split("\t")
            if len(parts) < 3 or not parts[0] or not parts[1]:
                continue
            try:
                fb, fc, fv = parts[0].split(".")
                fb_id = book_by_code[XREF_TO_OSIS[fb]]["id"]
                start, end = parts[1].split("-", 1) if "-" in parts[1] else (parts[1], parts[1])
                sb, sc, sv = start.split(".")
                eb, ec, ev = end.split(".")
                sb_id = book_by_code[XREF_TO_OSIS[sb]]["id"]
                eb_id = book_by_code[XREF_TO_OSIS[eb]]["id"]
                votes = int(parts[2])
                xref_rows.append((fb_id, int(fc), int(fv), sb_id, int(sc), int(sv), eb_id, int(ec), int(ev), votes))
            except Exception:
                bad_xref += 1
    before = con.total_changes
    con.executemany(
        """INSERT OR IGNORE INTO cross_refs(from_book, from_chapter, from_verse, to_book, to_chapter, to_verse,
                                            to_end_book, to_end_chapter, to_end_verse, votes)
           VALUES (?,?,?,?,?,?,?,?,?,?)""",
        xref_rows,
    )
    inserted_xref = con.total_changes - before
    log(f"  交叉引用写入 {inserted_xref} 条（源 {len(xref_rows)}，重复/忽略 {len(xref_rows) - inserted_xref}，异常 {bad_xref}）")

    # ---------- 百科 ----------
    log("写入圣经百科…")
    missing_refs: list[str] = []
    book_id_by_code = {b["code"]: b["id"] for b in books}

    def resolve_ref(ref: str) -> tuple[int, int, int, int, int, int]:
        b, c, v, eb, ec, ev = parse_ref(book_id_by_code, ref)
        # 百科/主题中的简写范围 "-4" 之类：以书卷号判断
        return b, c, v, eb, ec, ev

    for i, e in enumerate(enc, 1):
        # 引用规范化：把简写范围展开并检查起始节存在
        norm_refs = []
        for r in e["refs"]:
            try:
                b, c, v, eb, ec, ev = parse_ref(book_id_by_code, r)
            except Exception as ex:
                raise SystemExit(f"百科 {e['slug']} 引用无法解析: {r} ({ex})")
            if (b, c, v) not in cuvs_map:
                missing_refs.append(f"encyclopedia:{e['slug']}:{r}")
            norm_refs.append(r)
        con.execute(
            "INSERT INTO encyclopedia(id, slug, name, name_en, category, tags, refs, summary, sort_order) VALUES (?,?,?,?,?,?,?,?,?)",
            (i, e["slug"], e["name"], e["en"], e["cat"], json.dumps(e.get("tags", []), ensure_ascii=False),
             json.dumps(norm_refs, ensure_ascii=False), e["summary"], i),
        )

    # ---------- 主题经文 ----------
    log("写入主题经文…")
    for i, t in enumerate(topics, 1):
        con.execute("INSERT INTO topics(id, slug, name, name_en, description, tone, sort_order) VALUES (?,?,?,?,?,?,?)",
                    (i, t["slug"], t["name"], t["en"], t["desc"], t.get("tone", "gold"), i))
        for pos, r in enumerate(t["refs"], 1):
            b, c, v, eb, ec, ev = parse_ref(book_id_by_code, r)
            if (b, c, v) not in cuvs_map:
                missing_refs.append(f"topic:{t['slug']}:{r}")
            # 保存规范化后的首节引用，方便前端直接跳转
            con.execute("INSERT INTO topic_verses(topic_id, position, book_id, chapter, verse, ref) VALUES (?,?,?,?,?,?)",
                        (i, pos, b, c, v, r))

    # ---------- 每日金句 ----------
    log("写入每日金句…")
    for i, d in enumerate(daily, 1):
        b, c, v, eb, ec, ev = parse_ref(book_id_by_code, d["ref"])
        if (b, c, v) not in cuvs_map:
            missing_refs.append(f"daily:{d['ref']}")
            continue
        # 若范围含不存在的末节，收缩到存在的最后一节
        if (b, c, v) == (eb, ec, ev):
            end_v = v
        elif (b, c) == (eb, ec):
            cand = [x for x in range(v, ev + 1) if (b, c, x) in cuvs_map]
            end_v = cand[-1] if cand else v
        else:
            end_v = v
        con.execute("INSERT INTO daily_verses(id, ref, book_id, chapter, verse_start, verse_end, note) VALUES (?,?,?,?,?,?,?)",
                    (i, d["ref"], b, c, v, end_v, d.get("note", "")))

    # ---------- 读经计划 ----------
    log("生成读经计划…")

    def add_plan(pid: str, title: str, subtitle: str, desc: str, tag: str, tone: str, order: int, days: list[tuple[str, list[list[int]]]]):
        con.execute("INSERT INTO reading_plans(id, title, subtitle, description, days, tag, tone, sort_order) VALUES (?,?,?,?,?,?,?,?)",
                    (pid, title, subtitle, desc, len(days), tag, tone, order))
        for d, (dtitle, readings) in enumerate(days, 1):
            con.execute("INSERT INTO plan_days(plan_id, day, title, readings) VALUES (?,?,?,?)",
                        (pid, d, dtitle, json.dumps(readings, separators=(",", ":"))))
        assert all(1 <= r[0] <= 66 and 1 <= r[1] <= r[2] <= book_by_id[r[0]]["chapter_count"] for _, rs in days for r in rs), pid

    def sequential_days(book_ids: list[int], total_days: int):
        chapters = [(b, c) for b in book_ids for c in range(1, book_by_id[b]["chapter_count"] + 1)]
        total = len(chapters)
        base, rem = divmod(total, total_days)
        idx = 0
        days = []
        for d in range(total_days):
            k = base + (1 if d < rem else 0)
            chunk = chapters[idx: idx + k]
            idx += k
            ranges, title = group_chapters(chunk, name_by_id)
            days.append((title, ranges))
        assert idx == total
        return days

    all_books = [b["id"] for b in books]
    add_plan("bible-365", "一年读完圣经", "365 天 · 全本 66 卷", "每天约 3–4 章，按正典次序从创世记读到启示录。不必追赶进度，重要的是让神的话每日塑造你。", "全本", "indigo", 1, sequential_days(all_books, 365))
    add_plan("nt-90", "九十天新约之旅", "90 天 · 新约 27 卷", "从马太福音到启示录，每天 2–3 章，在三个月里完整走过基督的生平、教会的诞生与使徒的教导。", "新约", "gold", 2, sequential_days(list(range(40, 67)), 90))
    add_plan("proverbs-31", "箴言三十一日", "31 天 · 每日一章", "一天一章箴言，在言语、金钱、友情、工作与家庭等日常议题上，操练敬畏耶和华的智慧。", "智慧", "amber", 3, [("箴言 %d" % c, [[20, c, c]]) for c in range(1, 32)])
    add_plan("john-21", "约翰福音二十一日", "21 天 · 每日一章", "慢读第四福音书，从“道成肉身”到复活显现，认识耶稣是基督、是神的儿子，并因信得生命。", "福音", "sky", 4, [("约翰福音 %d" % c, [[43, c, c]]) for c in range(1, 22)])
    add_plan("romans-16", "罗马书十六日", "16 天 · 每日一章", "逐章阅读保罗最系统的福音阐释：罪、称义、成圣、拣选与在基督里的新生活。", "书信", "clay", 5, [("罗马书 %d" % c, [[45, c, c]]) for c in range(1, 17)])

    gen_days = [
        ("创造与安息", [[1, 1, 2]]),
        ("堕落与起初的应许", [[1, 3, 3]]),
        ("洪水与彩虹之约", [[1, 6, 7], [1, 8, 9]]),
        ("亚伯拉罕的呼召与立约", [[1, 12, 12], [1, 15, 15], [1, 17, 17]]),
        ("信心的高峰：摩利亚山", [[1, 22, 22]]),
        ("约瑟：从坑到宰相", [[1, 37, 37], [1, 39, 41]]),
        ("饶恕与保存生命", [[1, 45, 45], [1, 50, 50]]),
    ]
    add_plan("genesis-7", "创世记七日默想", "7 天 · 救赎历史的开端", "精选创世记七个关键段落：创造、堕落、洪水、呼召、立约、约瑟与饶恕，看见神在失败的人类历史中推进救赎计划。", "精选", "sage", 6, gen_days)

    psalm_days = [
        (1, "两条道路"), (8, "人算什么"), (16, "在你面前有满足的喜乐"), (19, "诸天述说神的荣耀"),
        (22, "受苦与赞美"), (23, "牧者之歌"), (24, "荣耀的王"), (27, "无所惧怕的信心"),
        (30, "哀哭变为跳舞"), (32, "赦罪之乐"), (34, "尝尝主恩的滋味"), (37, "耐性等候"),
        (40, "新歌与顺服"), (42, "如鹿渴慕溪水"), (46, "患难中随时的帮助"), (51, "悔罪之祷"),
        (62, "安静等候"), (63, "干旱中的渴慕"), (66, "试验与还愿"), (73, "心清手洁"),
        (84, "渴慕神的居所"), (86, "求主指引道路"), (90, "数算自己的日子"), (91, "至高者的隐密处"),
        (95, "来啊，我们敬拜"), (96, "全地歌唱"), (100, "以感恩进入祂的门"), (103, "不可忘记祂的恩惠"),
        (116, "举杯求告主名"), (118, "这是耶和华所定的日子"), (121, "帮助从何而来"), (126, "归回时的喜乐"),
        (127, "儿女是耶和华的产业"), (130, "从深处求告"), (131, "安静在神怀里"), (138, "全心称谢"),
        (139, "被鉴察、被认识"), (145, "慈悲覆庇祂所造的"), (146, "赞美赐盼望的神"), (150, "凡有气息都赞美祂"),
    ]
    add_plan("psalms-40", "诗篇四十日", "40 天 · 在祷告中与神同行", "从四十篇诗篇学习向神倾心：赞美、哀诉、认罪、感恩与信靠。每天一篇，慢慢读、反复读，让它成为你自己的祷告。", "灵修", "rose", 7, [("诗篇 %d · %s" % (c, label), [[19, c, c]]) for c, label in psalm_days])

    # ---------- 数据来源 ----------
    sources = [
        ("和合本（简体·神版）正文", "https://github.com/IoannesRui/cuvs", "和合本 1919 出版，多数地区属公有领域；仓库未单独声明许可", "主译本正文（简体）", "采用其 SQLite 数据库中的 31,021 节经文（另有 82 个合并节空占位未录入）。"),
        ("和合本（繁体）", "https://github.com/IoannesRui/cuvs", "由简体正文经 OpenCC s2tw 转化", "繁体对照译本", "按字繁化并核校，分节与简体一致，不代表某一特定印刷繁体版。"),
        ("King James Version / World English Bible / American Standard Version", "https://github.com/midvash/bible-data", "Public Domain", "英文对照译本", "取自各译本 SQLite 文件，保留原始拼写与标点。"),
        ("Textus Receptus（Stephanus 1550）", "https://github.com/midvash/bible-data", "Public Domain", "希腊文新约原文", "27 卷，7,957 节。"),
        ("Westminster Leningrad Codex", "https://github.com/midvash/bible-data", "WLC License", "希伯来文旧约原文", "39 卷，23,318 节，含元音与重音符号。版权归 J. Alan Groves Center for Advanced Biblical Research。"),
        ("OpenBible.info 交叉引用", "https://www.openbible.info/labs/cross-references/", "CC BY（OpenBible.info）", "经文交叉引用", "经 naurium/bible_databases 的 cross_references.txt 整理，344,799 条，按投票数排序。"),
        ("书卷导读、圣经百科、主题经文、每日金句、读经计划", "本项目原创整理", "随项目一并提供", "研读辅助内容", "依据公有领域圣经与通用教会传统编写，供学习参考；书卷作者与年代含传统观点，已在文中注明。"),
    ]
    con.executemany("INSERT INTO data_sources(id, name, url, license, usage, note) VALUES (?,?,?,?,?,?)",
                    [(i, *s) for i, s in enumerate(sources, 1)])

    if missing_refs:
        log("以下辅助内容的起始经节在和合本中不存在（需修正）：")
        for m in missing_refs:
            log("  - " + m)
        raise SystemExit(1)

    # ---------- 元数据 & 收尾 ----------
    counts = {
        "translations": len(TRANSLATIONS), "books": 66, "chapters": 1189,
        "cuvs_verses": n["cuvs"], "cuvt_verses": n["cuvt"], "kjv_verses": n["kjv"], "web_verses": n["web"],
        "asv_verses": n["asv"], "tr_verses": n["tr"], "wlc_verses": n["wlc"],
        "cross_refs": inserted_xref, "encyclopedia": len(enc), "topics": len(topics),
        "topic_verses": sum(len(t["refs"]) for t in topics), "daily_verses": len(daily),
        "plans": 7, "plan_days": sum([365, 90, 31, 21, 16, 7, 40]),
    }
    meta = {
        "schema_version": "1", "app_name": "圣言 · 中文圣经研读", "app_version": "1.0.0",
        "data_version": "2027.01", "built_at": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "default_translation": "cuvs", "counts": json.dumps(counts, ensure_ascii=False),
        "cuvs_source": "IoannesRui/cuvs 简体中文和合本（神版）", "cuvs_checksum": "",
    }
    con.executemany("INSERT INTO meta(key, value) VALUES (?,?)", list(meta.items()))

    settings = {
        "ui.theme": "light", "ui.reader_theme": "parchment", "ui.font_size": "20", "ui.font": "serif",
        "ui.verse_numbers": "true", "ui.default_translation": "cuvs", "ui.parallel": "cuvs,kjv,web",
        "ui.first_run": "true",
    }
    con.executemany("INSERT INTO settings(key, value) VALUES (?,?)", list(settings.items()))

    log("ANALYZE / PRAGMA optimize / VACUUM …")
    con.commit()
    con.execute("ANALYZE")
    con.execute("PRAGMA optimize")
    con.commit()
    con.execute("VACUUM")
    con.commit()
    con.execute("PRAGMA journal_mode = DELETE")

    # 自检
    def one(sql, *args):
        return con.execute(sql, args).fetchone()[0]

    log("—— 构建自检 ——")
    checks = [
        ("译本数", one("SELECT COUNT(*) FROM translations"), 7),
        ("书卷数", one("SELECT COUNT(*) FROM books"), 66),
        ("和合本章数", one("SELECT COUNT(DISTINCT book_id || ':' || chapter) FROM verses WHERE translation_id=1"), 1189),
        ("和合本节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=1"), 31021),
        ("繁体和合本节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=2"), 31021),
        ("KJV 节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=3"), 31102),
        ("WEB 节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=4"), 31098),
        ("ASV 节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=5"), 31086),
        ("TR 节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=6"), 7957),
        ("WLC 节数", one("SELECT COUNT(*) FROM verses WHERE translation_id=7"), 23318),
        ("交叉引用", one("SELECT COUNT(*) FROM cross_refs"), 344799),
        ("百科", one("SELECT COUNT(*) FROM encyclopedia"), 76),
        ("主题", one("SELECT COUNT(*) FROM topics"), 15),
        ("每日金句", one("SELECT COUNT(*) FROM daily_verses"), 31),
        ("计划天数", one("SELECT COUNT(*) FROM plan_days"), 570),
    ]
    ok = True
    for label, got, want in checks:
        flag = "OK" if got == want else "!!"
        if got != want:
            ok = False
        log(f"  {flag} {label}: {got} (期望 {want})")
    log(f"  空经文数: {one('SELECT COUNT(*) FROM verses WHERE trim(text) = \"\"')}")
    log(f"  起点在和合本中无对应经文的交叉引用: {one('SELECT COUNT(*) FROM cross_refs x WHERE NOT EXISTS (SELECT 1 FROM verses v WHERE v.translation_id=1 AND v.book_id=x.from_book AND v.chapter=x.from_chapter AND v.verse=x.from_verse)')} 条（和合本合并节/分节差异）")
    log(f"  FTS 文档数: {one('SELECT COUNT(*) FROM verses_fts')} (rowid 唯一)")
    con.execute("PRAGMA optimize")
    con.commit()
    con.close()
    size_mb = out.stat().st_size / 1024 / 1024
    log(f"完成：{out}  {size_mb:.1f} MB  用时 {time.time() - t0:.1f}s")
    if not ok:
        raise SystemExit(1)


if __name__ == "__main__":
    main()
