# 圣言 · 中文圣经研读

**Shengyan · Chinese Bible Study** — 单文件 Go 后端 + 内嵌 Web 前端 + 原生服务控制台 + SQLite 研读数据库。
<img width="1920" height="881" alt="image" src="https://github.com/user-attachments/assets/8dd26810-fccf-4099-9758-6c368aac3511" />

一个可直接运行的离线圣经研读工具：双击 exe 弹出原生「服务控制台」，自动用系统浏览器打开研读界面；整个程序运行时只有 **一个 exe + 一个数据库文件**，零外部依赖、零网络请求。

![Go](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)
![SQLite](https://img.shields.io/badge/SQLite-FTS5%20trigram-003B57?logo=sqlite&logoColor=white)
![Platform](https://img.shields.io/badge/Platform-Windows-0078D6?logo=windows&logoColor=white)
![Version](https://img.shields.io/badge/Version-1.1.0-b91c1c)

---

## 特性一览

### 研读界面（浏览器打开，内置单页应用）

- **读经**：选定书卷/章节或直接输入 `约 3:16`、`John 3:16`、`诗篇 23` 等引用即可跳转；单栏、平行对照（2–4 个译本并排逐节对齐）、侧栏（交叉引用 / 本章信息 / 笔记与高亮）。
- **7 个译本**：和合本（简体 / 繁体神版）、KJV、WEB、ASV、希腊文 Textus Receptus、希伯来文 WLC 原文。
- **交叉引用**：344,799 条 OpenBible 社区投票数据，按权重排序，可直接跳转并在侧栏展开。
- **搜索**：FTS5 trigram 全文索引，中文任意子串与英文短语检索，支持按译本/书卷/范围过滤，保留搜索历史。
- **读经计划**：7 套计划（共 570 天）、每日金句、进度打卡、连续读经统计。
- **主题经文与百科**：15 个主题 150 节主题经文；76 条圣经百科词条（书卷导读、人物、地点、概念）。
- **个人文库**：书签、五色高亮、笔记、读经进度与打卡热力图，支持按书卷/类型检索与 Markdown 导出。
- **经文卡片**：把经文渲染为可下载的 PNG 海报（多种版式、明暗主题、尺寸可选，含圣经金句元素）。
- **界面**：无框架 SPA，明暗主题、衬线标题字体 Cormorant Garamond、响应式布局（手机/平板/桌面），带经卷书签、细线纹饰等圣经视觉元素。

### 服务控制台（原生 Win32 窗口，程序打开即见）

- **服务状态**：运行状态、本机 / 局域网访问地址、实时并发、等待队列、累计请求、等待放弃、数据库连接数、运行时长；`启动服务` / `停止服务` / `打开研读界面`。
- **数据库管理**：`选择数据库…`（系统文件对话框，筛选 `*.db / *.sqlite / *.sqlite3`）、`重新载入`；留空则自动定位程序目录或当前目录下的 `bible.db`。切换前完整校验（存在性、结构版本、FTS5 索引），失败自动回退原库并保持服务运行。显示当前库的节数、译本数、卷数、交叉引用数与体积。
- **网络与访问**：`仅本机 127.0.0.1` / `允许局域网 0.0.0.0`；端口（1–65535，`0` 自动分配）；「启动后自动在浏览器打开研读界面」开关；切到 `0.0.0.0` 后列出全部可用局域网 IPv4 地址。
- **性能调优**：`最大并发请求数`（1–512）、`数据库连接池`（1–64）——修改后**热生效，无需重启**。
- **运维**：`备份数据库`（`VACUUM INTO` 一致性快照）、`打开数据目录`、`恢复默认`、`应用设置`、带时间与级别标记的实时运行日志。

---

## 架构

```
┌──────────────────────────── 圣言圣经.exe（单文件） ────────────────────────────┐
│  main.go                                                                        │
│   ├─ internal/gui      Win32 原生服务控制台（状态、设置、日志、统计）            │
│   ├─ internal/ctrl     服务控制器：配置持久化、启停、热应用、切库/回滚、备份     │
│   ├─ internal/server   HTTP API + 安全头 + 并发限流 + 静态资源（go:embed web）   │
│   └─ internal/database SQLite 访问层：内容 / FTS5 搜索 / 引用解析 / 用户数据     │
└─────────────────────────────────────────────────────────────────────────────────┘
                 │ HTTP（127.0.0.1 或 0.0.0.0:17890）
                 ▼
      系统默认浏览器 ── 研读界面 SPA（内嵌于 exe，无外部请求）
                 │
                 ▼
                    bible.db（SQLite，约 97 MB，WAL + FTS5 trigram）
```

### 并发与性能设计

- **入口并发限制**：所有 `/api/` 请求经公平排队限制器（`/api/v1/health` 豁免），超出上限的请求 FIFO 等待，最长 20 秒，超时返回 `503` + `Retry-After`；上限可在运行时热调整，正在处理的请求不受调小影响。
- **连接池**：SQLite 连接池上限可调；每个连接启用 `mmap_size=256MB`、`cache_size=-20000`、`temp_store=memory`、`foreign_keys=on`、WAL 模式。
- **索引与查询**：`(translation_id, book_id, chapter, verse)` 唯一索引、交叉引用 `(from_book, from_chapter, from_verse, votes DESC)` 覆盖索引、FTS5 trigram 全文索引；书卷 / 译本 / 统计等只读元数据启动时载入内存缓存。
- **前端**：静态资源通过 `go:embed` 打包并支持 ETag 协商缓存；单页应用按页懒加载脚本，无第三方框架与 CDN。

### 数据库

`bible.db` 含 12 张业务/用户表、虚拟表 `verses_fts`（FTS5 trigram）以及元数据表：

| 表 | 内容 |
| --- | --- |
| `books` / `translations` / `verses` | 66 卷书、7 个译本、186,603 条经文 |
| `cross_refs` | 344,799 条交叉引用（含投票权重） |
| `encyclopedia` / `topics` / `topic_verses` | 76 条百科词条、15 个主题 150 节主题经文 |
| `reading_plans` / `plan_days` / `daily_verses` | 7 套读经计划（570 天）、每日金句 |
| `bookmarks` / `highlights` / `notes` / `user_plans` / `plan_progress` / `reading_progress` / `reading_activity` / `search_history` | 用户数据（书签、高亮、笔记、计划进度、读经统计） |
| `data_sources` / `meta` | 来源与许可清单、schema 版本等 |

可运行 `python tools/verify_data.py` 独立复核数据完整性与统计值。

---

## 快速开始

### 方式一：下载发行版（推荐）

1. 从仓库 **Releases** 下载 `圣言圣经.exe` 与 `bible.db`（`bible.db` 体积超过 GitHub 普通单文件 100 MB 限制，不随仓库源码提交）。
2. 把两个文件放在同一目录，双击 `圣言圣经.exe`：
   - 弹出「圣言 · 服务控制台」原生窗口；
   - 后台自动装载 `bible.db` 并启动本地 HTTP 服务（默认 `http://127.0.0.1:17890/`）；
   - 默认自动用系统默认浏览器打开研读界面；
   - 关闭控制台窗口即退出，服务与数据库优雅关闭。
3. 配置文件保存在 `%APPDATA%\ShengyanBible\config.json`，不在程序目录产生额外文件。

### 方式二：从源码构建

环境要求：**Go ≥ 1.27**、**CGO 可用的 gcc**（如 MinGW-w64 / TDM-GCC）；可选 `rsrc`（写入应用图标与清单，已提交 `rsrc_windows_amd64.syso` 时无需安装）。

```bash
git clone https://github.com/<your-name>/shengyan.git
cd shengyan

go mod tidy
go vet -tags "sqlite_fts5" ./...
go test -tags "sqlite_fts5" ./...

# 构建 Windows GUI 发行版（-H=windowsgui 隐藏控制台黑窗）
go build -tags "sqlite_fts5" -trimpath \
  -ldflags "-H=windowsgui -s -w -X main.buildVersion=1.1.0" \
  -o "圣言圣经.exe" .
```

> `github.com/mattn/go-sqlite3` 需要 `sqlite_fts5` 构建标签，所有 `go build` / `go test` 命令都必须带 `-tags "sqlite_fts5"`。
> 非 Windows 平台可 `go build -tags "sqlite_fts5" -o shengyan .` 后用 `-no-gui` 以纯 HTTP 服务方式运行（`internal/gui/gui_other.go` 为非 Windows 占位实现）。

### 命令行参数（覆盖本次运行的配置，不写入配置文件）

| 参数 | 说明 |
| --- | --- |
| `-db <路径>` | 指定数据库文件 |
| `-addr <地址>` | 监听地址：`127.0.0.1` 仅本机，`0.0.0.0` 允许局域网访问 |
| `-port <端口>` | 监听端口，`0` 表示自动选择空闲端口 |
| `-concurrency <N>` | 最大并发请求数（1–512） |
| `-no-gui` | 控制台模式：不建窗口、不打开浏览器，适合服务器 / 脚本（Ctrl+C 退出） |
| `-no-browser` | 本次运行不自动打开浏览器（不修改已保存配置） |
| `-web <目录>` | 开发模式：使用磁盘 `web/` 目录而非内嵌资源 |
| `-debug` | 输出请求日志到终端 |
| `-version` | 显示版本号 |

局域网内其他设备（手机 / 平板 / 电脑）访问控制台里显示的「局域网访问」地址即可，例如 `http://192.168.1.20:17890/`。

> ⚠️ **安全提示**：`0.0.0.0` 监听模式没有身份认证，同一网络内任何设备都可访问并写入笔记、书签等数据。请仅在可信内网中开启，并在防火墙中仅对专用网络放行。

---

## 从零重建数据库

仓库不含构建产物 `bible.db`，可用数据源与脚本完整复现（`data_sources/raw` 为原始文本，`data_sources/curated` 为自编导读/百科/主题/每日金句）。

```bash
# 依赖：Python 3.10+、opencc-python-reimplemented、Pillow（仅图标相关）
pip install opencc-python-reimplemented pillow
python tools/build_db.py      # 从 data_sources/ 生成 bible.db
python tools/verify_data.py   # 独立校验数据与统计值
```

`tools/build_db.py` 读取 `data_sources/raw` 中 6 份原始译本与交叉引用文件，结合 `data_sources/curated/*.json`，构建全部表、索引与 FTS5 虚拟表，并在结束时自检。

### 数据来源

| 数据 | 来源 | 许可 / 说明 |
| --- | --- | --- |
| 和合本（简体神版）`cuvs` | [IoannesRui/cuvs](https://github.com/IoannesRui/cuvs)（原始数据与 ebible.org 校对） | 和合本（1919）在多数司法管辖区属公有领域；香港圣经公会曾在港澳地区主张权利 |
| 和合本（繁体神版）`cuvt` | 由简体经 OpenCC `s2t` 按字转换 | 与简体逐节对齐，并非特定印刷版影印录入 |
| KJV / WEB / ASV | [midvash/bible-data](https://github.com/midvash/bible-data) | 均为公有领域（WEB 由 Rainbow Missions 释放至公有领域） |
| 希腊文新约 `TR` | midvash/bible-data（Textus Receptus） | 公有领域 |
| 希伯来文旧约 `WLC` | midvash/bible-data（Westminster Leningrad Codex） | WLC License，版权归 J. Alan Groves Center for Advanced Biblical Research |
| 交叉引用 | [OpenBible.info](https://www.openbible.info/labs/cross-references/) | CC BY 许可，请保留出处 |
| 书卷导读 / 百科 / 主题 / 每日金句 / 读经计划 | 本项目自编 `data_sources/curated` | 随项目代码一同提供 |

若将本项目用于公开或商业分发，请按各来源的许可自行核对并保留署名；程序内「关于与数据」页面同样列出了来源与许可。

---

## 仓库结构

```
.
├── main.go                      程序入口：加载配置、解析 flag、启动控制器 / GUI / 打开浏览器
├── go.mod / go.sum              Go 模块（module shengyan）
├── app.manifest                 Windows 应用清单（DPI 感知、长路径、通用控件 v6）
├── rsrc_windows_amd64.syso      应用图标与清单资源（由 rsrc 生成，随源码提交）
├── internal/
│   ├── database/                SQLite 访问层
│   │   ├── db.go                连接、PRAGMA、连接池、schema 校验、维护
│   │   ├── models.go            数据模型
│   │   ├── content.go           书卷、经文、章节、随机、每日金句
│   │   ├── resolve.go           经卷缩写 / 章节引用解析
│   │   ├── search.go            FTS5 全文搜索
│   │   ├── user.go              书签、高亮、笔记、计划、进度、搜索历史
│   │   └── system.go            备份、优化、统计
│   ├── server/                  HTTP 服务
│   │   ├── server.go            路由、中间件、安全头、静态资源（embed + ETag）
│   │   ├── api.go               REST 处理函数
│   │   ├── limit.go             公平排队并发限制器
│   │   └── *_test.go            API 与限流测试（httptest，无需真实服务）
│   ├── ctrl/                    服务控制器
│   │   ├── config.go            配置结构、读写、校验、默认值
│   │   ├── ctrl.go              启停、热应用、切库回滚、备份、状态快照、日志
│   │   └── ctrl_test.go         控制器测试
│   └── gui/
│       ├── gui_windows.go       原生 Win32 服务控制台（纯 syscall，无第三方 GUI 库）
│       └── gui_other.go         非 Windows 占位实现
├── web/                         前端 SPA（构建时 go:embed 进 exe）
│   ├── index.html
│   ├── css/                     base / home / reader / pages / app
│   ├── js/
│   │   ├── icons.js  api.js  ui.js  core.js  poster.js（路由、通用组件、海报渲染）
│   │   └── pages/               home / reader / search / plans / topics / encyclopedia / library / about
│   └── assets/                  SVG 图标、PNG/ICO、Cormorant Garamond 字体（自托管）
├── tools/
│   ├── build_db.py              从 data_sources 重建 bible.db
│   └── verify_data.py           数据独立校验
└── data_sources/
    ├── raw/                     原始译本与交叉引用文件（约 37 MB）
    └── curated/                 自编研读资料 JSON
```

### API 概览

所有接口位于 `/api/v1`，返回 JSON；除 `/api/v1/health` 外均受并发限制保护。

| 分组 | 端点 |
| --- | --- |
| 基础 | `GET /health`、`/bootstrap`、`/daily`、`/daily/{id}`、`/random`、`/resolve?q=` |
| 读经 | `GET /books/{id}`、`/passage`、`/crossrefs` |
| 搜索 | `GET /search`、`GET/DELETE /search/history` |
| 百科与主题 | `GET /encyclopedia`、`/encyclopedia/{slug}`、`/topics`、`/topics/{slug}` |
| 读经计划 | `GET /plans`、`/plans/{id}`、`POST /plans/{id}/start`、`/plans/{id}/progress`、`DELETE /plans/{id}` |
| 用户数据 | `POST /reading/progress`、`GET /user/summary`、`/annotations`、`/library`、`/export/markdown`、`POST /bookmarks`、`/highlights`、`/notes` |
| 系统 | `GET /system/info`、`POST /system/backup`、`/system/optimize` |

---

## 测试与校验

```bash
go vet -tags "sqlite_fts5" ./...
go test -tags "sqlite_fts5" ./...      # internal/server（API + 限流）、internal/ctrl（控制器）
python tools/verify_data.py            # 校验 bible.db 数据完整性与统计期望值
```

---

## 说明与限制

- 运行界面仅面向桌面现代浏览器（Chrome / Edge / Firefox / Safari 近两年版本），不支持 IE。
- 控制台窗口与 GUI 构建仅支持 Windows 10/11 x64；其他平台可用 `-no-gui` 作为纯 HTTP 服务运行。
- 局域网模式无鉴权，请勿暴露到公网。
- 本项目为个人研读工具，不替代教会教导与专业释经资料；自编导读、百科、主题等内容仅供参考。

## 许可

- 本项目**代码**（Go 源码、前端、构建脚本）以 [MIT License](LICENSE) 开源。
- **数据与研读资料**不适用 MIT 许可，各自遵循上表所列来源许可；再分发时请保留出处与署名。

---

> 若这个项目对你有帮助，欢迎 Star ⭐ 或提交 Issue / PR。
